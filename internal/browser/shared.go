package browser

import (
	"context"
	"fmt"

	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/engine"
)

// Host is one Chromium process that hands out isolated sessions. Each
// session is a *Browser in its own browser context (its own cookies, cache
// and storage), so nothing carries from one session to the next. The
// DevTools endpoint stays private to this process.
type Host struct {
	ctx         context.Context // first target; keeps the browser alive
	cancelCtx   context.CancelFunc
	cancelAlloc context.CancelFunc
	opts        Options
}

// NewHost starts Chromium. Only ExecPath, NoSandbox, UserAgent and Log of
// opts apply to the process; a persistent ProfileDir is not supported
// because sessions must not share state.
func NewHost(opts Options) (*Host, error) {
	if err := checkSandbox(opts); err != nil {
		return nil, err
	}
	opts.ProfileDir = ""
	allocOpts, execPath := execAllocatorOptions(opts)
	logger := newLogger(opts)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	ctx, cancelCtx := chromedp.NewContext(allocCtx,
		chromedp.WithLogf(logger.Printf), chromedp.WithErrorf(logger.Printf))
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[chromedp.Void]("0")); err != nil {
		cancelCtx()
		cancelAlloc()
		if execPath == "" {
			return nil, fmt.Errorf("start chromium (none found; set BOBO_CHROME): %w", err)
		}
		return nil, fmt.Errorf("start chromium %s: %w", execPath, err)
	}
	return &Host{ctx: ctx, cancelCtx: cancelCtx, cancelAlloc: cancelAlloc, opts: opts}, nil
}

// Alive reports whether the Chromium process is still running.
func (h *Host) Alive() bool { return h.ctx.Err() == nil }

// NewSession opens a fresh browser context with one tab. opts supplies the
// per-session settings: AllowHeavyResources, Auth, AuthBlocked, LocalAccess,
// OnEvent and Documents. Close the result to dispose the context.
func (h *Host) NewSession(opts Options) (engine.Session, error) {
	if opts.TabID == 0 {
		opts.TabID = 1
	}
	// Logging options belong to the browser connection, which sessions share.
	tab, cancelTab := chromedp.NewContext(h.ctx, chromedp.WithNewBrowserContext())
	if _, err := chromedp.Run(tab, chromedp.Evaluate[chromedp.Void]("0")); err != nil {
		cancelTab()
		return nil, fmt.Errorf("open browser context: %w", err)
	}
	b := &Browser{tabID: opts.TabID, tab: tab, cancelTab: cancelTab, cancelAlloc: func() {}, blockResources: !opts.AllowHeavyResources, documents: opts.Documents, options: opts}
	b.pdfLayout.Store(opts.Documents.PDFLayout)
	b.nav.base = -1
	b.nav.baseLoads = -1
	if err := installCaptureInstrumentation(tab); err != nil {
		b.Close()
		return nil, fmt.Errorf("install capture observer: %w", err)
	}
	if err := b.watchNavigation(); err != nil {
		b.Close()
		return nil, fmt.Errorf("watch navigation: %w", err)
	}
	if err := b.watchSession(opts); err != nil {
		b.Close()
		return nil, err
	}
	if opts.Auth != nil {
		b.OnAuthBlocked(opts.AuthBlocked)
		if err := b.SetAuthHandler(opts.Auth); err != nil {
			b.Close()
			return nil, fmt.Errorf("enable authentication: %w", err)
		}
	}
	if err := b.enableFetch(); err != nil {
		b.Close()
		return nil, fmt.Errorf("enable request interception: %w", err)
	}
	return b, nil
}

// Close stops Chromium.
func (h *Host) Close() {
	h.cancelCtx()
	h.cancelAlloc()
}
