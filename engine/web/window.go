package web

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// Window is the global object of a page.
type Window struct {
	target
	page           *Page
	rt             *js.Runtime
	loop           *js.Loop
	rl             *js.Realm
	host           Host
	workers        map[uint32]*worker
	scope          *workerScope
	doc            *document
	activeRegistry *registry

	start               time.Time
	userActivationState struct {
		hasBeenActive bool
		activatedAt   time.Time
	}
	event     api.Event // window.event
	depth     int       // dispatches inside each other
	reporting bool
	stopped   bool // a script was interrupted and that was told

	pending   []*mutationObserver
	slotted   []*dom.Node // documents with slotchange events to fire
	padding   int         // line ends added to inline scripts
	notifying bool
	observers uint64 // how many there were
	selection *selection

	pointerDown                        *dom.Node
	pointerButton                      int16
	pointerButtons                     uint16
	pointerTarget                      *dom.Node
	pointerX, pointerY                 float64
	pointerCanceled                    bool
	pointerClickAt                     time.Time
	pointerClickX                      float64
	pointerClickY                      float64
	pointerClickCount                  int32
	keysDown                           map[string]bool
	keyShift, keyCtrl, keyAlt, keyMeta bool

	reactions                    reactions
	registry                     *registry
	formAttrs                    map[*dom.Node]struct{}  // connected form-associated elements with a form attribute
	legendSets                   map[*dom.Node]*dom.Node // fieldset parents remembered while legends are connected
	formAssociatedCustomElements bool
	modules                      modules
	location                     *location
	history                      *history
	navigator                    *navigator
	screen                       *screen
	sheets                       *sheets
	images                       imageLoads
	paintBytes                   map[string]paintEncoded
	paintCache                   map[string]*paintPicture
	paintUsed                    int64
	paintBytesUsed               int64
	queries                      []*mediaQuery // with listeners
	crossings                    []*intersectionObserver
	sizes                        []*resizeObserver
	lazy                         atomic.Bool // there has been a crossing
	scrolls                      []*dom.Node // that scroll events are due for
	resized                      bool
	layout                       struct {
		Layout
		of *dom.Document
	}
	perf    *performance
	local   *storageArea
	session *storageArea
	status  string
	opener  idl.Any // that a script set, or unset
	opened  bool    // opener counts

	// About the frame. See frames.go.
	frame    *Frame
	gone     bool // another document came, or the frame went away
	origin   string
	self     string
	insecure bool
	srcdoc   bool
	flags    csp.Sandbox
	names    *windowNames
	framed   int // frames that there have been
	kids     children
	lazies   []func() // frames that load after the load event

	frames  map[uint32]api.FrameRequestCallback
	frameID uint32
	policy  policy

	load *docLoader // of doc
	ctx  context.Context

	socketCount atomic.Int32 // WebSockets that are open or connecting
	unsent      atomic.Int64 // bytes that they have yet to send

	cancel  context.CancelFunc
	loaded  []chan struct{} // closed after the load event
	ordered []*script       // that run in the order they were inserted
	delays  int             // of the load event
	parsing bool            // the parser changes the tree
	quiet   int             // ignore-destructive-writes counter
	writes  int             // document.write inside each other

	baseCache struct {
		doc     *dom.Document
		version uint64
		node    *dom.Node
	}
}

func newWindow(p *Page) *Window {
	w := &Window{page: p, host: p.opt.Host, frame: &Frame{all: p.all}, start: time.Now(), frames: map[uint32]api.FrameRequestCallback{}, ctx: context.Background()}
	w.init(w, w)
	w.reactions.w = w
	w.reactions.stack = &p.all.reactions
	w.registry = newRegistry(w, false)
	w.modules.w = w
	w.location = &location{w}
	w.history = &history{w: w}
	w.navigator = &navigator{w}
	w.screen = &screen{w}
	w.perf = &performance{}
	w.perf.init(w, w.perf)
	w.local, w.session = &storageArea{w: w}, &storageArea{w: w, session: true}
	return w
}

