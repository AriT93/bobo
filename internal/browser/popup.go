package browser

import (
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

// EventKind names a browser event that the caller may want to report.
type EventKind int

const (
	// EventPopupOpened: a page opened a popup after an action, and the
	// browser now works in the popup.
	EventPopupOpened EventKind = iota + 1
	// EventPopupClosed: the popup closed; the browser works in the opener.
	EventPopupClosed
	// EventPopupIgnored: a popup opened by a popup. bobo follows one level.
	EventPopupIgnored
	// EventAppLink: the page tried to open a link in another app, such as
	// com-okta-authenticator: or msauth:. URL is the full link.
	EventAppLink
	// EventLocalAccess: Chromium refused a request from a page to this
	// computer or the local network. URL is the page's origin. Reported
	// once per origin. Approve it with AllowLocalAccess.
	EventLocalAccess
)

// Event is delivered to Options.OnEvent from a browser goroutine.
type Event struct {
	Kind    EventKind
	URL     string
	TabID   uint64
	Browser *Browser
}

// popupState tracks the popups of a top-level tab. Only the top-level
// Browser uses it.
type popupState struct {
	mu      sync.Mutex
	list    []*Browser // open popups, oldest first; the newest is active
	ids     map[target.ID]bool
	gone    map[target.ID]bool // destroyed before the attach finished
	hidden  bool               // the user switched back to the opener
	acted   bool               // an action ran since the last Load
	changed chan struct{}      // closed when the active tab changes
	onEvent func(Event)
}

// parent is set on a popup's Browser; nil on the top-level tab.
func (b *Browser) root() *Browser {
	if b.parent != nil {
		return b.parent
	}
	return b
}

func (b *Browser) emit(ev Event) {
	if ev.TabID == 0 {
		ev.TabID = b.tabID
	}
	r := b.root()
	r.popups.mu.Lock()
	f := r.popups.onEvent
	r.popups.mu.Unlock()
	if f != nil {
		f(ev)
	}
}

// active returns the Browser that operations go to: the newest popup, or
// b itself when there is none or the user switched back.
func (b *Browser) active() *Browser {
	if b.parent != nil {
		return b
	}
	b.popups.mu.Lock()
	defer b.popups.mu.Unlock()
	if b.popups.hidden || len(b.popups.list) == 0 {
		return b
	}
	return b.popups.list[len(b.popups.list)-1]
}

// changedLocked closes the change channel and makes a new one. Callers hold
// popups.mu.
func (p *popupState) changedLocked() {
	if p.changed != nil {
		close(p.changed)
	}
	p.changed = make(chan struct{})
}

// watchChange returns a channel that is closed when the active tab changes.
func (b *Browser) watchChange() <-chan struct{} {
	r := b.root()
	r.popups.mu.Lock()
	defer r.popups.mu.Unlock()
	if r.popups.changed == nil {
		r.popups.changed = make(chan struct{})
	}
	return r.popups.changed
}

// noteAction records that the page may now open a popup that bobo follows.
func (b *Browser) noteAction() {
	r := b.root()
	r.popups.mu.Lock()
	r.popups.acted = true
	r.popups.mu.Unlock()
}

// HasPopup reports whether a popup is open.
func (b *Browser) HasPopup() bool {
	r := b.root()
	r.popups.mu.Lock()
	defer r.popups.mu.Unlock()
	return len(r.popups.list) > 0
}

// InPopup reports whether operations go to a popup.
func (b *Browser) InPopup() bool { return b.root().active() != b.root() }

// TogglePopup switches between the newest popup and its opener. It reports
// whether the popup is now active; false when there is no popup.
func (b *Browser) TogglePopup() bool {
	r := b.root()
	r.popups.mu.Lock()
	defer r.popups.mu.Unlock()
	if len(r.popups.list) == 0 {
		return false
	}
	r.popups.hidden = !r.popups.hidden
	r.popups.changedLocked()
	return !r.popups.hidden
}

// watchPopups follows new tabs whose opener is this tab. A popup that opens
// after an action becomes the active tab until it closes. Popups that open
// without an action (ads on load) are left alone, so a plain load renders
// as before.
func (b *Browser) watchPopups(onEvent func(Event)) error {
	b.popups.onEvent = onEvent
	b.popups.ids = map[target.ID]bool{}
	b.popups.gone = map[target.ID]bool{}
	me := chromedp.FromContext(b.tab).Target
	if me == nil {
		return nil
	}
	self := me.TargetID
	return chromedp.ListenBrowser(b.tab, func(ev any) {
		switch e := ev.(type) {
		case *target.EventTargetCreated:
			info := e.TargetInfo
			if info == nil || info.Type != "page" || info.OpenerID == "" {
				return
			}
			b.popups.mu.Lock()
			acted, nested := b.popups.acted, b.popups.ids[info.OpenerID]
			mine := info.OpenerID == self
			if mine && acted {
				b.popups.ids[info.TargetID] = true
			}
			b.popups.mu.Unlock()
			switch {
			case mine && acted:
				go b.attachPopup(info.TargetID)
			case nested:
				go b.emit(Event{Kind: EventPopupIgnored, URL: info.URL})
			}
		case *target.EventTargetDestroyed:
			b.popups.mu.Lock()
			if !b.popups.ids[e.TargetID] {
				b.popups.mu.Unlock()
				return
			}
			delete(b.popups.ids, e.TargetID)
			var closed *Browser
			for i, p := range b.popups.list {
				if chromedp.FromContext(p.tab).Target.TargetID == e.TargetID {
					closed = p
					b.popups.list = append(b.popups.list[:i], b.popups.list[i+1:]...)
					break
				}
			}
			if closed == nil {
				b.popups.gone[e.TargetID] = true
			} else {
				if len(b.popups.list) == 0 {
					b.popups.hidden = false
				}
				b.popups.changedLocked()
			}
			b.popups.mu.Unlock()
			if closed != nil {
				go func() {
					closed.cancelTab()
					b.emit(Event{Kind: EventPopupClosed, TabID: closed.tabID, Browser: closed})
				}()
			}
		}
	})
}

// attachPopup connects to the popup target id and makes it the active tab.
func (b *Browser) attachPopup(id target.ID) {
	pctx, pcancel := chromedp.NewContext(b.tab, chromedp.WithTargetID(id))
	if err := chromedp.Do(pctx); err != nil {
		pcancel()
		return
	}
	p := &Browser{tabID: b.tabID, tab: pctx, cancelTab: pcancel, cancelAlloc: func() {}, blockResources: b.blockResources, documents: b.docOptions(), options: b.options, parent: b}
	p.pdfLayout.Store(b.pdfLayout.Load())
	p.private.Store(true)
	// Any navigation since the popup opened counts for its first Snapshot.
	p.nav.base = 0
	if err := p.watchNavigation(); err != nil {
		pcancel()
		return
	}
	_ = p.watchLocal()
	p.applyClientHints(b.hints)
	b.auth.mu.Lock()
	h, blocked := b.auth.handler, b.auth.blocked
	b.auth.mu.Unlock()
	if h != nil {
		p.OnAuthBlocked(blocked)
		_ = p.SetAuthHandler(h)
	}
	_ = p.enableFetch()

	b.popups.mu.Lock()
	if b.popups.gone[id] || !b.popups.ids[id] {
		delete(b.popups.gone, id)
		b.popups.mu.Unlock()
		pcancel()
		return
	}
	b.popups.list = append(b.popups.list, p)
	b.popups.hidden = false
	b.popups.changedLocked()
	b.popups.mu.Unlock()
	// When the popup closes, the opener usually navigates. Snapshot waits
	// for a navigation that starts after this point.
	b.nav.markAction()
	b.emit(Event{Kind: EventPopupOpened, TabID: p.tabID, Browser: p})
}

// appScheme reports whether raw navigates outside the browser: anything but
// http(s), data, about, and the browser's own schemes.
func appScheme(raw string) bool {
	i := strings.IndexByte(raw, ':')
	if i <= 0 {
		return false
	}
	scheme := strings.ToLower(raw[:i])
	for j, r := range scheme {
		if !(r >= 'a' && r <= 'z' || j > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.')) {
			return false
		}
	}
	switch scheme {
	case "http", "https", "data", "about", "blob", "javascript", "file", "filesystem",
		"chrome", "chrome-error", "chrome-extension", "chrome-untrusted", "devtools", "ws", "wss":
		return false
	}
	return true
}

// AppLinkLabel shortens an app link for display: the scheme and host, or
// the scheme and the first 40 characters after it. The query and fragment,
// which can carry tokens, are dropped. Control characters are removed.
func AppLinkLabel(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, raw)
	scheme, rest, _ := strings.Cut(raw, ":")
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return strings.ToLower(scheme) + "://" + u.Host
	}
	if utf8.RuneCountInString(rest) > 40 {
		rest = string([]rune(rest)[:40])
	}
	return strings.ToLower(scheme) + ":" + rest
}

// Scheme returns the lower-case scheme of raw, or "".
func Scheme(raw string) string {
	s, _, ok := strings.Cut(raw, ":")
	if !ok {
		return ""
	}
	return strings.ToLower(s)
}
