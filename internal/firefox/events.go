package firefox

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
)

var errDownload = errors.New("download refused")

// replaceGrace is how long a page that stopped loading may take to start the
// navigation that replaces it.
const replaceGrace = time.Second

func (h *host) events(q *bidi.Queue) {
	for e := range q.Events {
		h.mu.Lock()
		switch e.Method {
		case bidi.ContextCreated, bidi.ContextDestroyed:
			var info bidi.ContextInfo
			if e.Decode(&info) == nil {
				h.contextEvent(e.Method, info)
			}
		case bidi.NavigationStarted, bidi.NavigationCommitted, bidi.NavigationFailed, bidi.Load, bidi.HistoryUpdated, "browsingContext.downloadWillBegin":
			var n bidi.NavigationEvent
			if e.Decode(&n) == nil {
				if t := h.tabs[n.Context]; t != nil {
					t.navigation(e.Method, n)
				} else if f := h.frames[n.Context]; f != nil {
					h.frameEvent(n.Context, f, e.Method, n)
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

// A response may leave the old document running (204, download, abort).
// Only a commit replaces its origin. While a navigation is pending, the
// new URL can restrict the old document's access but never expand it.
type document struct {
	committed bool
	origin    string
	nav       string
	pending   string
}

type frame struct {
	document
	parent string
}

// about: and data: URLs do not say who made the document.
func opaque(address string) bool {
	s := engine.Scheme(address)
	return s == "about" || s == "data"
}

// A blob: URL names the origin that made it.
func originOf(address string) string {
	return engine.Origin(strings.TrimPrefix(address, "blob:"))
}

func (d *document) update(method string, n bidi.NavigationEvent) {
	if method == bidi.NavigationStarted {
		d.nav = n.Navigation.Navigation
		d.pending = n.URL
		return
	}
	// A committed document is on screen, even if a newer navigation started.
	if method == bidi.NavigationCommitted {
		d.committed = true
		d.origin = originOf(n.URL)
		if d.nav == n.Navigation.Navigation {
			d.pending = ""
		}
		return
	}
	if d.nav != n.Navigation.Navigation {
		return
	}
	switch method {
	case bidi.NavigationFailed, "browsingContext.downloadWillBegin":
		d.pending = ""
	}
}

// A blank, srcdoc or data frame takes its parent's origin. Any frame in the
// tab may have made it, so the least trusted origin wins.
func (h *host) frameEvent(id string, f *frame, method string, n bidi.NavigationEvent) {
	t := h.owner(id)
	if t == nil || method != bidi.NavigationCommitted || !opaque(n.URL) {
		f.update(method, n)
		return
	}
	origin := t.origin
	if p := h.frames[f.parent]; p != nil {
		origin = p.origin
	}
	lower := func(d document) {
		if d.committed && t.access(d.origin) < t.access(origin) {
			origin = d.origin
		}
	}
	lower(f.document)
	for other, o := range h.frames {
		if other != id && h.owner(other) == t {
			lower(o.document)
		}
	}
	f.update(method, n)
	f.origin = origin
}

func (t *tab) navigation(method string, n bidi.NavigationEvent) {
	if method == bidi.NavigationStarted && appLink(n.URL) {
		t.emit(engine.EventAppLink, n.URL, nil)
		return
	}
	// The document is there, so only the rest of its load was given up. A script
	// that goes on to another page does that before the next navigation starts.
	if method == bidi.NavigationFailed && t.nav == n.Navigation.Navigation && t.pending == "" && t.loading {
		time.AfterFunc(replaceGrace, func() {
			t.host.mu.Lock()
			defer t.host.mu.Unlock()
			if t.nav == n.Navigation.Navigation && t.loading {
				t.loading = false
				t.direct = false
				t.signal()
			}
		})
		return
	}
	t.update(method, n)
	switch method {
	case bidi.NavigationStarted:
		t.generation++
		t.loading = true
		t.failure = nil
		if t.direct && engine.Origin(n.URL) != t.directOrigin {
			t.direct = false
		}
		t.response = bidi.NetworkEvent{}
	case bidi.NavigationCommitted, bidi.HistoryUpdated:
		if method == bidi.NavigationCommitted && n.Navigation.Navigation != t.nav {
			return
		}
		t.url = n.URL
	case bidi.Load:
		if n.Navigation.Navigation != t.nav {
			return
		}
		t.loading = false
		t.direct = false
		t.url = n.URL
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
			t.failure = errors.New("navigation failed in Firefox")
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
		h.frames[id] = &frame{parent: info.Parent}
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
	p := &tab{group: t.group, parent: t, id: id, tabID: t.tabID, changed: make(chan struct{}), url: info.URL, actionURL: info.URL, action: 0}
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
