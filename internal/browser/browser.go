// Package browser drives a single headless Chromium instance over the
// Chrome DevTools Protocol. One browser process and one tab are reused for
// the whole session, so only the first navigation pays the startup cost.
package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

// Options configures the Chromium process.
type Options struct {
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
}

// Page is the post-script state of a loaded page.
type Page struct {
	URL   string // final URL after redirects
	Title string
	HTML  string // serialized DOM after scripts ran
	// Elapsed is the time from navigation start to DOM capture.
	Elapsed time.Duration
}

// Browser is a live headless Chromium with one reusable tab.
type Browser struct {
	tab         context.Context
	cancelTab   context.CancelFunc
	cancelAlloc context.CancelFunc
	closeOnce   sync.Once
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

// New starts Chromium and opens the tab. It blocks until the browser is up.
func New(opts Options) (*Browser, error) {
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	logger := log.New(logw, "chromedp: ", log.LstdFlags)

	execPath := opts.ExecPath
	if execPath == "" {
		execPath = FindChrome()
	}
	ua := opts.UserAgent
	if ua == "" {
		ua = DefaultUserAgent()
	}

	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts,
		chromedp.DisableGPU,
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
		if execPath == "" {
			return nil, fmt.Errorf("start chromium (none found; set BOBO_CHROME): %w", err)
		}
		return nil, fmt.Errorf("start chromium %s: %w", execPath, err)
	}
	return &Browser{tab: tab, cancelTab: cancelTab, cancelAlloc: cancelAlloc}, nil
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

// Load navigates to url, waits for the load event, then gives late
// scripts up to settle to finish changing the DOM. timeout bounds the
// whole operation.
func (b *Browser) Load(ctx context.Context, url string, timeout, settle time.Duration) (*Page, error) {
	start := time.Now()
	// Derive from the tab context so actions target this tab, but honor
	// cancellation from the caller as well.
	runCtx, cancel := context.WithTimeout(b.tab, timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()

	if _, err := chromedp.Run(runCtx, chromedp.Navigate(url)); err != nil {
		// A navigation that timed out may still have produced a usable DOM.
		if !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
	}

	waitSettled(runCtx, settle)
	return b.capture(url, start)
}

// Snapshot waits for the current page to settle and captures it without
// navigating. Use it after an action (such as submitting a form) that
// changes the page. A short pause first lets a pending navigation begin so
// the old document is not mistaken for the result.
func (b *Browser) Snapshot(ctx context.Context, timeout, settle time.Duration) (*Page, error) {
	start := time.Now()
	runCtx, cancel := context.WithTimeout(b.tab, timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	select {
	case <-runCtx.Done():
	case <-time.After(500 * time.Millisecond):
	}
	waitSettled(runCtx, max(settle, 600*time.Millisecond))
	return b.capture("", start)
}

// capture reads the DOM with a fresh short deadline so a slow page still
// yields whatever DOM it has.
func (b *Browser) capture(url string, start time.Time) (*Page, error) {
	capCtx, capCancel := context.WithTimeout(b.tab, 5*time.Second)
	defer capCancel()
	html, err := chromedp.Run(capCtx, chromedp.Evaluate[string](`document.documentElement ? document.documentElement.outerHTML : ""`))
	if err != nil {
		return nil, fmt.Errorf("capture DOM: %w", err)
	}
	loc, _ := chromedp.Run(capCtx, chromedp.Location())
	title, _ := chromedp.Run(capCtx, chromedp.Title())
	if loc == "" {
		loc = url
	}
	return &Page{URL: loc, Title: strings.TrimSpace(title), HTML: html, Elapsed: time.Since(start)}, nil
}

// waitSettled polls the DOM size until it stops changing for two
// consecutive samples or the settle window ends.
func waitSettled(ctx context.Context, settle time.Duration) {
	if settle <= 0 {
		return
	}
	deadline := time.Now().Add(settle)
	const tick = 150 * time.Millisecond
	last, stable := -1, 0
	for time.Now().Before(deadline) {
		n, err := chromedp.Run(ctx, chromedp.Evaluate[int](
			`document.readyState === "complete" && document.body ? document.body.innerHTML.length : -1`))
		if err != nil {
			return
		}
		if n >= 0 && n == last {
			stable++
			if stable >= 2 {
				return
			}
		} else {
			stable = 0
		}
		last = n
		select {
		case <-ctx.Done():
			return
		case <-time.After(tick):
		}
	}
}

// DefaultProfileDir is where "-profile default" keeps the profile:
// $XDG_STATE_HOME/bobo/profile, or ~/.local/state/bobo/profile.
func DefaultProfileDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "bobo", "profile"), nil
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
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("profile dir: %w", err)
	}
	return dir, nil
}
