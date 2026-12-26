// Package enginetest has a fake engine with no optional features.
package enginetest

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// Session has only the methods that engine.Session requires.
type Session struct {
	// HTML is the body of every page. Empty means a page naming its URL.
	HTML string
	// IsPrivate is what Private reports.
	IsPrivate bool

	mu     sync.Mutex
	url    string
	loads  int
	closed bool
}

func (s *Session) load(url string) (*engine.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.url = url
	s.loads++
	return s.page(), nil
}

func (s *Session) page() *engine.Page {
	html := s.HTML
	if html == "" {
		html = fmt.Sprintf("<h1>Fake page</h1><p>%s</p>", s.url)
	}
	return &engine.Page{URL: s.url, Title: "Fake", HTML: html, HTTPStatus: 200, Settled: true,
		FetchedAt: time.Now(), CacheExcluded: s.IsPrivate}
}

func (s *Session) LoadWaitFor(_ context.Context, url string, _, _ time.Duration, _ string) (*engine.Page, error) {
	return s.load(url)
}

func (s *Session) LoadFresh(_ context.Context, url string, _, _ time.Duration, _ string) (*engine.Page, error) {
	return s.load(url)
}

func (s *Session) Snapshot(context.Context, time.Duration, time.Duration) (*engine.Page, error) {
	return s.Capture(context.Background(), 0)
}

func (s *Session) Capture(context.Context, time.Duration) (*engine.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.page(), nil
}

func (s *Session) CurrentURL(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.url, nil
}

func (s *Session) Private() bool { return s.IsPrivate }

func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

// Loads is the number of pages loaded.
func (s *Session) Loads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loads
}

// Closed reports whether Close was called.
func (s *Session) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Backend returns an engine called name that always opens s.
func Backend(name string, s *Session) engine.Backend {
	return engine.Backend{Name: name, Open: func(engine.Options) (engine.Session, error) { return s, nil }}
}