func (*Window) IDLName() string { return "Window" }
func (w *Window) TraceJS(t idl.Trace) {
	w.target.TraceJS(t)
	if w.doc != nil {
		w.doc.n.TraceTo(t)
	}
	for _, v := range []any{w.location, w.history, w.navigator, w.perf, w.registry, w.local, w.session, w.screen} {
		t.Keep(v)
	}
	if w.selection != nil {
		t.Keep(w.selection)
	}
	if o, ok := w.opener.(idl.Object); ok && w.opened {
		t.Keep(o)
	}
}

func (w *Window) statics() map[string]any {
	m := map[string]any{
		"EventTarget": eventTargets{w}, "AbortSignal": abortSignals{w}, "AbortController": abortControllers{w},
		"MutationObserver": observers{w}, "Document": documents{w}, "DocumentFragment": fragmentStatics{w},
		"Text": textStatics{w}, "Comment": commentStatics{w}, "ProcessingInstruction": piStatics{w}, "Range": ranges{w},
		"StaticRange": staticRanges{w}, "HTMLImageElement": images{w}, "HTMLAudioElement": audios{w},
		"HTMLOptionElement": options{w}, "HTMLScriptElement": scripts{}, "DOMParser": domParsers{w},
		"XMLSerializer": serializers{}, "URL": urls{}, "URLSearchParams": searchParams{}, "CustomElementRegistry": registries{w},
		"CSSStyleSheet": styleSheets{w}, "DOMRect": rects{}, "DOMRectReadOnly": fixedRects{}, "IntersectionObserver": intersectionObservers{w}, "ResizeObserver": resizeObservers{w},
	}
	w.eventStatics(m)
	return m
}

func (w *Window) Window() api.Window                        { return w }
func (w *Window) Self() api.Window                          { return w }
func (w *Window) Frames() api.Window                        { return w }
func (w *Window) Document() api.Document                    { return w.doc }
func (w *Window) Location() api.Location                    { return w.location }
func (w *Window) History() api.History                      { return w.history }
func (w *Window) Navigator() api.Navigator                  { return w.navigator }
func (w *Window) ClientInformation() api.Navigator          { return w.navigator }
func (w *Window) CustomElements() api.CustomElementRegistry { return w.registry }
func (w *Window) Locationbar() api.BarProp                  { return &bar{} }
func (w *Window) Menubar() api.BarProp                      { return &bar{} }
func (w *Window) Personalbar() api.BarProp                  { return &bar{} }
func (w *Window) Scrollbars() api.BarProp                   { return &bar{} }
func (w *Window) Statusbar() api.BarProp                    { return &bar{} }
func (w *Window) Toolbar() api.BarProp                      { return &bar{} }
func (w *Window) Status() string                            { return w.status }
func (w *Window) SetStatus(v string) error                  { w.status = v; return nil }
func (w *Window) Event() any {
	if w.event == nil {
		return idl.Undefined{}
	}
	return w.event
}
func (w *Window) Performance() api.Performance { return w.perf }
func (w *Window) Origin() string {
	if w.origin != "" {
		return w.origin
	}
	if u, err := url.Parse(w.doc.n.Info.URL, nil); err == nil {
		return u.Origin()
	}
	return "null"
}

// secureAsDocument makes what only secure contexts have follow the document of
// the window.
func (w *Window) secureAsDocument() error {
	on := w.IsSecureContext()
	if err := w.rl.SetSecure(on); err != nil {
		return err
	}
	load := w.rl.Cached("web.load")
	f, err := w.rl.Get(load, "secure")
	if err != nil {
		return err
	}
	_, err = w.rl.Call(f, js.Undefined, js.Bool(on))
	return err
}

// IsSecureContext is true for https and for the machine itself.
func (w *Window) IsSecureContext() bool {
	if w.scope != nil {
		return w.page.worker.secure
	}
	if w.insecure {
		return false
	}
	u, err := url.Parse(w.doc.n.Info.URL, nil)
	if err != nil {
		return false
	}
	switch u.Protocol() {
	case "https:", "file:", "about:":
		return true
	case "http:":
		h := u.Hostname()
		return h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasPrefix(h, "127.") || h == "[::1]"
	}
	return false
}
func (w *Window) CrossOriginIsolated() bool { return false }
func (w *Window) Stop() error               { w.doc.abort(); return nil }
func (w *Window) Focus() error              { return nil }
func (w *Window) Blur() error               { return nil }

