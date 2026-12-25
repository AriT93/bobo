// Package browser drives a single headless Chromium instance over the
// Chrome DevTools Protocol. One browser process and one tab are reused for
// the whole session, so only the first navigation pays the startup cost.
package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/internal/procenv"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/docs"
)

// Options configures the Chromium process.
type Options struct {
	TabID     uint64
	Documents docs.Options
	// AllowHeavyResources disables default blocking of Chromium image, media
	// and font requests. It does not affect bobo's own inline image fetching.
	AllowHeavyResources bool
	// ExecPath is the Chromium/Chrome binary. Empty means auto-detect.
	ExecPath string
	// NoSandbox passes --no-sandbox (needed when running as root).
	NoSandbox bool
	// UserAgent overrides the default headless user agent when non-empty.
	UserAgent string
	// ProfileDir keeps cookies and storage between runs. Empty means an
	// ephemeral profile that is deleted on exit. Use ResolveProfile.
	ProfileDir string
	// Log receives chromedp diagnostics. Nil discards them, which keeps
	// stray output from corrupting the terminal UI.
	Log io.Writer
	// Auth answers HTTP authentication challenges. Nil cancels them.
	Auth AuthHandler
	// AuthBlocked is told about challenges refused without a prompt (see
	// OnAuthBlocked). Only used together with Auth.
	AuthBlocked func(AuthChallenge)
	// LocalAccess lists origin patterns, such as "https://*.okta.com",
	// that may reach services on this computer (Okta FastPass). Empty
	// allows none unless the user approves one (AllowLocalAccess).
	LocalAccess []string
	// OnEvent is told about popups, app links and blocked local access. It is called from a
	// browser goroutine and must not block for long. Nil drops events.
	OnEvent func(Event)

	extraFlags []chromedp.ExecAllocatorOption // tests only
}

// Page is the post-script state of a loaded page.
type Page struct {
	Fields          []Field // Controls bound to the captured document; passwords carry no value.
	URL             string  // final URL after redirects
	Title           string
	HTML            string // serialized DOM after scripts ran
	ServedSource    string // main document response body before scripts ran
	ServedCaptured  bool
	ServedTruncated bool
	ResponseHeaders map[string]string // safe main document response headers
	ViewSource      bool
	// Elapsed is the time from navigation start to DOM capture.
	Elapsed time.Duration
	// HTTPStatus is the status of the main document response; 0 if unknown.
	HTTPStatus int
	// Settled reports that the DOM-stability wait ended because the DOM was
	// stable, not because the settle window expired. True when a WaitFor
	// selector matched.
	Settled bool
	// ClientNavigated reports a URL change made through the History API
	// while Snapshot waited for an action result without a document load.
	ClientNavigated bool
	// Doc describes a Markdown, Org or other converted document; HTML holds
	// the converted page. The zero value is a web page.
	Doc docs.Info
	// FetchedAt records the time of the capture, even when read from disk.
	FetchedAt time.Time
	Cached    bool
	// CacheExcluded marks captures from private sessions or browser actions.
	CacheExcluded bool
}

// ErrBadSelector marks a WaitFor selector that is not valid CSS.
var ErrBadSelector = errors.New("invalid CSS selector")

// WaitForError reports that the WaitFor selector never matched.
type WaitForError struct {
	Selector string
	Timeout  time.Duration
}

func (e *WaitForError) Error() string {
	return fmt.Sprintf("selector %q did not appear within %s", e.Selector, e.Timeout)
}

// Browser is a live headless Chromium with one reusable tab.
type Browser struct {
	tabID          uint64
	documents      docs.Options
	pdfLayout      atomic.Bool // overrides documents.PDFLayout; see SetPDFLayout
	documentNav    atomic.Pointer[documentNavigation]
	tab            context.Context
	cancelTab      context.CancelFunc
	cancelAlloc    context.CancelFunc
	closeOnce      sync.Once
	nav            navState
	auth           authState
	blockResources bool
	private        atomic.Bool
	reloadMu       sync.Mutex
	loadMu         sync.Mutex
	fetchOnce      sync.Once
	fetchErr       error
	parent         *Browser // the opener, for a popup
	popups         popupState
	local          localAccess
	hints          *emulation.SetUserAgentOverrideParams
	options        Options
}

// navState follows main-frame navigation so Snapshot can tell a result
// page from the document that was on screen when a form was submitted.
type navState struct {
	mu             sync.Mutex
	starts         int  // navigations started since the browser opened
	loads          int  // main-frame document loads; History API routes do not count
	loading        bool // a main-frame load is in flight
	appLinkPending bool // a script requested navigation to an external app
	base           int  // starts when the last action (Submit) began; -1 when unset
	baseLoads      int
	baseURL        string
	resp           mainResponse
}

func (n *navState) snapshot() (starts int, loading bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.starts, n.loading
}

func (n *navState) settlingStatus() (loading, appLinkPending bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.loading, n.appLinkPending
}

func (n *navState) clearAppLinkPending() {
	n.mu.Lock()
	n.appLinkPending = false
	n.mu.Unlock()
}

// markAction remembers the navigation count before an action that may
// navigate (a form submission).
func (n *navState) markAction() {
	n.markActionURL("")
}

