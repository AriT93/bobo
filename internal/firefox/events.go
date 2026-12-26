package firefox

import (
	"errors"
	"slices"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
)

var errDownload = errors.New("Firefox download refused")

func (h *host) events(q *bidi.Queue) {
	for e := range q.Events {
		h.mu.Lock()
		switch e.Method {
		case bidi.ContextCreated, bidi.ContextDestroyed:
			var info bidi.ContextInfo
			if e.Decode(&info) == nil {
				h.contextEvent(e.Method, info)
			}
		case bidi.NavigationStarted, bidi.NavigationFailed, bidi.Load, bidi.HistoryUpdated, "browsingContext.downloadWillBegin":
			var n bidi.NavigationEvent
			if e.Decode(&n) == nil {
				if t := h.tabs[n.Context]; t != nil {
					t.navigation(e.Method, n)
				}
			}
		default:
			var n bidi.NetworkEvent
			if e.Decode(&n) == nil {
				h.network(e.Method, n)
			}
		}
		h.mu.Unlock()
	}
	h.cancel()
	if errors.Is(q.Err(), bidi.ErrOverflow) {
		h.Close()
	}
}

func (t *tab) signal() {
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *tab) emit(kind engine.EventKind, address string, popup *tab) {
	if f := t.opts.OnEvent; f != nil {
		ev := engine.Event{Kind: kind, TabID: t.tabID, URL: address}
		if popup != nil {
			ev.Session = popup
		}
		go f(ev)
	}
}

func (t *tab) navigation(method string, n bidi.NavigationEvent) {
	switch method {
	case bidi.NavigationStarted:
		if appLink(n.URL) {
			t.emit(engine.EventAppLink, n.URL, nil)
			return
		}
		t.generation++
		t.loading = true
		t.failure = nil
		t.nav = n.Navigation.Navigation
		if t.direct && engine.Origin(n.URL) != t.directOrigin {
			t.direct = false
		}
		t.response = bidi.NetworkEvent{}
	case bidi.HistoryUpdated:
		t.url = n.URL
	case bidi.Load:
		if n.Navigation.Navigation != t.nav {
			return
		}
		t.loading = false
		t.direct = false
		t.url = n.URL
		t.origin = engine.Origin(n.URL)
	case bidi.NavigationFailed, "browsingContext.downloadWillBegin":
		if n.Navigation.Navigation != t.nav {
			return
		}
		t.loading = false
		t.direct = false
		if t.failure != nil {
			return
		}
		if method == bidi.NavigationFailed {
			t.failure = errors.New("Firefox navigation failed")
		} else {
			t.failure = errDownload
		}
	}
	t.signal()
}

func appLink(address string) bool {
	switch engine.Scheme(address) {
	case "", "http", "https", "data", "about", "blob", "javascript", "file", "ws", "wss", "resource", "chrome", "moz-extension", "view-source":
		return false
	}
	return true
}

func (h *host) contextEvent(method string, info bidi.ContextInfo) {
	id := info.Context
	if method == bidi.ContextDestroyed {
		delete(h.frames, id)
		delete(h.origins, id)
		p := h.tabs[id]
		if p == nil {
			return
		}
		delete(h.tabs, id)
		p.closed = true
		p.signal()
		if t := p.parent; t != nil {
			if i := slices.Index(t.popups, p); i >= 0 {
				t.popups = slices.Delete(t.popups, i, i+1)
				if len(t.popups) == 0 {
					t.hidden = false
				}
				t.signal()
				t.emit(engine.EventPopupClosed, "", p)
			}
		}
		return
	}
	if info.Parent != "" {
		h.frames[id] = info.Parent
		return
	}
	t := h.tabs[info.OriginalOpener]
	if t == nil || t.user != info.UserContext {
		return
	}
	if t.parent != nil || !t.acted {
		if t.parent != nil {
			t.emit(engine.EventPopupIgnored, info.URL, nil)
		}
		go h.CloseContext(h.ctx, id, false)
		return
	}
	p := &tab{group: t.group, parent: t, id: id, tabID: t.tabID, changed: make(chan struct{}), url: info.URL, origin: t.origin, actionURL: info.URL, action: 0}
	p.layout.Store(t.layout.Load())
	h.tabs[id] = p
	t.private.Store(true)
	t.popups = append(t.popups, p)
	t.hidden = false
	t.action = t.generation
	t.actionURL = t.url
	t.signal()
	t.emit(engine.EventPopupOpened, "", p)
}

func (t *tab) active() *tab {
	if !t.hidden && len(t.popups) > 0 {
		return t.popups[len(t.popups)-1]
	}
	return t
}

func (t *tab) HasPopup() bool {
	t.host.mu.Lock()
	defer t.host.mu.Unlock()
	return len(t.popups) > 0
}

func (t *tab) InPopup() bool {
	t.host.mu.Lock()
	defer t.host.mu.Unlock()
	return t.active() != t
}

func (t *tab) TogglePopup() bool {
	t.host.mu.Lock()
	defer t.host.mu.Unlock()
	if len(t.popups) == 0 {
		return false
	}
	t.hidden = !t.hidden
	t.signal()
	return !t.hidden
}

func (t *tab) SetTabID(id uint64) {
	t.host.mu.Lock()
	defer t.host.mu.Unlock()
	t.tabID = id
	for _, p := range t.popups {
		p.tabID = id
	}
}

func (t *tab) target() *tab {
	t.host.mu.Lock()
	defer t.host.mu.Unlock()
	return t.active()
}