func (w *Window) Alert() error { return nil }
func (w *Window) Alert2(message string) error {
	if w.flags&csp.SandboxModals != 0 {
		return nil
	}
	w.host.Console("info", "alert: "+js.USVString(message))
	return nil
}
func (w *Window) Confirm(string) (bool, error)           { return false, nil }
func (w *Window) Prompt(string, string) (*string, error) { return nil, nil }

// GetComputedStyle returns a live view of what the layout says.
func (w *Window) GetComputedStyle(e api.Element, pseudo idl.Optional[*string]) (api.CSSStyleProperties, error) {
	return &style{w: w, of: domNode(e), pseudo: str(pseudo.Value)}, nil
}

func (w *Window) ReportError(e idl.Any) error {
	c := &bind.Ctx{Realm: w.rl}
	v, err := bind.ToAny(binding.Classes)(c, e)
	if err != nil {
		return err
	}
	x := &errorEvent{event: event{w: w}, value: e}
	x.init("error", api.EventInit{Cancelable: true})
	x.message = "Uncaught " + strings.SplitN(w.text(v), "\n", 2)[0]
	if v.IsObject() {
		if s, err := w.rl.Get(v, "stack"); err == nil && s.Kind() == js.KindString {
			if text, err := w.rl.ToString(s); err == nil {
				x.filename, x.lineno, x.colno = position(text)
			}
		}
		if m, err := w.rl.Get(v, "message"); err == nil && m.Kind() == js.KindString {
			x.message, _ = w.rl.ToString(m)
		}
	}
	w.reportEvent(x, w.text(v))
	return nil
}

func (w *Window) Btoa(s string) (string, error) {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 255 {
			return "", idl.NewDOMException("InvalidCharacterError", "a character is above U+00FF")
		}
		b = append(b, byte(r))
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func (w *Window) Atob(s string) (string, error) {
	s = strings.Join(dom.Tokens(s), "")
	if len(s)%4 == 0 {
		s = strings.TrimSuffix(strings.TrimSuffix(s, "="), "=")
	}
	b, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return "", idl.NewDOMException("InvalidCharacterError", "the text is not base64")
	}
	return string(b), nil // a ByteString: each byte becomes a character
}

func (w *Window) setTimer(handler any, ms int32, repeat bool, args []idl.Any) (int32, error) {
	run := func() error { return nil }
	switch h := handler.(type) {
	case api.Function:
		run = func() error {
			var receiver idl.Any = w
			if w.scope != nil {
				receiver = w.scope
			}
			_, err := h.Call(receiver, args...)
			return err
		}
	case string:
		if !w.evalAllowed() {
			return 0, nil
		}
		run = func() error {
			_, err := w.rl.Eval(w.doc.n.Info.URL, h)
			return err
		}
	}
	var id js.TimerID
	id, err := w.loop.SetTimer(time.Duration(max(ms, 0))*time.Millisecond, repeat, func() error {
		if w.gone {
			w.loop.ClearTimer(id)
			return nil
		}
		w.report(run())
		return nil
	})
	return int32(id), err
}

func (w *Window) SetTimeout(h any, ms int32, args ...idl.Any) (int32, error) {
	return w.setTimer(h, ms, false, args)
}
func (w *Window) SetInterval(h any, ms int32, args ...idl.Any) (int32, error) {
	return w.setTimer(h, ms, true, args)
}
func (w *Window) ClearTimeout(id int32) error {
	if id > 0 {
		w.loop.ClearTimer(js.TimerID(id))
	}
	return nil
}
func (w *Window) ClearInterval(id int32) error { return w.ClearTimeout(id) }
func (w *Window) QueueMicrotask(cb api.VoidFunction) error {
	return w.rl.Microtask(func() error {
		w.report(cb.Call(nil))
		return nil
	})
}

const maxFrames = 100_000

func (w *Window) RequestAnimationFrame(cb api.FrameRequestCallback) (uint32, error) {
	if len(w.frames) >= maxFrames {
		return 0, &idl.Error{Kind: idl.RangeError, Message: "too many animation frames"}
	}
	w.frameID++
	w.frames[w.frameID] = cb
	w.loop.RequestRender()
	return w.frameID, nil
}
func (w *Window) CancelAnimationFrame(id uint32) error { delete(w.frames, id); return nil }