func (n *navState) markActionURL(url string) {
	n.mu.Lock()
	n.base = n.starts
	n.baseLoads = n.loads
	n.baseURL = url
	n.mu.Unlock()
}

func (n *navState) takeBases() (int, int, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	starts, loads, url := n.base, n.baseLoads, n.baseURL
	if starts < 0 {
		starts, loads, url = n.starts, n.loads, ""
	}
	n.base, n.baseLoads, n.baseURL = -1, n.loads, ""
	return starts, loads, url
}

// takeBase returns the count recorded by markAction, or the current count
// when no action was marked, and clears the mark.
func (n *navState) takeBase() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	base := n.base
	if base < 0 {
		base = n.starts
	}
	n.base = -1
	return base
}

func (b *Browser) watchNavigation() error {
	target := chromedp.FromContext(b.tab).Target
	return chromedp.Listen(b.tab, func(ev any) {
		isMain := func(id cdp.FrameID) bool { return target == nil || string(id) == string(target.TargetID) }
		b.nav.mu.Lock()
		defer b.nav.mu.Unlock()
		switch e := ev.(type) {
		case *page.EventFrameRequestedNavigation:
			// Headless Chromium drops links to other apps. Report them.
			if isMain(e.FrameID) && appScheme(e.URL) {
				b.nav.appLinkPending = true
				go b.emit(Event{Kind: EventAppLink, URL: e.URL})
			}
		case *page.EventFrameStartedNavigating:
			if isMain(e.FrameID) && !appScheme(e.URL) {
				b.nav.starts++
				b.nav.loads++
				b.nav.loading = true
			}
		case *page.EventFrameStartedLoading:
			if isMain(e.FrameID) {
				b.nav.loading = true
			}
		case *page.EventFrameNavigated:
			if e.Frame != nil && e.Frame.ParentID == "" {
				b.nav.starts++
			}
		case *page.EventFrameStoppedLoading:
			if isMain(e.FrameID) {
				b.nav.loading = false
			}
		case *network.EventResponseReceived:
			if e.Type == network.ResourceTypeDocument && e.Response != nil && isMain(e.FrameID) {
				b.nav.resp = mainResponse{id: e.RequestID, url: e.Response.URL, mime: e.Response.MimeType, status: int(e.Response.Status), headers: safeHeaders(e.Response.Headers)}
			}
		}
	})
}

const captureInstrumentationJS = `(() => {
  window.__boboLoadTime = 0;
  window.__boboTextMutationAt = performance.now();
  window.__boboIntersectionObserverCreated = false;
  const observer = new MutationObserver(records => {
    if (records.some(r => r.type === "characterData" ||
      [...r.addedNodes, ...r.removedNodes].some(n => n.nodeType === 3 || (n.textContent || "").trim()))) {
      window.__boboTextMutationAt = performance.now();
    }
  });
  observer.observe(document, {subtree:true, childList:true, characterData:true});
  window.addEventListener("load", () => {
    window.__boboLoadTime = performance.now();
    const roots = [...document.querySelectorAll('#root,#app,#__next,[data-reactroot]')];
    window.__boboPendingHydrationRoot = document.scripts.length > 0 && roots.some(r => !r.innerText.trim());
  }, {once:true});
  // Count fetch and XHR requests in flight, so a page that renders after
  // its data arrives is not taken as settled while it shows "Loading".
  window.__boboPendingRequests = 0;
  window.__boboRequestDoneAt = 0;
  const started = () => { window.__boboPendingRequests++; };
  const finished = () => {
    window.__boboPendingRequests = Math.max(0, window.__boboPendingRequests - 1);
    window.__boboRequestDoneAt = performance.now();
  };
  if (window.fetch) {
    const nativeFetch = window.fetch;
    window.fetch = function(...args) {
      // keepalive requests are beacons (analytics, logging): they never
      // change the page, so do not wait for them.
      const init = args[1] || {};
      const req = args[0] instanceof Request ? args[0] : null;
      if (init.keepalive || (req && req.keepalive)) {
        return nativeFetch.apply(this, args);
      }
      started();
      let p;
      try { p = nativeFetch.apply(this, args); } catch (e) { finished(); throw e; }
      // Count until the body is read too: most apps render after .json().
      return p.then(r => {
        const clone = r.clone();
        clone.arrayBuffer().then(finished, finished);
        return r;
      }, e => { finished(); throw e; });
    };
  }
  if (window.XMLHttpRequest) {
    const send = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.send = function(...args) {
      started();
      this.addEventListener("loadend", finished, {once:true});
      try { return send.apply(this, args); } catch (e) { finished(); throw e; }
    };
  }
  if (window.IntersectionObserver) {
    const NativeObserver = window.IntersectionObserver;
    window.IntersectionObserver = new Proxy(NativeObserver, {
      construct(target, args, newTarget) {
        window.__boboIntersectionObserverCreated = true;
        return Reflect.construct(target, args, newTarget);
      }
    });
  }
})()`

func installCaptureInstrumentation(ctx context.Context) error {
	_, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument,
		page.AddScriptToEvaluateOnNewDocumentParams{Source: captureInstrumentationJS})
	return err
}

