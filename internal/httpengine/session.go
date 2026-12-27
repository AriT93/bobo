package httpengine

import (
	"context"
	"fmt"
	"net/http"
	neturl "net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andybalholm/cascadia"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagedoc"
)

// shared is the state tabs have in common.
type shared struct {
	ctx    context.Context
	cancel context.CancelFunc
	jar    *fetch.Jar
	unlock func()
	// proxy replaces the environment's proxy choice in tests.
	proxy func(*http.Request) (*neturl.URL, error)

	mu       sync.Mutex
	grants   []string
	reported map[string]bool
	// creds are kept in memory only, keyed by origin.
	creds   map[string]engine.AuthResponse
	private bool
}

// Session is one tab. It holds one parsed document.
type Session struct {
	sh     *shared
	ctx    context.Context
	cancel context.CancelFunc
	opts   engine.Options
	root   bool

	pdfLayout atomic.Bool
	private   atomic.Bool
	loadMu    sync.Mutex // one navigation at a time

	mu      sync.Mutex // guards doc, pending and the document's contents
	doc     *document
	pending *navigation // a form submission that Snapshot sends
}

// New opens a session with its own cookies, or those of Options.ProfileDir.
func New(opts engine.Options) (*Session, error) {
	sh := &shared{unlock: func() {}, grants: append([]string(nil), opts.LocalAccess...),
		reported: map[string]bool{}, creds: map[string]engine.AuthResponse{}}
	if opts.ProfileDir != "" {
		jar, unlock, err := openProfile(opts.ProfileDir)
		if err != nil {
			return nil, err
		}
		sh.jar, sh.unlock, sh.private = jar, unlock, true
	} else {
		sh.jar, _ = fetch.NewJar(nil, true)
	}
	sh.ctx, sh.cancel = context.WithCancel(context.Background())
	if opts.TabID == 0 {
		opts.TabID = 1
	}
	s := newSession(sh, opts)
	s.root = true
	return s, nil
}

func newSession(sh *shared, opts engine.Options) *Session {
	s := &Session{sh: sh, opts: opts}
	s.ctx, s.cancel = context.WithCancel(sh.ctx)
	s.pdfLayout.Store(opts.Documents.PDFLayout)
	return s
}

// NewTab opens a session that shares cookies and credentials with s.
func (s *Session) NewTab(id uint64) (engine.Session, error) {
	if err := alive(s.ctx); err != nil {
		return nil, err
	}
	opts := s.opts
	opts.TabID = id
	child := newSession(s.sh, opts)
	child.private.Store(s.private.Load())
	child.pdfLayout.Store(s.pdfLayout.Load())
	return child, nil
}

// Close stops the session. Closing the first session stops its tabs too and
// releases the profile.
func (s *Session) Close() {
	s.cancel()
	if !s.root {
		return
	}
	s.sh.cancel()
	s.sh.mu.Lock()
	defer s.sh.mu.Unlock()
	s.sh.unlock()
	s.sh.unlock = func() {}
}

// Private reports whether the session may carry state from a profile,
// sign-in or form.
func (s *Session) Private() bool {
	s.sh.mu.Lock()
	defer s.sh.mu.Unlock()
	return s.sh.private || s.private.Load()
}

// SetPDFLayout chooses, for later loads, whether PDFs keep their columns.
func (s *Session) SetPDFLayout(on bool) { s.pdfLayout.Store(on) }

// AllowLocalAccess lets origin reach this computer for the rest of the
// session. Reload the page to try again.
func (s *Session) AllowLocalAccess(origin string) error {
	o := engine.Origin(origin)
	if o == "" {
		return fmt.Errorf("not an http(s) origin")
	}
	s.sh.mu.Lock()
	defer s.sh.mu.Unlock()
	s.sh.grants = append(s.sh.grants, o)
	return nil
}

// LoadWaitFor loads url. No script runs, so the document is checked for
// waitFor once.
func (s *Session) LoadWaitFor(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*engine.Page, error) {
	return s.load(ctx, url, timeout, waitFor, false)
}

// LoadFresh is LoadWaitFor with caches between here and the server bypassed.
func (s *Session) LoadFresh(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*engine.Page, error) {
	return s.load(ctx, url, timeout, waitFor, true)
}

func (s *Session) load(ctx context.Context, url string, timeout time.Duration, waitFor string, fresh bool) (*engine.Page, error) {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := alive(s.ctx); err != nil {
		return nil, err
	}
	var selector cascadia.SelectorGroup
	if waitFor != "" {
		var err error
		if selector, err = cascadia.ParseGroup(waitFor); err != nil {
			return nil, fmt.Errorf("%w %q", engine.ErrBadSelector, waitFor)
		}
	}
	// A cancelled load leaves the old document; a failed one does not.
	s.mu.Lock()
	s.pending = nil
	s.mu.Unlock()
	docOpts := s.opts.Documents
	docOpts.PDFLayout = s.pdfLayout.Load()
	if p, ok, err := pagedoc.Local(ctx, url, docOpts); ok {
		if err == nil {
			s.setDocument(staticDocument(p))
		}
		if err != nil {
			s.failed(ctx)
		}
		return p, err
	}
	nav, err := userNavigation(url)
	if err != nil {
		return nil, err
	}
	nav.fresh = fresh
	doc, err := s.navigate(ctx, nav, timeout)
	if err != nil {
		s.failed(ctx)
		return nil, err
	}
	s.setDocument(doc)
	s.mu.Lock()
	defer s.mu.Unlock()
	if selector != nil && !doc.matches(selector) {
		return nil, &engine.WaitForError{Selector: waitFor, Timeout: timeout}
	}
	return s.capture(doc), nil
}

// failed drops the document after a navigation that ended in an error.
func (s *Session) failed(ctx context.Context) {
	if ctx.Err() == nil {
		s.setDocument(nil)
	}
}

// setDocument replaces the document and drops any unsent submission.
func (s *Session) setDocument(d *document) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doc, s.pending = d, nil
}

// capture renders doc as it is now. Callers hold s.mu.
func (s *Session) capture(d *document) *engine.Page {
	p := d.capture()
	if s.Private() {
		p.CacheExcluded = true
	}
	return p
}

// Snapshot sends the form submitted by Submit or Activate, if any, and
// captures the result.
func (s *Session) Snapshot(ctx context.Context, timeout, settle time.Duration) (*engine.Page, error) {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if err := alive(s.ctx); err != nil {
		return nil, err
	}
	s.private.Store(true)
	s.mu.Lock()
	nav := s.pending
	s.pending = nil
	s.mu.Unlock()
	if nav != nil {
		doc, err := s.navigate(ctx, nav, timeout)
		if err != nil {
			s.failed(ctx)
			return nil, err
		}
		s.setDocument(doc)
	}
	return s.current(ctx)
}

// Capture captures the current document. It sends nothing.
func (s *Session) Capture(ctx context.Context, settle time.Duration) (*engine.Page, error) {
	if err := alive(s.ctx); err != nil {
		return nil, err
	}
	s.private.Store(true)
	return s.current(ctx)
}

func (s *Session) current(ctx context.Context) (*engine.Page, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		s.doc = blankDocument()
	}
	p := s.capture(s.doc)
	p.FetchedAt = time.Now().UTC()
	return p, nil
}

// CurrentURL is the URL of the current document.
func (s *Session) CurrentURL(ctx context.Context) (string, error) {
	if err := alive(s.ctx); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		return "about:blank", nil
	}
	return s.doc.page.URL, nil
}