// render is "update the rendering".
func (w *Window) render(time.Time) error {
	w.flushSheets()
	if w.resized {
		w.resized = false
		w.fire(&w.own, "resize", false, false)
	}
	w.scrollEvents()
	w.mediaChanged()
	w.lazyImages()
	if err := w.animate(); err != nil {
		return err
	}
	w.resizeObservations()
	w.intersections()
	return nil
}

// animate runs the animation frame callbacks.
func (w *Window) animate() error {
	last, now := w.frameID, w.now()
	list := w.frames
	ids := make([]uint32, 0, len(list))
	for id := range list {
		ids = append(ids, id)
	}
	sortIDs(ids)
	for _, id := range ids {
		if cb := w.frames[id]; cb != nil && id <= last {
			delete(w.frames, id)
			w.report(cb.Call(nil, now))
			if w.rt.Interrupted() {
				return js.ErrInterrupted
			}
		}
	}
	return nil
}

// post queues a task, which does not run once the document has gone.
func (w *Window) post(f func() error) {
	w.loop.Post(js.SourceDOM, func() error {
		if w.gone {
			return nil
		}
		return f()
	})
}

// goTop asks the host for another main document. Changes of the fragment stay
// here.
func (w *Window) goTop(n Navigation) {
	u, err := url.Parse(n.URL, nil)
	if err != nil {
		return
	}
	if u.Protocol() == "javascript:" {
		if w.inlineAllowed("script-src-elem", nil, "") {
			src, _ := strings.CutPrefix(n.URL, "javascript:")
			src = percentDecode(src)
			w.post(func() error { _, err := w.rl.Eval(w.doc.n.Info.URL, src); return err })
		}
		return
	}
	if old, err := url.Parse(w.doc.n.Info.URL, nil); err == nil && n.Method != "POST" && u.Hash() != "" || err == nil && strings.Contains(n.URL, "#") {
		if old.Equal(u, true) {
			w.history.fragment(u.Href(), n.Replace)
			return
		}
	}
	w.host.Navigate(n)
}

// bar says that the bars of the browser are there, as other browsers do.
type bar struct{ _ int }

func (*bar) IDLName() string { return "BarProp" }
func (*bar) Visible() bool   { return true }

type navigator struct{ w *Window }

func (*navigator) IDLName() string                      { return "Navigator" }
func (*navigator) AppCodeName() string                  { return "Mozilla" }
func (*navigator) AppName() string                      { return "Netscape" }
func (n *navigator) AppVersion() string                 { _, v, _ := strings.Cut(n.UserAgent(), "/"); return v }
func (*navigator) Platform() string                     { return "Linux x86_64" }
func (*navigator) Product() string                      { return "Gecko" }
func (*navigator) ProductSub() string                   { return "20030107" }
func (n *navigator) UserAgent() string                  { return n.w.page.opt.UserAgent }
func (*navigator) Vendor() string                       { return "" }
func (*navigator) VendorSub() string                    { return "" }
func (*navigator) Oscpu() string                        { return "Linux x86_64" }
func (n *navigator) Language() string                   { return n.w.page.opt.Languages[0] }
func (n *navigator) Languages() []string                { return n.w.page.opt.Languages }
func (*navigator) MaxTouchPoints() int32                { return 0 }
func (*navigator) OnLine() bool                         { return true }
func (*navigator) CookieEnabled() bool                  { return true }
func (n *navigator) UserActivation() api.UserActivation { return &userActivation{w: n.w} }

type userActivation struct{ w *Window }

func (*userActivation) IDLName() string       { return "UserActivation" }
func (u *userActivation) HasBeenActive() bool { return u.w.userActivationState.hasBeenActive }
func (u *userActivation) IsActive() bool      { return u.w.hasTransientActivation() }

func (w *Window) hasTransientActivation() bool {
	return !w.userActivationState.activatedAt.IsZero() && w.loop.Now().Sub(w.userActivationState.activatedAt) < 5*time.Second
}

