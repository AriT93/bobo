package firefox

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
	"github.com/AriT93/bobo/internal/opclock"
	"github.com/AriT93/bobo/internal/pagedoc"
)

func (t *tab) docOptions() docs.Options {
	opts := t.opts.Documents
	opts.PDFLayout = t.layout.Load()
	return opts
}

func (t *tab) operationContext(ctx context.Context, timeout time.Duration) (context.Context, func()) {
	run, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(t.ctx, func() { cancel(context.Canceled) })
	clock := opclock.New(timeout, func() { cancel(context.DeadlineExceeded) })
	t.host.mu.Lock()
	t.clock = clock
	t.operation = run
	t.host.mu.Unlock()
	return run, func() {
		stop()
		clock.Stop()
		cancel(context.Canceled)
		t.host.mu.Lock()
		t.clock = nil
		t.operation = nil
		t.host.mu.Unlock()
	}
}

func (t *tab) LoadWaitFor(ctx context.Context, url string, timeout, settle time.Duration, selector string) (*engine.Page, error) {
	return t.load(ctx, url, timeout, settle, selector, false)
}

func (t *tab) LoadFresh(ctx context.Context, url string, timeout, settle time.Duration, selector string) (*engine.Page, error) {
	return t.load(ctx, url, timeout, settle, selector, true)
}

func (t *tab) load(ctx context.Context, address string, timeout, settle time.Duration, selector string, fresh bool) (*engine.Page, error) {
	t.op.Lock()
	defer t.op.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a := t.target()
	if p, ok, err := pagedoc.Local(ctx, address, a.docOptions()); ok {
		return p, err
	}
	if appLink(address) {
		t.host.mu.Lock()
		t.emit(engine.EventAppLink, address, nil)
		t.host.mu.Unlock()
		return nil, errors.New("external application link")
	}
	if engine.Origin(address) == "" && address != "about:blank" && !strings.HasPrefix(address, "data:") && !strings.HasPrefix(address, "file:") {
		return nil, errors.New("unsupported Firefox URL")
	}
	start := time.Now()
	run, done := a.operationContext(ctx, timeout)
	defer done()
	if selector != "" {
		if err := a.checkSelector(run, selector); err != nil {
			return nil, err
		}
	}
	if fresh {
		cache := bidi.CacheBehavior{Contexts: []string{a.id}, CacheBehavior: "bypass"}
		if err := t.SetCacheBehavior(run, cache); err != nil {
			return nil, err
		}
		defer func() {
			restore, cancel := context.WithTimeout(t.ctx, 2*time.Second)
			defer cancel()
			cache.CacheBehavior = "default"
			_ = t.SetCacheBehavior(restore, cache)
		}()
	}
	t.host.mu.Lock()
	t.acted = false
	a.action = -1
	a.direct = true
	a.directOrigin = engine.Origin(address)
	a.failure = nil
	a.loading = true
	a.nav = ""
	a.response = bidi.NetworkEvent{}
	t.host.mu.Unlock()
	defer func() {
		t.host.mu.Lock()
		a.direct = false
		a.directOrigin = ""
		t.host.mu.Unlock()
	}()
	nav, err := t.Navigate(run, bidi.NavigateOptions{Context: a.id, URL: address, Wait: "none"})
	if err == nil {
		if nav.Navigation == "" {
			t.host.mu.Lock()
			a.loading = false
			t.host.mu.Unlock()
		}
		err = a.waitLoad(run)
	} else if retargeted(err) {
		// The events of the response may still be on their way.
		wait, cancel := context.WithTimeout(run, time.Second)
		_ = a.waitLoad(wait)
		cancel()
		err = errDownload
	}
	if ctx.Err() != nil || run.Err() != nil {
		a.stop()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if selector != "" {
			return nil, &engine.WaitForError{Selector: selector, Timeout: timeout}
		}
		if err != nil {
			return nil, context.Cause(run)
		}
	}
	if errors.Is(err, errDownload) {
		return a.download(run, start)
	}
	if err != nil {
		return nil, err
	}
	settled := false
	if selector != "" {
		if err := a.waitSelector(run, selector, timeout); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		settled = true
	} else {
		settled = a.settle(run, settle)
		a.scroll(run)
	}
	if err := a.insecureForm(run); err != nil {
		return nil, err
	}
	return a.capture(ctx, start, settled, false, true)
}

