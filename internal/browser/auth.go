package browser

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/engine"
)

// authState holds the session's credentials. They live in memory only, are
// keyed by origin, and are never written anywhere.
type authState struct {
	mu       sync.Mutex
	handler  AuthHandler
	blocked  func(AuthChallenge)
	creds    map[string]AuthResponse // origin -> accepted-so-far credentials
	answered map[fetch.RequestID]bool
	clock    *opClock
}

const maxAnswered = 512

// OnAuthBlocked registers f, called (from another goroutine) for each
// challenge that was refused without asking because it did not come from the
// top-level page's own document request.
func (b *Browser) OnAuthBlocked(f func(AuthChallenge)) {
	b.auth.mu.Lock()
	b.auth.blocked = f
	b.auth.mu.Unlock()
}

// SetAuthHandler enables the CDP Fetch domain with handleAuthRequests and
// answers challenges from h. Credentials are cached per origin for the life
// of the Browser, so subresources and later pages do not prompt again; a
// rejected cached answer is dropped and h is asked with Retry set.
func (b *Browser) SetAuthHandler(h AuthHandler) error {
	b.auth.mu.Lock()
	b.auth.handler = h
	if b.auth.creds == nil {
		b.auth.creds = map[string]AuthResponse{}
		b.auth.answered = map[fetch.RequestID]bool{}
	}
	b.auth.mu.Unlock()
	return b.enableFetch()
}

// enableFetch installs one listener and enables Fetch once, independently of
// whether a caller has supplied an authentication handler.
func (b *Browser) enableFetch() error {
	b.fetchOnce.Do(func() {
		b.fetchErr = chromedp.Listen(b.tab, func(ev any) {
			switch e := ev.(type) {
			case *fetch.EventAuthRequired:
				// Never block the listener: chromedp delivers events serially.
				go b.answerAuth(e)
			case *fetch.EventRequestPaused:
				go b.resume(e)
			}
		})
		if b.fetchErr != nil {
			return
		}
		handleAuth := !b.lightpanda
		_, b.fetchErr = chromedp.Call(b.tab, fetch.Enable, fetch.EnableParams{HandleAuthRequests: &handleAuth})
	})
	return b.fetchErr
}