// watchSession sets up what a top-level tab needs beyond navigation:
// client hints, local network access, and popups.
func (b *Browser) watchSession(opts Options) error {
	b.local.init(opts.LocalAccess)
	if err := b.watchLocal(); err != nil {
		return fmt.Errorf("watch local access: %w", err)
	}
	b.hints = clientHints(b.tab)
	b.applyClientHints(b.hints)
	if err := b.watchPopups(opts.OnEvent); err != nil {
		return fmt.Errorf("watch popups: %w", err)
	}
	return nil
}

// watchLocal follows requests to this computer, to report the ones that
// Chromium refuses for lack of the local network permission.
func (b *Browser) watchLocal() error {
	return chromedp.Listen(b.tab, func(ev any) {
		switch e := ev.(type) {
		case *network.EventRequestWillBeSent:
			b.noteLocalRequest(e)
		case *network.EventLoadingFailed:
			b.noteLocalFailure(e)
		}
	})
}

// DefaultUserAgent avoids the "HeadlessChrome" token, which some sites
// use to serve degraded or blocked pages.
func DefaultUserAgent() string {
	platform := "X11; Linux x86_64"
	if runtime.GOOS == "darwin" {
		platform = "Macintosh; Intel Mac OS X 10_15_7"
	}
	return "Mozilla/5.0 (" + platform + ") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
}

// FindChrome returns the first Chromium-family binary it can find, or ""
// to let chromedp apply its own search.
func FindChrome() string {
	if p := os.Getenv("BOBO_CHROME"); p != "" {
		return p
	}
	for _, name := range []string{
		"chromium", "chromium-browser", "google-chrome", "google-chrome-stable",
		"chrome", "chrome-headless-shell",
	} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range []string{
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/snap/bin/chromium",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// newLogger returns the chromedp logger for opts.
func newLogger(opts Options) *log.Logger {
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	return log.New(logw, "chromedp: ", log.LstdFlags)
}

// execAllocatorOptions builds the Chromium launch options for opts and
// returns them with the binary path that will be used ("" if none found).
func execAllocatorOptions(opts Options) ([]chromedp.ExecAllocatorOption, string) {
	execPath := chromeExecPath(opts)
	ua := opts.UserAgent
	if ua == "" {
		ua = DefaultUserAgent()
	}

	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts, chromedp.NoInheritEnv, chromedp.Env(procenv.WithoutNotionToken(os.Environ())...))
	allocOpts = append(allocOpts,
		chromedp.UserAgent(ua),
		chromedp.WindowSize(1280, 2000),
	)
	if execPath != "" {
		allocOpts = append(allocOpts, chromedp.ExecPath(execPath))
	}
	if opts.ProfileDir != "" {
		allocOpts = append(allocOpts, chromedp.UserDataDir(opts.ProfileDir))
	}
	if opts.NoSandbox {
		allocOpts = append(allocOpts, chromedp.NoSandbox)
	}
	allocOpts = append(allocOpts, opts.extraFlags...)
	return allocOpts, execPath
}

func chromeExecPath(opts Options) string {
	if opts.ExecPath != "" {
		return opts.ExecPath
	}
	return FindChrome()
}

// New starts Chromium and opens the tab. It blocks until the browser is up.
func New(opts Options) (*Browser, error) {
	if err := checkSandbox(opts); err != nil {
		return nil, err
	}
	if opts.ProfileDir != "" {
		if err := ensurePrivateDir(opts.ProfileDir, "profile dir"); err != nil {
			return nil, err
		}
		if owner, err := CheckProfileInUse(opts.ProfileDir); err != nil {
			return nil, err
		} else if owner != nil {
			return nil, owner
		}
	}
	if opts.TabID == 0 {
		opts.TabID = 1
	}
	logger := newLogger(opts)
	allocOpts, execPath := execAllocatorOptions(opts)

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	tab, cancelTab := chromedp.NewContext(allocCtx,
		chromedp.WithLogf(logger.Printf),
		chromedp.WithErrorf(logger.Printf),
	)
	// The first Run starts the browser. It must not carry a timeout, or the
	// deadline would tear down the whole browser later.
	if _, err := chromedp.Run(tab, chromedp.Evaluate[chromedp.Void]("0")); err != nil {
		cancelTab()
		cancelAlloc()
		if opts.ProfileDir != "" && strings.Contains(strings.ToLower(err.Error()), "processsingleton") {
			if owner, checkErr := CheckProfileInUse(opts.ProfileDir); checkErr == nil && owner != nil {
				return nil, owner
			}
		}
		if execPath == "" {
			return nil, fmt.Errorf("start chromium (none found; set BOBO_CHROME): %w", err)
		}
		return nil, fmt.Errorf("start chromium %s: %w", execPath, err)
	}
	b := &Browser{tabID: opts.TabID, tab: tab, cancelTab: cancelTab, cancelAlloc: cancelAlloc, blockResources: !opts.AllowHeavyResources, documents: opts.Documents, options: opts}
	b.pdfLayout.Store(opts.Documents.PDFLayout)
	b.private.Store(opts.ProfileDir != "")
	b.nav.base = -1
	b.nav.baseLoads = -1
	if err := b.watchNavigation(); err != nil {
		cancelTab()
		cancelAlloc()
		return nil, fmt.Errorf("watch navigation: %w", err)
	}
	if err := installCaptureInstrumentation(tab); err != nil {
		cancelTab()
		cancelAlloc()
		return nil, fmt.Errorf("install capture observer: %w", err)
	}
	if err := b.watchSession(opts); err != nil {
		cancelTab()
		cancelAlloc()
		return nil, err
	}
	if opts.Auth != nil {
		b.OnAuthBlocked(opts.AuthBlocked)
		if err := b.SetAuthHandler(opts.Auth); err != nil {
			cancelTab()
			cancelAlloc()
			return nil, fmt.Errorf("enable authentication: %w", err)
		}
	}
	if err := b.enableFetch(); err != nil {
		b.Close()
		return nil, fmt.Errorf("enable request interception: %w", err)
	}
	return b, nil
}

// NewTab creates another target in the same Chromium browser context. It
// shares cookies and storage with b, while keeping navigation and watchers
// isolated to the new target.
func (b *Browser) NewTab(tabID uint64) (*Browser, error) {
	if b == nil || b.tab == nil {
		return nil, errors.New("browser is closed")
	}
	opts := b.options
	opts.TabID = tabID
	tab, cancelTab := chromedp.NewContext(b.tab)
	if _, err := chromedp.Run(tab, chromedp.Evaluate[chromedp.Void]("0")); err != nil {
		cancelTab()
		return nil, fmt.Errorf("open browser tab: %w", err)
	}
	child := &Browser{tabID: tabID, tab: tab, cancelTab: cancelTab, cancelAlloc: func() {}, blockResources: b.blockResources, documents: b.documents, options: opts}
	child.private.Store(b.Private())
	child.pdfLayout.Store(b.pdfLayout.Load())
	child.nav.base, child.nav.baseLoads = -1, -1
	if err := installCaptureInstrumentation(tab); err != nil {
		child.Close()
		return nil, err
	}
	if err := child.watchNavigation(); err != nil {
		child.Close()
		return nil, err
	}
	if err := child.watchSession(opts); err != nil {
		child.Close()
		return nil, err
	}
	if opts.Auth != nil {
		child.OnAuthBlocked(opts.AuthBlocked)
		if err := child.SetAuthHandler(opts.Auth); err != nil {
			child.Close()
			return nil, err
		}
	}
	if err := child.enableFetch(); err != nil {
		child.Close()
		return nil, err
	}
	return child, nil
}

// Close shuts down the tab and the Chromium process.
func (b *Browser) Close() {
	if b == nil {
		return
	}
	// Close gracefully so Chromium flushes cookies and storage to a
	// persistent profile; a plain cancel kills the process first, which
	// loses recent cookies on macOS. Bound the wait, then force it.
	b.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(b.tab, 5*time.Second)
		_ = chromedp.Cancel(ctx)
		cancel()
		b.cancelTab()
		b.cancelAlloc()
	})
}