func (w *Window) consumeTransientActivation() {
	top := w
	for top.frame != nil && top.frame.parent != nil {
		top = top.frame.parent
	}
	clearTransientActivationTree(top, frameWindows)
}

func clearTransientActivationTree(w *Window, children func(*Window) []*Window) {
	w.userActivationState.activatedAt = time.Time{}
	for _, child := range children(w) {
		clearTransientActivationTree(child, children)
	}
}

type performance struct{ target }

func (*performance) IDLName() string { return "Performance" }
func (p *performance) TimeOrigin() float64 {
	return float64(p.w.start.UnixMicro()/100) / 10
}
func (p *performance) Now() (float64, error) { return p.w.now(), nil }

// location is window.location. Every setter is a wish to navigate.
type location struct{ w *Window }

func (*location) IDLName() string { return "Location" }
func (l *location) url() *url.URL {
	u, err := url.Parse(l.w.doc.n.Info.URL, nil)
	if err != nil {
		u, _ = url.Parse("about:blank", nil)
	}
	return u
}
func (l *location) Href() string     { return l.url().Href() }
func (l *location) Origin() string   { return l.url().Origin() }
func (l *location) Protocol() string { return l.url().Protocol() }
func (l *location) Host() string     { return l.url().Host() }
func (l *location) Hostname() string { return l.url().Hostname() }
func (l *location) Port() string     { return l.url().Port() }
func (l *location) Pathname() string { return l.url().Pathname() }
func (l *location) Search() string   { return l.url().Search() }
func (l *location) Hash() string     { return l.url().Hash() }

func (l *location) goTo(ref string, replace bool) error {
	from := l.w.caller()
	u, err := from.resolve(from.doc.n, ref)
	if err != nil {
		return syntaxError("%q is not a URL", ref)
	}
	l.moved(u)
	from.send(l.w.frame, Navigation{URL: u.Href(), Method: "GET", Replace: replace})
	return nil
}

// moved takes note of a new location, unless only the fragment changes.
func (l *location) moved(u *url.URL) {
	if u.Hash() == "" || !l.url().Equal(u, true) {
		l.w.frame.moves++
	}
}
func (l *location) change(set func(*url.URL)) error {
	u := l.url()
	set(u)
	l.moved(u)
	l.w.caller().send(l.w.frame, Navigation{URL: u.Href(), Method: "GET"})
	return nil
}
func (l *location) Assign(v string) error  { return l.goTo(v, false) }
func (l *location) Replace(v string) error { return l.goTo(v, true) }
func (l *location) Reload() error {
	l.w.reload()
	return nil
}
func (l *location) SetHref(v string) error { return l.goTo(v, false) }
func (l *location) SetProtocol(v string) error {
	return l.change(func(u *url.URL) { u.SetProtocol(v) })
}
func (l *location) SetHost(v string) error { return l.change(func(u *url.URL) { u.SetHost(v) }) }
func (l *location) SetHostname(v string) error {
	return l.change(func(u *url.URL) { u.SetHostname(v) })
}
func (l *location) SetPort(v string) error { return l.change(func(u *url.URL) { u.SetPort(v) }) }
func (l *location) SetPathname(v string) error {
	return l.change(func(u *url.URL) { u.SetPathname(v) })
}
func (l *location) SetSearch(v string) error { return l.change(func(u *url.URL) { u.SetSearch(v) }) }
func (l *location) SetHash(v string) error {
	u := l.url()
	old := u.Hash()
	u.SetHash(v)
	if u.Hash() == old {
		return nil
	}
	if l.w.gone {
		return nil
	}
	l.w.history.fragment(u.Href(), false)
	return nil
}

// history is window.history: a list of entries for the same document.
type history struct {
	w       *Window
	entries []entry
	at      int
	scroll  api.ScrollRestoration
}

type entry struct {
	url   string
	state string // JSON, or empty for null
}

const maxHistory = 50

