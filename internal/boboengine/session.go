package boboengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	htmlstd "html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
	"github.com/AriT93/bobo/internal/engineproc"
	"github.com/AriT93/bobo/internal/httpengine"
	"github.com/AriT93/bobo/internal/opclock"
	"github.com/AriT93/bobo/internal/pagedoc"
)

// emptyTextSettleWait gives an initially empty, unsettled page time to finish
// replacing a loading shell before capture. Kept as a variable for fast tests.
var emptyTextSettleWait = 8 * time.Second

func (s *Session) operation(ctx context.Context, timeout time.Duration) (context.Context, func()) {
	s.mu.Lock()
	ctx, cancel := context.WithCancelCause(ctx)
	clock := opclock.New(timeout, func() { cancel(context.DeadlineExceeded) })
	s.shared.mu.Lock()
	s.clocks[s.id] = clock
	s.shared.mu.Unlock()
	if s.ctx.Err() != nil {
		cancel(errClosed)
	}
	s.face(s.InPopup())
	stop := context.AfterFunc(s.ctx, func() { cancel(errClosed) })
	return ctx, func() {
		stop()
		clock.Stop()
		cancel(context.Canceled)
		s.shared.mu.Lock()
		delete(s.clocks, s.id)
		s.shared.mu.Unlock()
		s.mu.Unlock()
	}
}

func (s *Session) LoadFresh(ctx context.Context, address string, timeout, settle time.Duration, sel string) (*engine.Page, error) {
	return s.loadAddress(ctx, address, timeout, settle, sel, true)
}

func (s *Session) LoadWaitFor(ctx context.Context, address string, timeout, settle time.Duration, sel string) (*engine.Page, error) {
	return s.loadAddress(ctx, address, timeout, settle, sel, false)
}

func (s *Session) loadAddress(ctx context.Context, address string, timeout, settle time.Duration, sel string, fresh bool) (*engine.Page, error) {
	ctx, end := s.operation(ctx, timeout)
	defer end()
	if s.ctx.Err() != nil {
		return nil, errClosed
	}
	opts := s.opts.Documents
	opts.PDFLayout = s.pdf.Load()
	if p, ok, err := pagedoc.Local(ctx, address, opts); ok {
		if err == nil {
			s.replace(nil, p)
		}
		return p, err
	}
	return s.load(ctx, ipc.PageOpenParams{URL: address, Fresh: fresh}, settle, sel, timeout)
}

func (s *Session) replace(p *engineproc.Page, static *engine.Page) {
	if s.page != nil {
		s.disown(s.page)
		s.page.Close(context.Background())
	}
	if p != nil {
		s.own(p)
	}
	s.page, s.static = p, static
	s.token = ""
	s.last = ""
}

// openOnly makes load return no page as soon as the document has begun.
const openOnly time.Duration = -1

func (s *Session) load(ctx context.Context, a ipc.PageOpenParams, settle time.Duration, sel string, timeout time.Duration) (*engine.Page, error) {
	start := time.Now()
	for range 21 {
		a.Tab = s.id
		p, err := s.proc.OpenPage(ctx, a, nil)
		if err != nil {
			if ctx.Err() != nil {
				return nil, context.Cause(ctx)
			}
			return nil, fmt.Errorf("load page: %w", err)
		}
		if p.Static {
			body, err := p.Source(ctx)
			p.Close(context.Background())
			if err != nil {
				return nil, err
			}
			u, err := url.Parse(p.URL, nil)
			if err != nil {
				return nil, err
			}
			h := http.Header{}
			for k, v := range p.Headers {
				h.Set(k, v)
			}
			opts := s.opts.Documents
			opts.PDFLayout = s.pdf.Load()
			doc, err := httpengine.ConvertResponse(ctx, &fetch.Response{URL: u, Header: h, Status: p.Status, Body: io.NopCloser(bytes.NewReader(body))}, opts)
			if err != nil {
				return nil, err
			}
			doc.CacheExcluded = doc.CacheExcluded || s.Private()
			s.replace(nil, doc)
			return doc, nil
		}
		s.replace(p, nil)
		if settle == openOnly {
			return nil, nil
		}
		doc, err := s.capture(ctx, p, settle, sel, timeout)
		if err != nil {
			s.replace(nil, nil)
			if ctx.Err() != nil {
				err = context.Cause(ctx)
			}
			return nil, err
		}
		if n, err := p.Pending(ctx); err != nil {
			return nil, err
		} else if n.ID != 0 {
			a = follow(n)
			continue
		}
		doc.Elapsed = time.Since(start)
		s.last = doc.URL
		return doc, nil
	}
	return nil, errors.New("too many navigations")
}