// Private reports whether the tab may carry state from a profile, sign-in,
// or form interaction.
func (b *Browser) Private() bool {
	return b.private.Load()
}

// SetTabID updates the UI identity attached to events from this target.
func (b *Browser) SetTabID(id uint64) { b.tabID = id; b.options.TabID = id }

// Load navigates to url, waits for the load event, then gives late
// scripts up to settle to finish changing the DOM. timeout bounds the
// whole operation.
func (b *Browser) Load(ctx context.Context, url string, timeout, settle time.Duration) (*Page, error) {
	return b.LoadWaitFor(ctx, url, timeout, settle, "")
}

// LoadFresh navigates to the displayed URL, bypassing Chromium's caches.
// The live tab may be on a different URL when the displayed page came from disk.
func (b *Browser) LoadFresh(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*Page, error) {
	if a := b.active(); a != b {
		return a.LoadFresh(ctx, url, timeout, settle, waitFor)
	}
	b.reloadMu.Lock()
	defer b.reloadMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	setFresh := func(on bool) error {
		tab, cancel := context.WithTimeout(b.tab, 5*time.Second)
		defer cancel()
		_, cacheErr := chromedp.Call(tab, network.SetCacheDisabled, network.SetCacheDisabledParams{CacheDisabled: on})
		_, workerErr := chromedp.Call(tab, network.SetBypassServiceWorker, network.SetBypassServiceWorkerParams{Bypass: on})
		return errors.Join(cacheErr, workerErr)
	}
	defer setFresh(false)
	if err := setFresh(true); err != nil {
		return nil, fmt.Errorf("bypass browser cache: %w", err)
	}
	return b.LoadWaitFor(ctx, url, timeout, settle, waitFor)
}