func (t *tab) stop() {
	ctx, cancel := context.WithTimeout(t.ctx, time.Second)
	defer cancel()
	_, _ = t.evaluate(ctx, "window.stop()", false)
}

func (t *tab) waitLoad(ctx context.Context) error {
	for {
		t.host.mu.Lock()
		loading, err, changed := t.loading, t.failure, t.changed
		t.host.mu.Unlock()
		if !loading || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-changed:
		}
	}
}

func (t *tab) checkSelector(ctx context.Context, selector string) error {
	var valid bool
	if err := t.value(ctx, pagejs.ValidSelector(selector), &valid); err != nil {
		return err
	}
	if !valid {
		return engine.ErrBadSelector
	}
	return nil
}

func (t *tab) WaitFor(ctx context.Context, selector string, timeout time.Duration) error {
	run, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	a := t.target()
	if err := a.checkSelector(run, selector); err != nil {
		return err
	}
	err := a.waitSelector(run, selector, timeout)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (t *tab) waitSelector(ctx context.Context, selector string, timeout time.Duration) error {
	expr := pagejs.Selector(selector)
	for ctx.Err() == nil {
		var found bool
		if t.value(ctx, expr, &found) == nil && found {
			return nil
		}
		if !delay(ctx, 100*time.Millisecond) {
			break
		}
	}
	return &engine.WaitForError{Selector: selector, Timeout: timeout}
}

func (t *tab) Snapshot(ctx context.Context, timeout, settle time.Duration) (*engine.Page, error) {
	t.op.Lock()
	defer t.op.Unlock()
	start := time.Now()
	run, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	grace := time.Now().Add(1500 * time.Millisecond)
	for {
		t.host.mu.Lock()
		a := t.active()
		pending := a.action >= 0 && a.action == a.generation && a.actionURL == a.url
		if a.parent != nil && a.url == "about:blank" {
			pending = true
		}
		loading := a.loading
		t.host.mu.Unlock()
		if !loading && (!pending || time.Now().After(grace)) {
			settled := a.settle(run, max(settle, 600*time.Millisecond))
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			t.host.mu.Lock()
			if a != t.active() || a.loading && run.Err() == nil {
				t.host.mu.Unlock()
				continue
			}
			client := a.action >= 0 && a.generation == a.action && a.actionURL != a.url
			a.action = -1
			t.host.mu.Unlock()
			if err := a.insecureForm(run); err != nil {
				return nil, err
			}
			return a.capture(ctx, start, settled, client, false)
		}
		if !delay(run, 25*time.Millisecond) {
			return nil, run.Err()
		}
	}
}

func (t *tab) Capture(ctx context.Context, settle time.Duration) (*engine.Page, error) {
	t.op.Lock()
	defer t.op.Unlock()
	a := t.target()
	start := time.Now()
	return a.capture(ctx, start, a.settle(ctx, settle), false, false)
}

func (t *tab) capture(ctx context.Context, start time.Time, settled, client, served bool) (*engine.Page, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var p engine.Page
	if err := t.json(ctx, pagejs.Capture, &p); err != nil {
		return nil, err
	}
	p.Title = strings.TrimSpace(p.Title)
	p.FetchedAt = time.Now().UTC()
	p.Elapsed = p.FetchedAt.Sub(start)
	p.CacheExcluded = t.Private() || !served
	p.Settled = settled
	p.ClientNavigated = client
	if !served {
		return &p, nil
	}
	return t.convert(ctx, &p)
}

// retargeted reports whether Firefox answered a navigation with the error of a
// response that became a download. Usually it sends an event instead.
func retargeted(err error) bool {
	var e *bidi.Error
	return errors.As(err, &e) && strings.Contains(e.Message, "NS_BINDING_RETARGETED")
}
