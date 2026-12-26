package ui

import (
	"context"
	"errors"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// SessionLoader adapts an engine session to Loader with fixed timings. It
// has only methods that every session supports. Optional features are not
// methods here: a type assertion on the loader would then succeed for an
// engine that lacks them. Use the functions below, which ask the session.
type SessionLoader struct {
	S       engine.Session
	Timeout time.Duration
	Settle  time.Duration
}

// Load opens url with the loader's timeout and settle time.
func (l SessionLoader) Load(ctx context.Context, url string) (*engine.Page, error) {
	return l.S.LoadWaitFor(ctx, url, l.Timeout, l.Settle, "")
}

func (l SessionLoader) loadSite(ctx context.Context, url string, settle *time.Duration, waitFor string) (*engine.Page, error) {
	return l.S.LoadWaitFor(ctx, url, l.Timeout, l.window(settle), waitFor)
}

func (l SessionLoader) loadFresh(ctx context.Context, url string, settle *time.Duration, waitFor string) (*engine.Page, error) {
	return l.S.LoadFresh(ctx, url, l.Timeout, l.window(settle), waitFor)
}

func (l SessionLoader) window(settle *time.Duration) time.Duration {
	if settle != nil {
		return *settle
	}
	return l.Settle
}

// Snapshot uses the loader's settle time, not settle.
func (l SessionLoader) Snapshot(ctx context.Context, timeout, _ time.Duration) (*engine.Page, error) {
	return l.S.Snapshot(ctx, timeout, l.Settle)
}

func (l SessionLoader) Capture(ctx context.Context, settle time.Duration) (*engine.Page, error) {
	return l.S.Capture(ctx, settle)
}

func (l SessionLoader) CurrentURL(ctx context.Context) (string, error) { return l.S.CurrentURL(ctx) }

func (l SessionLoader) Close() { l.S.Close() }

// Combinations of the loader and one optional session interface.
type (
	formLoader struct {
		SessionLoader
		engine.Forms
	}
	watchLoader struct {
		SessionLoader
		engine.Waiter
	}
	tabLoader struct {
		SessionLoader
		tabs engine.Tabs
	}
)

func (l tabLoader) NewTab(id uint64) (Loader, error) {
	s, err := l.tabs.NewTab(id)
	if err != nil {
		return nil, err
	}
	return SessionLoader{S: s, Timeout: l.Timeout, Settle: l.Settle}, nil
}

// optional returns the T that l offers: the session's own for a
// SessionLoader, else l itself, which tests use.
func optional[T any](l Loader) (T, bool) {
	if sl, ok := l.(SessionLoader); ok {
		t, ok := sl.S.(T)
		return t, ok
	}
	t, ok := l.(T)
	return t, ok
}

// fillerOf returns l's form filling, if its engine has forms.
func fillerOf(l Loader) (Filler, bool) {
	if sl, ok := l.(SessionLoader); ok {
		f, ok := sl.S.(engine.Forms)
		return formLoader{sl, f}, ok
	}
	f, ok := l.(Filler)
	return f, ok
}

// controlsOf returns l's page controls, if its engine has forms.
func controlsOf(l Loader) (ControlBrowser, bool) {
	if sl, ok := l.(SessionLoader); ok {
		f, ok := sl.S.(engine.Forms)
		return formLoader{sl, f}, ok
	}
	f, ok := l.(ControlBrowser)
	return f, ok
}

// watcherOf returns l's page watching, if its engine can wait for changes.
func watcherOf(l Loader) (Watcher, bool) {
	if sl, ok := l.(SessionLoader); ok {
		w, ok := sl.S.(engine.Waiter)
		return watchLoader{sl, w}, ok
	}
	w, ok := l.(Watcher)
	return w, ok
}

// tabsOf returns l's tab factory, if its engine can open more targets.
func tabsOf(l Loader) (TabLoader, bool) {
	if sl, ok := l.(SessionLoader); ok {
		t, ok := sl.S.(engine.Tabs)
		return tabLoader{sl, t}, ok
	}
	t, ok := l.(TabLoader)
	return t, ok
}

// singleTab reports whether l is a session that cannot open more targets.
func singleTab(l Loader) bool {
	if _, ok := l.(SessionLoader); !ok {
		return false
	}
	_, ok := tabsOf(l)
	return !ok
}

func closeLoader(l Loader) {
	if c, ok := l.(interface{ Close() }); ok {
		c.Close()
	}
}

var errSingleTab = errors.New("this engine supports only one tab")

// lacks is the status for a feature l does not offer: the engine cannot do
// it, or there is no session yet and noSession applies.
func lacks(l Loader, feature, noSession string) string {
	if _, ok := l.(SessionLoader); ok {
		return "this engine does not support " + feature
	}
	return noSession
}