// resume fails heavy resources before network access and continues everything
// else, including documents, stylesheets, scripts and XHR/fetch.
func (b *Browser) resume(e *fetch.EventRequestPaused) {
	if b.lightpanda && e.Request != nil {
		u, err := url.Parse(e.Request.URL)
		if err != nil || u.User != nil || u.Scheme == "file" {
			_, _ = chromedp.Call(b.tab, fetch.FailRequest, fetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
			return
		}
	}
	if e.ResourceType == network.ResourceTypeDocument && b.isMainFrame(e.FrameID) && e.Request != nil {
		// A script can submit a form during a normal navigation. A redirect
		// back to a GET still belongs to that private browser session.
		u, _ := url.Parse(e.Request.URL)
		if e.Request.Method != "GET" || (u != nil && u.User != nil) {
			b.private.Store(true)
		}
	}
	if e.ResourceType == network.ResourceTypeDocument && e.Request != nil {
		// Grant before the document loads, so its first probe works.
		b.grantLocal(engine.Origin(e.Request.URL))
	}
	if b.blockResources {
		switch e.ResourceType {
		case network.ResourceTypeImage, network.ResourceTypeMedia, network.ResourceTypeFont:
			_, _ = chromedp.Call(b.tab, fetch.FailRequest, fetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
			return
		}
	}
	params := fetch.ContinueRequestParams{RequestID: e.RequestID}
	if !b.streamPause(e, &params) {
		_, _ = chromedp.Call(b.tab, fetch.ContinueRequest, params)
	}
}

func (b *Browser) answerAuth(e *fetch.EventAuthRequired) {
	var c AuthChallenge
	if e.AuthChallenge != nil {
		c = AuthChallenge{TabID: b.tabID, Origin: e.AuthChallenge.Origin, Realm: e.AuthChallenge.Realm,
			Scheme: e.AuthChallenge.Scheme, Proxy: e.AuthChallenge.Source == fetch.AuthChallengeSourceProxy}
	}
	var resp AuthResponse
	if b.mayPrompt(e, c) {
		resp = b.decideAuth(e.RequestID, c)
	} else {
		resp = AuthResponse{Cancel: true}
		b.auth.mu.Lock()
		blocked := b.auth.blocked
		b.auth.mu.Unlock()
		if blocked != nil {
			blocked(c)
		}
	}
	params := &fetch.AuthChallengeResponse{Response: fetch.AuthChallengeResponseResponseCancelAuth}
	if !resp.Cancel {
		// Chromium can reuse these credentials on later navigations without
		// delivering a new challenge.
		b.private.Store(true)
		params = &fetch.AuthChallengeResponse{Response: fetch.AuthChallengeResponseResponseProvideCredentials,
			Username: resp.Username, Password: resp.Password}
	}
	// The error is dropped on purpose: the request may be gone already, and
	// the params must never reach a log.
	_, _ = chromedp.Call(b.tab, fetch.ContinueWithAuth,
		fetch.ContinueWithAuthParams{RequestID: e.RequestID, AuthChallengeResponse: params})
}

// mayPrompt reports whether a challenge may reach the user or the credential
// cache: only the main frame's own document request, and for servers (not
// proxies) only when the challenger is the origin being loaded. Subresources
// and subframes, which a page can point at any origin, are refused so a page
// cannot raise a login prompt for an origin and realm of its choosing.
func (b *Browser) mayPrompt(e *fetch.EventAuthRequired, c AuthChallenge) bool {
	if e.ResourceType != network.ResourceTypeDocument {
		return false
	}
	if !b.isMainFrame(e.FrameID) {
		return false
	}
	if c.Proxy {
		return true
	}
	if e.Request == nil {
		return false
	}
	o := engine.Origin(c.Origin)
	return o != "" && o == engine.Origin(e.Request.URL)
}

func (b *Browser) isMainFrame(frame cdp.FrameID) bool {
	cc := chromedp.FromContext(b.tab)
	return cc == nil || cc.Target == nil || string(frame) == string(cc.Target.TargetID)
}

func (b *Browser) decideAuth(id fetch.RequestID, c AuthChallenge) AuthResponse {
	a := &b.auth
	key := strings.ToLower(c.Origin)
	a.mu.Lock()
	h := a.handler
	if h == nil {
		a.mu.Unlock()
		return AuthResponse{Cancel: true}
	}
	retry := a.answered[id]
	if retry {
		delete(a.creds, key) // the server rejected what we sent
	} else if cr, ok := a.creds[key]; ok {
		a.markAnswered(id)
		a.mu.Unlock()
		return cr
	}
	clock := a.clock
	a.mu.Unlock()

	c.Retry = retry
	// Time spent at a prompt must not count against the load timeout.
	clock.pause()
	resp := h(b.tab, c)
	clock.resume()

	a.mu.Lock()
	defer a.mu.Unlock()
	a.markAnswered(id)
	if !resp.Cancel {
		a.creds[key] = resp
	}
	return resp
}

// markAnswered remembers that id got credentials; a second challenge for it
// means they were refused. Callers hold a.mu.
func (a *authState) markAnswered(id fetch.RequestID) {
	if len(a.answered) >= maxAnswered {
		clear(a.answered)
	}
	a.answered[id] = true
}

// opClock is an operation timeout that can be paused while the user is
// answering an authentication prompt.
type opClock struct {
	mu     sync.Mutex
	timer  *time.Timer
	left   time.Duration
	since  time.Time
	paused int
	fire   func()
}

func newOpClock(d time.Duration, fire func()) *opClock {
	return &opClock{timer: time.AfterFunc(d, fire), left: d, since: time.Now(), fire: fire}
}

func (c *opClock) pause() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused++; c.paused == 1 && c.timer.Stop() {
		c.left = max(c.left-time.Since(c.since), time.Millisecond)
	}
}

func (c *opClock) resume() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused--; c.paused == 0 {
		c.since = time.Now()
		c.timer = time.AfterFunc(c.left, c.fire)
	}
}

func (c *opClock) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timer.Stop()
	c.paused = 1 << 20 // later resumes must not restart it
}

// opContext derives the context for one operation on the tab. It ends when
// the caller's ctx does or when timeout elapses, not counting prompts.
func (b *Browser) opContext(ctx context.Context, timeout time.Duration) (context.Context, func()) {
	runCtx, cancel := context.WithCancelCause(b.tab)
	clock := newOpClock(timeout, func() { cancel(context.DeadlineExceeded) })
	b.auth.mu.Lock()
	b.auth.clock = clock
	b.auth.mu.Unlock()
	stop := context.AfterFunc(ctx, func() { cancel(context.Canceled) })
	return runCtx, func() {
		stop()
		clock.stop()
		b.auth.mu.Lock()
		if b.auth.clock == clock {
			b.auth.clock = nil
		}
		b.auth.mu.Unlock()
		cancel(context.Canceled)
	}
}

// timedOut reports whether the operation ended by its timeout.
func timedOut(runCtx context.Context) bool {
	return context.Cause(runCtx) == context.DeadlineExceeded
}