func follow(n ipc.PageNavigation) ipc.PageOpenParams {
	return ipc.PageOpenParams{From: n.Page, Navigation: n.ID}
}

func (s *Session) capture(ctx context.Context, p *engineproc.Page, settle time.Duration, sel string, timeout time.Duration) (*engine.Page, error) {
	if p == nil {
		if s.static != nil {
			doc := *s.static
			return &doc, nil
		}
		return nil, errors.New("no page loaded")
	}
	var stable bool
	if sel != "" {
		if err := waitFor(ctx, p, sel, timeout); err != nil {
			return nil, err
		}
		stable = true
	} else {
		quiet := min(settle, 400*time.Millisecond)
		if settle >= 2*time.Second {
			quiet = 2 * time.Second
		}
		result, err := p.Settle(ctx, quiet, settle)
		if err != nil {
			return nil, err
		}
		stable = result.Settled
		if !stable {
			text, err := renderedBodyText(ctx, p)
			if err != nil {
				return nil, err
			}
			if text == "" {
				stable, err = waitForBodyText(ctx, p)
				if err != nil {
					return nil, err
				}
			}
		}
		pagejs.ScrollLazyContent(ctx, result.Lazy, func(ctx context.Context, src string) (string, error) {
			v, err := p.Eval(ctx, "bobo", src)
			return v.Text, err
		})
	}
	info, html, err := p.Document(ctx, ipc.DocumentParams{Labels: true})
	if err != nil {
		return nil, err
	}
	doc := &engine.Page{URL: info.URL, Title: info.Title, HTML: html, HTTPStatus: p.Status, ResponseHeaders: p.Headers, CacheExcluded: s.Private() || p.NoStore, Settled: stable, FetchedAt: time.Now().UTC()}
	if fields, err := s.fields(ctx, p); err == nil && len(fields) > 0 {
		doc.Fields = fields
		if v, err := p.Eval(ctx, "bobo", pagejs.CaptureControls(s.token)); err == nil {
			var copy struct{ HTML string }
			if json.Unmarshal([]byte(v.Text), &copy) == nil && copy.HTML != "" {
				doc.HTML = copy.HTML
			}
		}
	}
	for _, f := range doc.Fields {
		if f.Frame != 0 && f.Visible {
			doc.HTML += fmt.Sprintf(`<input type="file" data-bobo-id="%s" aria-label="%s">`, htmlstd.EscapeString(strings.TrimSuffix(strings.TrimPrefix(f.Selector, `[data-bobo-id="`), `"]`)), htmlstd.EscapeString(f.Origin+" "+f.Label))
		}
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if p.Status != 0 {
		body, err := p.Source(ctx)
		if err != nil {
			return nil, err
		}
		pagedoc.SetServed(doc, body)
	}
	return doc, nil
}

const bodyTextScript = `(document.body?.innerText ?? '').trim()`

func renderedBodyText(ctx context.Context, p *engineproc.Page) (string, error) {
	v, err := p.Eval(ctx, "bobo", bodyTextScript)
	return v.Text, err
}

func waitForBodyText(ctx context.Context, p *engineproc.Page) (bool, error) {
	deadline := time.Now().Add(emptyTextSettleWait)
	lastText := ""
	for time.Until(deadline) > 0 {
		step := min(time.Until(deadline), 500*time.Millisecond)
		result, err := p.Settle(ctx, 400*time.Millisecond, step)
		if err != nil {
			return false, err
		}
		if result.Settled {
			return true, nil
		}
		text, err := renderedBodyText(ctx, p)
		if err != nil {
			return false, err
		}
		if text != "" && text == lastText {
			return false, nil
		}
		lastText = text
	}
	return false, nil
}

func (s *Session) Capture(ctx context.Context, settle time.Duration) (*engine.Page, error) {
	ctx, end := s.operation(ctx, 30*time.Second)
	defer end()
	return s.shown(ctx, func(n ipc.PageNavigation) (*engine.Page, error) {
		if n.ID != 0 {
			return s.load(ctx, follow(n), settle, "", 0)
		}
		return s.capture(ctx, s.page, settle, "", 0)
	})
}

func (s *Session) Snapshot(ctx context.Context, timeout, settle time.Duration) (*engine.Page, error) {
	ctx, end := s.operation(ctx, timeout)
	defer end()
	return s.shown(ctx, func(n ipc.PageNavigation) (*engine.Page, error) {
		if n.ID != 0 {
			return s.load(ctx, follow(n), settle, "", timeout)
		}
		return s.snapshot(ctx, timeout, settle)
	})
}

func (s *Session) snapshot(ctx context.Context, timeout, settle time.Duration) (*engine.Page, error) {
	doc, err := s.capture(ctx, s.page, settle, "", 0)
	if err == nil && s.page != nil {
		doc.ClientNavigated = s.last != doc.URL
		s.last = doc.URL
		if n, err := s.page.Pending(ctx); err != nil {
			return nil, err
		} else if n.ID != 0 {
			return s.load(ctx, follow(n), settle, "", timeout)
		}
	}
	return doc, err
}

func (s *Session) CurrentURL(ctx context.Context) (string, error) {
	ctx, end := s.operation(ctx, 30*time.Second)
	defer end()
	if s.ctx.Err() != nil {
		return "", errClosed
	}
	if s.static != nil {
		return s.static.URL, nil
	}
	if s.page == nil {
		return "", errors.New("no page loaded")
	}
	v, err := s.page.Eval(ctx, "bobo", "location.href")
	if err != nil {
		return "", err
	}
	if engine.Origin(v.Text) == s.page.Origin {
		return v.Text, nil
	}
	return s.page.URL, nil
}

func waitFor(ctx context.Context, p *engineproc.Page, sel string, timeout time.Duration) error {
	v, err := p.Eval(ctx, "bobo", pagejs.ValidSelector(sel))
	if err != nil {
		return err
	}
	if v.Text != "true" {
		return engine.ErrBadSelector
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		v, err := p.Eval(ctx, "bobo", pagejs.Selector(sel))
		if errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			return &engine.WaitForError{Selector: sel, Timeout: timeout}
		}
		if err != nil {
			return err
		}
		if v.Text == "true" {
			return nil
		}
		select {
		case <-ctx.Done():
			if errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
				return &engine.WaitForError{Selector: sel, Timeout: timeout}
			}
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (s *Session) WaitFor(ctx context.Context, sel string, timeout time.Duration) error {
	ctx, end := s.operation(ctx, timeout)
	defer end()
	if s.page == nil {
		return errors.New("no live page")
	}
	return waitFor(ctx, s.page, sel, timeout)
}

func (s *Session) WaitNavigation(ctx context.Context, timeout time.Duration) (engine.Change, error) {
	ctx, end := s.operation(ctx, timeout)
	defer end()
	if s.page == nil {
		return 0, errors.New("no live page")
	}
	select {
	case <-s.page.Changed():
		return engine.Navigated, nil
	case <-s.page.Done():
		return 0, s.page.Err()
	case <-ctx.Done():
		if errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			return 0, &engine.NavWaitError{Timeout: timeout}
		}
		return 0, ctx.Err()
	}
}

func (s *Session) WaitChange(ctx context.Context, textAfter time.Time) (engine.Change, error) {
	s.mu.Lock()
	s.face(s.InPopup())
	p, lastURL, turned := s.page, s.last, s.pop.turns()
	s.mu.Unlock()
	if p == nil {
		return 0, errors.New("no live page")
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var last string
	first := true
	for {
		v, err := p.Eval(ctx, "bobo", `JSON.stringify([location.href,document.body && document.body.innerText])`)
		select {
		case <-turned:
			return engine.Navigated, nil // to or from a popup
		default:
		}
		if err != nil {
			return 0, err
		}
		var state []string
		if err := json.Unmarshal([]byte(v.Text), &state); err != nil || len(state) != 2 {
			return 0, errors.New("invalid page state")
		}
		if state[0] != lastURL {
			return engine.ClientNavigated, nil
		}
		if !first && last != state[1] && !time.Now().Before(textAfter) {
			return engine.TextChanged, nil
		}
		if first {
			first = false
			last = state[1]
		}
		select {
		case <-p.Changed():
			return engine.Navigated, nil // Capture and Snapshot load the page
		case <-turned:
			return engine.Navigated, nil
		case <-p.Done():
			return 0, p.Err()
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-ticker.C:
		}
	}
}