// LoadWaitFor is Load with an optional CSS selector. When waitFor is set it
// replaces the settle heuristic: the page is captured once an element
// matching it exists. If none appears within timeout the error is a
// *WaitForError; a selector that is not valid CSS gives ErrBadSelector.
func (b *Browser) LoadWaitFor(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*Page, error) {
	if a := b.active(); a != b {
		return a.LoadWaitFor(ctx, url, timeout, settle, waitFor)
	}
	b.loadMu.Lock()
	defer b.loadMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.parent == nil {
		// A popup that opens during a plain load is not followed.
		b.popups.mu.Lock()
		b.popups.acted = false
		b.popups.mu.Unlock()
	}
	if u, err := neturl.Parse(url); err == nil && u.User != nil {
		b.private.Store(true)
	}
	if p, ok, err := LocalDocumentWithOptions(ctx, url, b.docOptions()); ok {
		return p, err
	}
	start := time.Now()
	b.nav.setResponse(mainResponse{})
	b.nav.clearAppLinkPending()
	if waitFor != "" {
		if err := b.checkSelector(ctx, waitFor); err != nil {
			return nil, err
		}
	}
	// Derive from the tab context so actions target this tab, but honor
	// cancellation from the caller as well. Time spent at an authentication
	// prompt does not count against timeout.
	runCtx, done := b.opContext(ctx, timeout)
	defer done()

	documentNav := &documentNavigation{ctx: runCtx, result: make(chan documentResponse, 1)}
	b.documentNav.Store(documentNav)
	defer b.documentNav.CompareAndSwap(documentNav, nil)
	_, navErr := chromedp.Run(runCtx, chromedp.Navigate(url))
	if documentNav.receiving.Load() {
		select {
		case r := <-documentNav.result:
			if r.err != nil {
				return nil, r.err
			}
			u, err := neturl.Parse(r.url)
			if err != nil {
				return nil, err
			}
			if r.kind == docs.Image {
				p, err := imagePage(r.body, u, r.media)
				if p != nil {
					p.HTTPStatus = r.status
					p.Elapsed = time.Since(start)
					p.FetchedAt = time.Now().UTC()
					p.ResponseHeaders = b.nav.response().headers
					p.CacheExcluded = b.Private() || u.User != nil
				}
				return p, err
			}
			p, err := convertPDF(ctx, u, bytes.NewReader(r.body), b.docOptions(), start, r.status)
			if p != nil {
				p.CacheExcluded = b.Private() || u.User != nil
				p.ServedCaptured = true
				if len(r.body) > 2<<20 {
					p.ServedTruncated = true
					p.ServedSource = string(r.body[:2<<20])
				} else {
					p.ServedSource = string(r.body)
				}
				p.ResponseHeaders = b.nav.response().headers
			}
			return p, err
		case <-runCtx.Done():
			return nil, fmt.Errorf("download document: %w", context.Cause(runCtx))
		}
	}
	if navErr != nil {
		if err := ctx.Err(); err != nil {
			// Cancelled before the page loaded. Chrome is still navigating;
			// the next Load would abort that navigation and get
			// ERR_ABORTED itself (#184). Stop it, so a server that never
			// answers does not hold the tab either.
			b.stopNavigation()
			return nil, err
		}
		// A navigation that timed out may still have produced a usable DOM.
		if !errors.Is(navErr, context.DeadlineExceeded) && !timedOut(runCtx) {
			return nil, navErr
		}
	}

	settled := false
	if waitFor != "" {
		if !b.waitForSelector(runCtx, waitFor) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, &WaitForError{Selector: waitFor, Timeout: timeout}
		}
		settled = true
	} else {
		settled = waitSettled(runCtx, settle, &b.nav)
	}
	if err := ctx.Err(); err != nil {
		// Cancelling the operation interrupts Chrome's navigation asynchronously.
		// Do not let the next Load start while that aborted navigation is still
		// reporting events against the shared tab.
		b.waitNavigationStopped()
		return nil, err
	}
	if waitFor == "" {
		b.scrollLazyContent(runCtx)
	}
	if err := ctx.Err(); err != nil {
		b.waitNavigationStopped()
		return nil, err
	}
	p, err := b.capture(ctx, url, start)
	if err := ctx.Err(); err != nil {
		b.waitNavigationStopped()
		return nil, err
	}
	if p != nil {
		p.Settled = settled
		b.captureServedSource(ctx, p)
		return b.convertDocument(ctx, p)
	}
	return p, err
}

// stopNavigation stops a navigation the caller cancelled and waits for
// Chrome to settle.
func (b *Browser) stopNavigation() {
	stopCtx, cancel := context.WithTimeout(b.tab, 2*time.Second)
	if c := chromedp.FromContext(b.tab); c != nil && c.Target != nil {
		_, _ = cdp.Call(stopCtx, c.Target, page.StopLoading, cdp.Empty{})
	}
	cancel()
	b.waitNavigationStopped()
}

func (b *Browser) waitNavigationStopped() {
	const tick = 25 * time.Millisecond
	deadline := time.Now().Add(2 * time.Second)
	// Run a command on the tab context after the cancelled operation's
	// commands. This drains chromedp's task queue before trusting the event
	// tracker; the abort event can arrive after the operation context ends.
	barrierCtx, cancel := context.WithDeadline(b.tab, deadline)
	_, _ = chromedp.Run(barrierCtx, chromedp.Evaluate[bool]("true"))
	cancel()
	idle := 0
	for idle < 4 && time.Now().Before(deadline) {
		if _, loading := b.nav.snapshot(); loading {
			idle = 0
		} else {
			idle++
		}
		time.Sleep(tick)
	}
}