func (*history) IDLName() string { return "History" }
func (h *history) list() []entry {
	if len(h.entries) == 0 {
		h.entries = []entry{{url: h.w.doc.n.Info.URL}}
	}
	return h.entries
}
func (h *history) Length() uint32 { return uint32(len(h.list())) }
func (h *history) ScrollRestoration() api.ScrollRestoration {
	if h.scroll == "" {
		return api.ScrollRestorationAuto
	}
	return h.scroll
}
func (h *history) SetScrollRestoration(v api.ScrollRestoration) error { h.scroll = v; return nil }

// State gives a copy of the state each time it is another entry's.
func (h *history) State() idl.Any { return h.w.parseState(h.list()[h.at].state) }

func (w *Window) parseState(s string) idl.Any {
	if s == "" {
		return nil
	}
	v, err := w.rl.ParseJSON(s)
	if err != nil {
		return nil
	}
	x, err := bind.Any(&bind.Ctx{Realm: w.rl, Owner: w.history}, v)
	if err != nil {
		return nil
	}
	return x
}

func (h *history) push(e entry, replace bool) {
	h.list()
	if replace {
		h.entries[h.at] = e
	} else {
		h.entries = append(h.entries[:h.at+1], e)
		if len(h.entries) > maxHistory {
			h.entries = h.entries[1:]
		}
		h.at = len(h.entries) - 1
	}
	h.w.doc.n.Info.URL = e.url
	h.w.doc.n.Changed()
}

func (h *history) set(data idl.Any, ref *string, replace bool) error {
	e := entry{url: h.w.doc.n.Info.URL}
	if ref != nil && *ref != "" {
		u, err := h.w.resolve(h.w.doc.n, *ref)
		old, _ := url.Parse(e.url, nil)
		if err != nil || u.Origin() != old.Origin() || u.Origin() == "null" && !u.Equal(old, true) {
			return idl.NewDOMException("SecurityError", "%q is not a URL of this origin", *ref)
		}
		e.url = u.Href()
	}
	if data != nil {
		c := &bind.Ctx{Realm: h.w.rl}
		v, err := bind.ToAny(binding.Classes)(c, data)
		if err != nil {
			return err
		}
		s, err := h.w.rl.Call(h.w.rl.Cached("web.stringify"), js.Undefined, v)
		if err != nil {
			return idl.NewDOMException("DataCloneError", "the state cannot be copied")
		}
		if !s.IsUndefined() {
			if e.state, err = h.w.rl.ToString(s); err != nil {
				return err
			}
		}
	}
	h.push(e, replace)
	return nil
}
func (h *history) PushState(data idl.Any, _ string, ref *string) error {
	return h.set(data, ref, false)
}
func (h *history) ReplaceState(data idl.Any, _ string, ref *string) error {
	return h.set(data, ref, true)
}

// fragment is a navigation inside the document.
func (h *history) fragment(to string, replace bool) {
	old := h.w.doc.n.Info.URL
	h.push(entry{url: to}, replace || to == old)
	h.w.popped(old, to, false)
}

// popped tells about another entry of the history.
func (w *Window) popped(old, to string, state bool) {
	w.post(func() error {
		if state {
			e := &popStateEvent{event{w: w}, api.PopStateEventInit{}}
			e.init("popstate", api.EventInit{})
			e.i.State = w.history.State()
			w.fireEvent(&w.own, e)
		}
		a, _, _ := strings.Cut(old, "#")
		if b, _, _ := strings.Cut(to, "#"); a == b && old != to {
			e := &hashChangeEvent{event{w: w}, api.HashChangeEventInit{OldURL: old, NewURL: to}}
			e.init("hashchange", api.EventInit{})
			w.fireEvent(&w.own, e)
		}
		return nil
	})
}

func (h *history) Go(d int32) error {
	if d == 0 {
		return h.w.location.Reload()
	}
	h.w.post(func() error {
		i := h.at + int(d)
		if i < 0 || i >= len(h.list()) {
			return nil
		}
		old := h.w.doc.n.Info.URL
		h.at = i
		h.w.doc.n.Info.URL = h.entries[i].url
		h.w.popped(old, h.entries[i].url, true)
		return nil
	})
	return nil
}
func (h *history) Back() error    { return h.Go(-1) }
func (h *history) Forward() error { return h.Go(1) }