// checkSelector rejects a selector the page's CSS parser does not accept,
// before any navigation starts.
func (b *Browser) checkSelector(ctx context.Context, sel string) error {
	ectx, cancel := context.WithTimeout(b.tab, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	ok, err := chromedp.Run(ectx, chromedp.Evaluate[bool](
		`(() => { try { document.querySelector(`+jsString(sel)+`); return true } catch (e) { return false } })()`))
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return fmt.Errorf("check selector: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w %q", ErrBadSelector, sel)
	}
	return nil
}

func jsString(s string) string {
	j, _ := json.Marshal(s)
	return string(j)
}

// waitForSelector polls until an element matching sel exists or ctx ends.
// After ctx ends it checks once more with a short fresh deadline, so a
// match that arrived during a slow navigation still counts.
func (b *Browser) waitForSelector(ctx context.Context, sel string) bool {
	probe := `document.querySelector(` + jsString(sel) + `) !== null`
	const tick = 100 * time.Millisecond
	for {
		if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](probe)); err == nil && ok {
			return true
		}
		select {
		case <-ctx.Done():
			if ctx.Err() != context.DeadlineExceeded && !timedOut(ctx) {
				return false
			}
			fctx, cancel := context.WithTimeout(b.tab, 2*time.Second)
			defer cancel()
			ok, err := chromedp.Run(fctx, chromedp.Evaluate[bool](probe))
			return err == nil && ok
		case <-time.After(tick):
		}
	}
}

// navStartWait bounds how long Snapshot waits for a navigation to begin
// after an action. Forms that never navigate (script-handled) fall back to
// the settle heuristic after this long.
const navStartWait = 1500 * time.Millisecond

// Snapshot waits for the current page to settle and captures it without
// navigating. When an action opened a popup, it captures the popup; when
// the popup closed, it captures the opener. Use it after an action (such as submitting a form) that
// changes the page. It first waits for a navigation that began after the
// action (Submit marks the starting point) and for that load to finish, so
// a slow response does not leave the old document mistaken for the result;
// when no navigation begins within navStartWait it falls back to settling
// the current document.
func (b *Browser) Snapshot(ctx context.Context, timeout, settle time.Duration) (*Page, error) {
	if a := b.active(); a != b {
		p, err := a.Snapshot(ctx, timeout, settle)
		if err != nil && ctx.Err() == nil && b.active() != a {
			// The popup closed during the wait. Show the opener.
			return b.Snapshot(ctx, timeout, settle)
		}
		return p, err
	}
	b.private.Store(true)
	start := time.Now()
	runCtx, done := b.opContext(ctx, timeout)
	defer done()
	base, baseLoads, baseURL := b.nav.takeBases()
	if baseURL == "" {
		baseURL, _ = chromedp.Run(runCtx, chromedp.Evaluate[string](`location.href`))
	}
	b.waitNavigation(runCtx, base)
	if a := b.active(); a != b {
		// The action opened a popup. Show it.
		done()
		return b.Snapshot(ctx, timeout, settle)
	}
	settled := waitSettled(runCtx, max(settle, 600*time.Millisecond), &b.nav)
	b.scrollLazyContent(runCtx)
	p, err := b.capture(ctx, "", start)
	if p != nil {
		p.Settled = settled
		b.nav.mu.Lock()
		documentLoaded := b.nav.loads > baseLoads
		b.nav.mu.Unlock()
		p.ClientNavigated = !documentLoaded && baseURL != "" && p.URL != baseURL
	}
	return p, err
}

// WaitFor waits on the current page, without navigating, until an element
// matches sel or timeout passes. An invalid selector gives ErrBadSelector, a
// timeout a *WaitForError.
func (b *Browser) WaitFor(ctx context.Context, sel string, timeout time.Duration) error {
	if a := b.active(); a != b {
		return a.WaitFor(ctx, sel, timeout)
	}
	if err := b.checkSelector(ctx, sel); err != nil {
		return err
	}
	runCtx, done := b.opContext(ctx, timeout)
	defer done()
	if !b.waitForSelector(runCtx, sel) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return &WaitForError{Selector: sel, Timeout: timeout}
	}
	return nil
}

// Capture gives late scripts up to settle to finish, then captures the
// current page without navigating or waiting for a navigation. Use
// Snapshot after an action that may navigate.
func (b *Browser) Capture(ctx context.Context, settle time.Duration) (*Page, error) {
	if a := b.active(); a != b {
		return a.Capture(ctx, settle)
	}
	b.private.Store(true)
	start := time.Now()
	runCtx, done := b.opContext(ctx, settle+5*time.Second)
	settled := waitSettled(runCtx, settle, &b.nav)
	b.scrollLazyContent(runCtx)
	done()
	p, err := b.capture(ctx, "", start)
	if p != nil {
		p.Settled = settled
	}
	return p, err
}

// waitNavigation waits up to navStartWait for a main-frame navigation
// newer than base, then for its load to finish (bounded by ctx).
func (b *Browser) waitNavigation(ctx context.Context, base int) bool {
	const tick = 25 * time.Millisecond
	deadline := time.Now().Add(navStartWait)
	for {
		starts, _ := b.nav.snapshot()
		if starts > base {
			break
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(tick):
		}
	}
	// Redirects can leave brief gaps between loads; require the loading
	// flag to stay clear for a few consecutive polls.
	idle := 0
	for idle < 4 {
		if _, loading := b.nav.snapshot(); loading {
			idle = 0
		} else {
			idle++
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(tick):
		}
	}
	return true
}