// installNamed puts the named properties of the window, such as elements with
// an id, behind Window.prototype.
func (w *Window) installNamed() error {
	proto, err := w.rl.Proto(binding.Classes["Window"])
	if err != nil {
		return err
	}
	parent, err := w.rl.Prototype(proto)
	if err != nil {
		return err
	}
	p := &windowNames{w}
	v, err := w.rl.Wrap(windowNamesClass, p)
	if err != nil {
		return err
	}
	if err := w.rl.SetPrototype(v, parent); err != nil {
		return err
	}
	if err := w.rl.SetPrototype(proto, v); err != nil {
		return err
	}
	w.names = p
	return w.rt.Pin(p)
}

type windowNames struct{ w *Window }

// frame is a frame in the document by its number or its name.
func (p *windowNames) frame(name string) *Frame {
	if p.w.doc == nil || name == "" {
		return nil
	}
	list := p.w.children()
	if name[0] <= '9' {
		if i, err := strconv.Atoi(name); err == nil && i >= 0 && i < len(list) && strconv.Itoa(i) == name {
			return list[i]
		}
	}
	for _, f := range list {
		if f.name == name {
			return f
		}
	}
	return nil
}

func (p *windowNames) find(name string) (out []*dom.Node) {
	if p.w.doc == nil || name == "" {
		return nil
	}
	i := p.w.doc.n.Info
	for _, n := range i.ByName(name) {
		if n.Is(atom.Embed) || n.Is(atom.Form) || n.Is(atom.Img) || n.Is(atom.Object) {
			out = append(out, n)
		}
	}
	for _, n := range i.ByID(name) {
		if getAttr(n, "name") != name || len(out) == 0 {
			out = append(out, n)
		}
	}
	return out
}

var windowNamesClass = &js.Class{Name: "WindowProperties", Exotic: &js.Exotic{
	HiddenNames: true, WritableNames: true,
	Names: func(any) []string { return nil },
	HasKey: func(o any, name string) bool {
		p := o.(*windowNames)
		return p.frame(name) != nil || len(p.find(name)) > 0
	},
	Named: func(rl *js.Realm, o any, name string) (js.Value, error) {
		p := o.(*windowNames)
		if f := p.frame(name); f != nil {
			return binding.Classes.Wrap(rl, f.face())
		}
		list := p.find(name)
		switch len(list) {
		case 0:
			return js.Undefined, nil
		case 1:
			return binding.Classes.Wrap(rl, p.w.obj(list[0]).(idl.Object))
		}
		return binding.Classes.Wrap(rl, &collection{nodeList{p.w, p.w.doc.n.LiveList(func() []*dom.Node { return p.find(name) })}})
	},
}}

// installExtras adds what Web IDL does not describe.
func (w *Window) installExtras() error {
	rl := w.rl
	g := rl.Global()
	// Without cross-origin isolation a page must not have shared memory.
	if _, err := rl.Delete(g, "SharedArrayBuffer"); err != nil {
		return err
	}
	stringify, err := rl.Eval("start", "JSON.stringify")
	if err != nil {
		return err
	}
	rl.SetCached("web.stringify", stringify)
	if _, err := rl.Delete(g, js.SymbolToStringTag); err != nil { // that of the window counts
		return err
	}
	for alias, name := range map[string]string{"webkitURL": "URL", "HTMLDocument": "Document"} {
		if w.scope != nil {
			break
		}
		v, err := rl.Get(g, name)
		if err != nil {
			return err
		}
		if err := rl.Define(g, alias, v, js.Writable|js.Configurable); err != nil {
			return err
		}
	}
	if w.scope != nil {
		return w.installAPI()
	}
	if err := w.installCSS(); err != nil {
		return err
	}
	if err := w.installForms(); err != nil {
		return err
	}
	if err := w.installAdopted(); err != nil {
		return err
	}
	return w.installAPI()
}

func percentDecode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if hi, lo := hex(s[i+1]), hex(s[i+2]); hi >= 0 && lo >= 0 {
				b.WriteByte(byte(hi<<4 | lo))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return strings.ToValidUTF8(b.String(), "\ufffd")
}

func hex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c|0x20 >= 'a' && c|0x20 <= 'f':
		return int(c|0x20) - 'a' + 10
	}
	return -1
}