// capture reads the DOM with a fresh short deadline so a slow page still
// yields whatever DOM it has. The operation's own timeout does not stop it,
// but cancellation of the caller's ctx does: a cancelled load must not go on
// to capture and report success.
func (b *Browser) capture(ctx context.Context, url string, start time.Time) (*Page, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	capCtx, capCancel := context.WithTimeout(b.tab, 5*time.Second)
	defer capCancel()
	stop := context.AfterFunc(ctx, capCancel)
	defer stop()
	// Scan and capture in one task, so navigation cannot mix documents.
	raw, err := chromedp.Run(capCtx, chromedp.Evaluate[string](`(() => {
 const fields = JSON.parse(`+listFieldsJS+`);
 const root = document.documentElement;
 const clone = root ? root.cloneNode(true) : null;
 if (clone) {
   clone.querySelectorAll('input[type="password" i]').forEach(el => el.removeAttribute("value"));
   // Copy typed and chosen values into the snapshot so page view shows
   // them. fields already blanks credential values.
   for (const f of fields) {
     const live = document.querySelector(f.selector), copy = clone.querySelector(f.selector);
     if (!live || !copy) continue;
     if (f.type === "checkbox" || f.type === "radio") copy.toggleAttribute("checked", f.checked);
     else if (f.type === "select") copy.querySelectorAll("option").forEach((o, i) => { if (live.options[i] && live.options[i].selected !== live.options[i].defaultSelected) o.toggleAttribute("selected", live.options[i].selected); });
     else if (f.type === "textarea") { if (copy.textContent !== f.value) copy.textContent = f.value; }
     else if (!["password","submit","button","reset","image"].includes(f.type) && (copy.getAttribute("value") || "") !== f.value) copy.setAttribute("value", f.value);
   }
   // Keep rendered anchor labels for pagination. innerText alone falls
   // back to textContent on elements with display:none.
   const anchors = root.querySelectorAll("a[href]");
   clone.querySelectorAll("a[href]").forEach((copy, i) => {
     const anchor = anchors[i];
     if (typeof anchor.innerText !== "string") {
       copy.removeAttribute("data-bobo-link-label");
       return;
     }
     const rendered = anchor.getClientRects().length > 0 || getComputedStyle(anchor).display === "contents";
     const label = rendered ? anchor.innerText : "";
     if (label === anchor.textContent) copy.removeAttribute("data-bobo-link-label");
     else copy.setAttribute("data-bobo-link-label", label);
   });
 }
 const nav = performance.getEntriesByType("navigation")[0];
 return JSON.stringify({Fields:fields, HTML:clone ? clone.outerHTML : "", URL:location.href, Title:document.title, HTTPStatus:(nav && nav.responseStatus) || 0});
 })()`))
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("capture DOM: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var captured Page
	if err := json.Unmarshal([]byte(raw), &captured); err != nil {
		return nil, fmt.Errorf("decode DOM: %w", err)
	}
	if captured.URL == "" {
		captured.URL = url
	}
	captured.Title = strings.TrimSpace(captured.Title)
	end := time.Now()
	captured.FetchedAt = end.UTC()
	captured.Elapsed = end.Sub(start)
	captured.CacheExcluded = b.private.Load()
	if u, err := neturl.Parse(captured.URL); err == nil && u.User != nil {
		b.private.Store(true)
		captured.CacheExcluded = true
	}
	return &captured, nil
}

// waitSettled observes text-bearing DOM mutations and waits for a quiet
// period, bounded by the caller's settle window.
func waitSettled(ctx context.Context, settle time.Duration, nav *navState) bool {
	if settle <= 0 {
		return false
	}
	deadline := time.Now().Add(settle)
	const tick = 50 * time.Millisecond
	const quiet = 400 * time.Millisecond
	grace := min(1500*time.Millisecond, settle)
	const navigationWindow = 200 * time.Millisecond
	for time.Now().Before(deadline) {
		state, err := chromedp.Run(ctx, chromedp.Evaluate[struct {
			Ready       bool    `json:"ready"`
			Load        float64 `json:"load"`
			Mutation    float64 `json:"mutation"`
			Now         float64 `json:"now"`
			PendingRoot bool    `json:"pendingRoot"`
			Requests    int     `json:"requests"`
			RequestDone float64 `json:"requestDone"`
		}](`(() => {
 const roots = [...document.querySelectorAll('#root,#app,#__next,[data-reactroot]')];
 return {
   ready: document.readyState === 'complete' && !!window.__boboLoadTime,
   load: window.__boboLoadTime || 0,
   mutation: window.__boboTextMutationAt || 0,
   now: performance.now(),
   pendingRoot: !!window.__boboPendingHydrationRoot || (document.scripts.length > 0 && roots.some(r => !r.innerText.trim())),
   requests: window.__boboPendingRequests || 0,
   requestDone: window.__boboRequestDoneAt || 0
 };
})()`))
		if err != nil {
			return false
		}
		if state.Ready {
			quietFor := state.Now - state.Mutation
			loadGraceElapsed := state.Now-state.Load >= float64(grace/time.Millisecond)
			quietElapsed := quietFor >= float64(quiet/time.Millisecond)
			loading, appLinkPending := nav.settlingStatus()
			if appLinkPending {
				return false
			}
			navigationWindowElapsed := state.Now-state.Load >= float64(navigationWindow/time.Millisecond)
			// A fetch or XHR in flight, or one that just finished, may still
			// render: wait for it and for the render that follows.
			if state.Requests > 0 || (state.RequestDone > 0 && state.Now-state.RequestDone < float64(quiet/time.Millisecond)) {
				loading = true
			}
			if !loading && !state.PendingRoot && state.Mutation <= state.Load && navigationWindowElapsed {
				return true
			}
			if !loading && state.PendingRoot && loadGraceElapsed && quietElapsed {
				return true
			}
			if !loading && !state.PendingRoot && quietElapsed && navigationWindowElapsed {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(tick):
		}
	}
	return false
}

// scrollLazyContent gives short pages a small, bounded chance to load content
// guarded by intersection observers or infinite-scroll handlers.
func (b *Browser) scrollLazyContent(ctx context.Context) {
	const maxSteps = 8
	const budget = 1800 * time.Millisecond
	const stepWait = 80 * time.Millisecond
	deadline := time.Now().Add(budget)
	readState := func() (struct {
		Length int `json:"length"`
		Y      int `json:"y"`
		Height int `json:"height"`
		View   int `json:"view"`
	}, error) {
		return chromedp.Run(ctx, chromedp.Evaluate[struct {
			Length int `json:"length"`
			Y      int `json:"y"`
			Height int `json:"height"`
			View   int `json:"view"`
		}](`({length:document.body ? document.body.innerText.length : 0,y:scrollY,height:document.documentElement.scrollHeight,view:innerHeight})`))
	}
	state, err := readState()
	if err != nil || state.Length >= 1200 {
		return
	}
	evidence, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
 const lazy = [...document.querySelectorAll('img[loading="lazy"],iframe[loading="lazy"]')]
   .some(el => el.getBoundingClientRect().top > innerHeight);
 return lazy || !!window.__boboIntersectionObserverCreated;
})()`))
	if err != nil {
		return
	}
	if !evidence {
		startHeight := state.Height
		// Scroll events fire on the next rendering frame, so a fixed short
		// sleep can read the height before the page's scroll handlers run
		// (seen on a loaded CI machine). Resolve after our scroll listener,
		// which runs after the page's, plus one task for their microtasks;
		// give up after 250ms if no scroll event comes.
		_, err = chromedp.Run(ctx, chromedp.Evaluate[bool](`new Promise(resolve => {
 const done = () => setTimeout(() => resolve(true), 0);
 addEventListener('scroll', done, {once: true});
 setTimeout(() => resolve(false), 250);
 window.scrollBy(0, Math.max(300, Math.floor(innerHeight * 0.8)));
})`, chromedp.EvalAwaitPromise))
		if err != nil {
			return
		}
		state, err = readState()
		if err != nil || state.Height <= startHeight {
			_, _ = chromedp.Run(ctx, chromedp.Evaluate[any](`scrollTo(0,0)`))
			return
		}
	}
	for i := 0; i < maxSteps && time.Now().Before(deadline); i++ {
		if state.Y+state.View >= state.Height {
			break
		}
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
 window.scrollBy(0, Math.max(300, Math.floor(innerHeight * 0.8)));
 return true;
})()`))
		if err != nil || !ok {
			break
		}
		state, err = readState()
		if err != nil {
			break
		}
		if state.Y+state.View >= state.Height {
			break
		}
		select {
		case <-ctx.Done():
			_, _ = chromedp.Run(b.tab, chromedp.Evaluate[any](`scrollTo(0,0)`))
			return
		case <-time.After(stepWait):
		}
	}
	_, _ = chromedp.Run(ctx, chromedp.Evaluate[any](`scrollTo(0,0)`))
}

// DefaultProfileDir is where "-profile default" keeps the profile:
// $XDG_STATE_HOME/bobo/profile, or ~/.local/state/bobo/profile.
func DefaultProfileDir() (string, error) {
	base, err := defaultProfileBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "profile"), nil
}

// ResolveProfile turns the -profile flag value into a directory that
// exists with owner-only permissions. "" stays "" (ephemeral) and
// "default" maps to DefaultProfileDir.
func ResolveProfile(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	dir := v
	if v == "default" {
		var err error
		if dir, err = DefaultProfileDir(); err != nil {
			return "", err
		}
	}
	if err := ensurePrivateDir(dir, "profile dir"); err != nil {
		return "", err
	}
	return dir, nil
}

// SetPDFLayout chooses, for later loads, whether PDFs keep their columns and
// tables (true) or reflow as text (false).
func (b *Browser) SetPDFLayout(on bool) { b.pdfLayout.Store(on) }

// docOptions returns the converter options with the current PDF layout.
func (b *Browser) docOptions() docs.Options {
	o := b.documents
	o.PDFLayout = b.pdfLayout.Load()
	return o
}
