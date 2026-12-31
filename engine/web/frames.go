package web

import (
	"encoding/base64"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/wasm"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// This file has the frames of a page and its popups. The documents of one
// origin share the runtime and the event loop, and each has a Page and a Window
// with a realm. The host knows the others only, and what crosses to them is
// decided there. README.md in engine/broker has the design.

// FrameHost lets a page have frames and popups. Without it iframe elements stay
// empty and window.open gives null.
type FrameHost interface {
	// NewFrame makes a frame. document is the number of its empty document, or 0
	// if this page may not reach it.
	NewFrame(name string, sandbox csp.Sandbox) (id uint64, document uint32, err error)
	SetFrame(id uint64, name *string, sandbox *csp.Sandbox)
	RemoveFrame(id uint64)
	NavigateFrame(FrameNavigation)
	FrameInfo(id uint64) FrameInfo
	FindFrame(name string) uint64 // 0 for none
	// OpenWindow is NewFrame for a popup. id is 0 if it keeps no opener.
	OpenWindow(OpenWindow) (id uint64, document uint32, err error)
	CloseWindow(id uint64)
	// Loaded tells that the load event has passed.
	Loaded()
	// PostMessage sends a message to a document elsewhere, and PostPort one
	// through a channel. Ports are the numbers of the channels in it.
	PostMessage(id uint64, target string, data string, ports []uint32)
	PostPort(port uint32, data string, ports []uint32)
	ClosePort(port uint32)
	// Document gives the host and the setup of another document.
	Document(number uint32) (Host, func(*Page) error)
}

// FrameNavigation is a wish to load something in a frame.
type FrameNavigation struct {
	Frame uint64
	Navigation
	Text     string // "srcdoc" or "blob" if Data is the document
	Data     string
	Type     string   // of a blob
	Base     string   // for a document without a base URL
	Policies []string // of meta elements
}

// FrameInfo describes a frame.
type FrameInfo struct {
	Closed              bool
	Parent, Top, Opener uint64
	Children            []uint64
}

// OpenWindow is the wish for a popup.
type OpenWindow struct {
	URL, Name, Base      string
	NoOpener, NoReferrer bool
}

// agent is what the pages of a process share.
type agent struct {
	first         *Page
	reactions     reactionStack
	activeImages  int
	imageQueue    []*imageLoad
	cssImageQueue []*cssImageLoad
	windows       map[*js.Realm]*Window
	frames        map[uint64]*Frame
	pool          *workerPool
	ports         uint32 // number of the last channel
	planned       int    // form submissions that wait for their task
}

func newAgent(p *Page) *agent {
	p.all = &agent{first: p, windows: map[*js.Realm]*Window{}, frames: map[uint64]*Frame{}}
	if p.worker == nil {
		p.all.pool = &workerPool{wasmBudget: wasm.NewBudget(0), workers: map[*worker]bool{}, ports: map[uint32]*wire{}, broadcasts: map[*Window]string{}}
	} else {
		p.all.pool = p.worker.pool
	}
	return p.all
}

// of is the window of a realm.
func (a *agent) of(rl *js.Realm) *Window {
	if w := a.windows[rl]; w != nil {
		return w
	}
	return a.first.w
}

// render is "update the rendering" for all documents.
func (a *agent) render(now time.Time) error {
	if len(a.windows) == 1 {
		return a.first.w.render(now)
	}
	for _, w := range a.live() {
		if w.gone {
			continue
		}
		if err := w.render(now); err != nil {
			return err
		}
	}
	return nil
}

// live lists the windows, oldest first, and forgets those of dead realms.
func (a *agent) live() (list []*Window) {
	for rl, w := range a.windows {
		if !rl.Alive() {
			delete(a.windows, rl)
		} else if !w.gone {
			list = append(list, w)
		}
	}
	slices.SortFunc(list, func(x, y *Window) int { return x.start.Compare(y.start) })
	return list
}

// Frame is a place for a document that this process knows of. To scripts it is
// a WindowProxy. Where the document is in this process, that leads to its
// window, and else to the few things that any origin may use.
type Frame struct {
	members // of no use, as scripts never get to call one through a Frame

	all    *agent
	id     uint64 // 0 for the first page until it matters, which has 1
	n      *dom.Node
	parent *Window // of the element, if that is here
	name   string
	info   FrameInfo // as of the arrival of a document
	win    *Window   // the document, if that is here
	blank  uint32    // an empty document that has no window yet
	maker  *Window   // of blank
	proxy  bool
	end    func() // ends the delay of the load event of the parent
	first  bool   // nothing but the empty document so far
	moves  int    // changes of the location by scripts
}

type members = api.Window

func (*Frame) IDLName() string { return "Window" }

func (f *Frame) TraceJS(idl.Trace) {}

// number is the id. The first page of a group has no message about itself.
func (f *Frame) number() uint64 { return max(f.id, 1) }

func (a *agent) frame(id uint64) *Frame {
	if id == 0 {
		return nil
	}
	if w := a.first.w; w.frame.id == 0 && id == 1 {
		return w.frame
	}
	f := a.frames[id]
	if f == nil {
		f = &Frame{all: a, id: id}
		a.frames[id] = f
	}
	return f
}

// window is the window of the document, if that is here. An empty document
// gets one when somebody asks.
func (f *Frame) window() *Window {
	if f.win == nil && f.blank != 0 {
		m := f.maker
		p, err := f.all.newDocument(f, f.blank)
		f.blank = 0
		if err != nil {
			m.report(err)
			return nil
		}
		w := p.w
		w.origin, w.self, w.insecure, w.flags = m.Origin(), m.urlOfOrigin(), m.insecure, m.flags
		w.doc.n.Info.Base = m.base(m.doc.n).Href()
		w.doc.referrer = m.doc.n.Info.URL
		w.policy = policy{header: m.policies()}
		if w.srcdoc = false; f.n != nil {
			w.flags |= sandboxOf(f.n)
		}
		if err := w.blankTree(); err != nil {
			m.report(err)
		}
		m.report(w.applyPolicy())
		m.report(w.secureAsDocument())
	}
	return f.win
}

// urlOfOrigin is the URL that 'self' in a policy means.
func (w *Window) urlOfOrigin() string {
	if w.self != "" {
		return w.self
	}
	return w.doc.n.Info.URL
}

// blankTree makes the elements of an empty document.
func (w *Window) blankTree() error {
	d := w.doc.n
	d.Mode = dom.Quirks
	d.Info.ContentType, d.Info.Encoding = "text/html", "UTF-8"
	w.doc.ready = api.DocumentReadyStateComplete
	var root *dom.Node
	for _, name := range []string{"html", "head", "body"} {
		n, err := d.CreateElement(name)
		if err != nil {
			return err
		}
		to := root
		if to == nil {
			root, to = n, d
		}
		if err := to.AppendChild(n); err != nil {
			return err
		}
	}
	return nil
}

// newDocument makes the page for a document with a number, in a frame.
func (a *agent) newDocument(f *Frame, number uint32) (*Page, error) {
	h, setup := a.first.opt.Host.(FrameHost).Document(number)
	p := &Page{RT: a.first.RT, Loop: a.first.Loop, opt: a.first.opt, all: a}
	p.opt.Host, p.opt.Setup = h, setup
	if err := p.open(); err != nil {
		return nil, err
	}
	p.w.frame = f
	f.show(p.w)
	return p, nil
}

// show makes w the document of the frame.
func (f *Frame) show(w *Window) {
	f.win, f.blank = w, 0
	if w != nil && w != f.all.first.w || f.proxy {
		if err := f.stand(); err == nil {
			f.all.first.RT.Direct(f, w.realm())
		}
	}
}

func (w *Window) realm() *js.Realm {
	if w == nil {
		return nil
	}
	return w.rl
}

// stand makes the object that stands for the window of the frame.
func (f *Frame) stand() error {
	if f.proxy {
		return nil
	}
	w := f.all.first.w
	v, err := w.call("frames", "proxy", js.Number(float64(f.number())))
	if err != nil {
		return err
	}
	if err := w.rt.SetOuter(binding.Classes["Window"], f, v); err != nil {
		return err
	}
	f.proxy = true
	return nil
}

// face is what scripts get for the frame. The first window of a process is its
// own global object, which costs nothing.
func (f *Frame) face() api.Window {
	if f.win != nil && f.win.rl.Alive() {
		return f.win
	}
	if err := f.stand(); err != nil {
		return nil
	}
	return f
}

// caller is the window of the script that runs.
func (w *Window) caller() *Window {
	if rl := w.rt.Caller("bobo:"); rl != nil {
		if o := w.page.all.windows[rl]; o != nil && !o.gone {
			return o
		}
	}
	return w
}

func (w *Window) frameHost() FrameHost {
	h, _ := w.host.(FrameHost)
	return h
}

// silent tells whether scripts are off.
func (w *Window) silent() bool { return w.flags&csp.SandboxScripts != 0 }

// Commit gets a document that comes to a frame of this process, in a task. Load
// of the page that it returns follows.
func (p *Page) Commit(number uint32, frame uint64, name string, info FrameInfo) (*Page, error) {
	a := p.all
	var f *Frame
	q := a.first
	if number == 1 { // what the process started with
		f = q.w.frame
		f.id = frame
		a.frames[frame] = f
		f.show(q.w)
	} else {
		if a.first.w.frame.id == 0 && frame == 1 {
			a.first.w.frame.id = 1
			a.frames[1] = a.first.w.frame
		}
		f = a.frame(frame)
		a.discard(f)
		var err error
		if q, err = a.newDocument(f, number); err != nil {
			return nil, err
		}
	}
	f.info, f.first = info, false
	if f.n == nil {
		f.name = name
	}
	return q, nil
}

// Blank gives the page of an empty document that has none yet, in a task.
func (p *Page) Blank(number uint32) *Page {
	for _, f := range p.all.frames {
		if f.blank == number {
			if w := f.window(); w != nil {
				return w.page
			}
		}
	}
	return nil
}

// Unload ends the document of the page, in a task. What its frame shows next is
// elsewhere, until Commit says otherwise.
func (p *Page) Unload() {
	p.w.unload()
	if f := p.w.frame; f.win == p.w && !f.info.Closed {
		f.win = nil
		if f.proxy {
			p.RT.Direct(f, nil)
		}
	}
}

// Forget is Unload for an empty document that has no page yet.
func (p *Page) Forget(number uint32) {
	for _, f := range p.all.frames {
		if f.blank == number {
			f.blank = 0
		}
	}
}

// FrameDone tells that a frame whose document is elsewhere has loaded, or that
// nothing came of a navigation. It runs in a task.
func (p *Page) FrameDone(id uint64) {
	if f := p.all.frames[id]; f != nil {
		if f.win != nil && f.win.load != nil && f.win.load.stage != loaded && !f.win.gone {
			return // that of its own document counts
		}
		f.done()
	}
}

// Fragment changes the fragment of the address, as another document asked, in a
// task.
func (p *Page) Fragment(to string, replace bool) {
	if u, err := url.Parse(to, nil); err == nil && p.w != nil && !p.w.gone {
		if old, err := url.Parse(p.w.doc.n.Info.URL, nil); err == nil && old.Equal(u, true) {
			p.w.history.fragment(u.Href(), replace)
		}
	}
}

// Gone tells whether the document has left.
func (p *Page) Gone() bool { return p.w != nil && p.w.gone }

// discard ends the document that is here.
func (a *agent) discard(f *Frame) {
	if f.win != nil {
		f.win.unload()
	}
	f.win, f.blank, f.maker = nil, 0, nil
	if f.proxy {
		a.first.RT.Direct(f, nil)
	}
}

// unload ends a document with the frames in it.
func (w *Window) unload() {
	if w.gone {
		return
	}
	hide := &pageTransitionEvent{event: event{w: w}}
	hide.init("pagehide", api.EventInit{})
	hide.Trusted, hide.Host = true, hide
	w.dispatch(&hide.Event, &w.own, w.doc.n)
	x := &event{w: w}
	x.init("unload", api.EventInit{})
	x.Trusted, x.Host = true, x
	w.dispatch(&x.Event, &w.own, w.doc.n)
	for _, f := range w.children() {
		f.n.Wrapper.(based).base().frame = nil
		f.info.Closed = true
		delete(w.page.all.frames, f.id)
		w.page.all.discard(f)
	}
	w.stopWorkers()
	w.gone = true
	w.pointerDown, w.pointerTarget = nil, nil
	w.pointerButtons, w.pointerCanceled = 0, false
	clear(w.keysDown)
	if l := w.load; l != nil && !l.gone {
		l.stop()
	}
	if w.cancel != nil {
		w.cancel()
	}
	w.settled()
	clear(w.frames)
	w.rt.Unpin(w)
	w.rt.Unpin(w.doc)
	w.rt.Unpin(w.names)
	if w != w.page.all.first.w { // the stand-ins are made there
		w.rl.Release()
	}
}

// The elements.

func isFrame(n *dom.Node) bool { return n.Is(atom.Iframe) || n.Is(atom.Frame) }

func sandboxOf(n *dom.Node) csp.Sandbox {
	if v, ok := n.GetAttributeNS("", "sandbox"); ok && n.Is(atom.Iframe) {
		return csp.ParseSandbox(v)
	}
	return 0
}

const maxName = 1 << 10

func (w *Window) addFrame(n *dom.Node) {
	h := w.frameHost()
	b := w.obj(n).(based).base()
	if h == nil || b.frame != nil || n.Document() != w.doc.n || w.gone || !n.Connected() {
		return
	}
	name := js.USVString(getAttr(n, "name"))
	id, document, err := h.NewFrame(name[:min(len(name), maxName)], sandboxOf(n))
	if err != nil {
		w.host.Console("error", "an iframe stays empty: "+err.Error())
		w.post(func() error { w.fire(n, "load", false, false); return nil })
		return
	}
	f := &Frame{all: w.page.all, id: id, n: n, parent: w, name: name, blank: document, maker: w, first: true}
	f.info = FrameInfo{Parent: w.frame.number(), Top: w.top()}
	b.frame = f
	w.page.all.frames[id] = f
	w.framed++
	w.fillFrame(f)
}

func (w *Window) top() uint64 {
	if w.frame.info.Top != 0 {
		return w.frame.info.Top
	}
	return w.frame.number()
}

func (w *Window) removeFrame(n *dom.Node) {
	b, ok := n.Wrapper.(based)
	if !ok || b.base().frame == nil {
		return
	}
	f := b.base().frame
	b.base().frame = nil
	a := w.page.all
	if f.win != nil {
		f.win.unload() // the window stays for those that have it
	}
	f.blank = 0
	delete(a.frames, f.id)
	f.info.Closed = true
	w.frameHost().RemoveFrame(f.id)
	if f.end != nil {
		f.end()
		f.end = nil
	}
}

func (w *Window) frameAttribute(n *dom.Node, name string, value *string) {
	b, ok := n.Wrapper.(based)
	if !ok || b.base().frame == nil {
		return
	}
	f := b.base().frame
	switch name {
	case "src":
		if !(n.HasAttributeNS("", "srcdoc") && n.Is(atom.Iframe)) {
			w.fillFrame(f)
		}
	case "srcdoc":
		if n.Is(atom.Iframe) {
			w.fillFrame(f)
		}
	case "name":
		f.name = js.USVString(str(value))
		f.name = f.name[:min(len(f.name), maxName)]
		w.frameHost().SetFrame(f.id, &f.name, nil)
	case "sandbox":
		flags := sandboxOf(n)
		w.frameHost().SetFrame(f.id, nil, &flags)
	}
}

// fillFrame is "process the iframe attributes".
func (w *Window) fillFrame(f *Frame) {
	n := f.n
	first := f.first
	nav := FrameNavigation{Navigation: Navigation{Method: "GET", ReferrerPolicy: getAttr(n, "referrerpolicy")}}
	if text, ok := n.GetAttributeNS("", "srcdoc"); ok && n.Is(atom.Iframe) {
		nav.URL, nav.Text, nav.Data = "about:srcdoc", "srcdoc", text
	} else {
		nav.URL = "about:blank"
		if src := getAttr(n, "src"); strings.TrimSpace(src) != "" {
			if u, err := w.resolve(w.doc.n, src); err == nil {
				nav.URL = u.Href()
			}
		}
		if first && strings.HasPrefix(nav.URL, "about:blank") {
			w.fire(n, "load", false, false)
			return
		}
	}
	run := func() {
		if w.gone || w.obj(n).(based).base().frame != f {
			return
		}
		w.sendFrame(f, nav)
	}
	if lower(getAttr(n, "loading")) == "lazy" && first && w.load != nil && w.load.stage != loaded {
		w.lazies = append(w.lazies, run)
		return
	}
	f.hold()
	run()
}

// hold keeps the load event of the parent back until the frame is done.
func (f *Frame) hold() {
	if w := f.parent; f.end == nil && w.load != nil && w.load.stage != loaded {
		f.end = w.delayLoad()
	}
}

// done is the "iframe load event steps".
func (f *Frame) done() {
	w := f.parent
	if w == nil || w.gone || f.info.Closed {
		return
	}
	w.fire(f.n, "load", false, false)
	if f.end != nil {
		f.end()
		f.end = nil
	}
}

// frameLoaded follows the load event of a document.
func (w *Window) frameLoaded() {
	list := w.lazies
	w.lazies = nil
	for _, run := range list {
		w.post(func() error { run(); return nil })
	}
	if w.frame.parent != nil {
		w.frame.done()
	} else if h := w.frameHost(); h != nil && w.frame.info.Parent != 0 {
		h.Loaded()
	}
}

// send loads something in a frame. w is the document that asks.
func (w *Window) send(f *Frame, n Navigation) {
	if w.gone && f != w.frame {
		return
	}
	if f == w.frame && f.info.Parent == 0 {
		w.goTop(n)
		return
	}
	if w.frameHost() == nil {
		return
	}
	w.sendFrame(f, FrameNavigation{Navigation: n})
}

func (w *Window) sendFrame(f *Frame, n FrameNavigation) {
	u, err := url.Parse(n.URL, nil)
	if err != nil {
		return
	}
	if u.Protocol() == "javascript:" {
		w.runInFrame(f, n.URL)
		return
	}
	if v := f.win; v != nil && !v.gone && n.Text == "" && n.Method != "POST" && u.Hash() != "" {
		if old, err := url.Parse(v.doc.n.Info.URL, nil); err == nil && old.Equal(u, true) {
			v.history.fragment(u.Href(), n.Replace)
			return
		}
	}
	if u.Protocol() == "blob:" && n.Text == "" {
		text, kind, ok := w.blobText(u.Href())
		if !ok {
			w.host.Console("error", "a blob for a frame is not here: "+u.Href())
			if f.parent != nil {
				f.done()
			}
			return
		}
		n.Text, n.Data, n.Type = "blob", text, kind
	}
	if n.Text != "" || u.Protocol() == "about:" {
		n.Base = w.base(w.doc.n).Href()
	}
	n.Frame, n.Policies = f.number(), w.policy.text
	f.first = false
	w.frameHost().NavigateFrame(n)
}

// blobText is what a blob: URL of one of the windows here leads to.
func (w *Window) blobText(address string) (text, kind string, ok bool) {
	v, err := w.rl.NewString(address)
	if err != nil {
		return "", "", false
	}
	r, err := w.call("blob", "document", v)
	if err != nil || r.IsNullish() {
		return "", "", false
	}
	data, err := w.rl.Get(r, 0)
	if err != nil {
		return "", "", false
	}
	b, err := w.rl.Bytes(data)
	if err != nil {
		return "", "", false
	}
	if t, err := w.rl.Get(r, 1); err == nil {
		kind, _ = w.rl.ToString(t)
	}
	return string(b), kind, true
}

// runInFrame is a javascript: URL. It runs in the document that is there, if
// that is one of this origin.
func (w *Window) runInFrame(f *Frame, address string) {
	v := f.window()
	done := func() {
		if f.first && f.parent != nil {
			f.first = false
			f.done()
		}
	}
	if v == nil || v.gone || v.silent() || !w.inlineAllowed("script-src-elem", nil, "") {
		w.post(func() error { done(); return nil })
		return
	}
	src, _ := strings.CutPrefix(address, "javascript:")
	src = percentDecode(src)
	v.post(func() error {
		r, err := v.rl.Eval(v.doc.n.Info.URL, src)
		if err == nil && r.Kind() == js.KindString && !v.gone {
			var text string
			if text, err = v.rl.ToString(r); err == nil {
				if _, err = v.doc.Open(idl.Optional[string]{}, idl.Optional[string]{}); err == nil {
					if err = v.doc.Write(text); err == nil {
						f.first = false
						return v.doc.Close()
					}
				}
			}
		}
		done()
		return err
	})
}

func (w *Window) reload() {
	if w.gone {
		return
	}
	n := Navigation{URL: w.doc.n.Info.URL, Method: "GET", Replace: true}
	switch f := w.frame; {
	case f.info.Parent == 0:
		w.host.Navigate(n)
	case w.srcdoc && f.parent != nil:
		f.parent.fillFrame(f)
	case !w.srcdoc && !strings.HasPrefix(n.URL, "about:"):
		n.URL, _, _ = strings.Cut(n.URL, "#")
		w.sendFrame(f, FrameNavigation{Navigation: n})
	}
}

// children are the frames in the document, in its order.
func (w *Window) children() []*Frame {
	if w.framed == 0 || w.gone {
		return nil
	}
	if d, v := w.doc.n, w.doc.n.Version(); w.kids.doc != d || w.kids.version != v || w.kids.framed != w.framed {
		w.kids.doc, w.kids.version, w.kids.framed, w.kids.list = d, v, w.framed, nil
		dom.WalkShadows(d, func(n *dom.Node) {
			if isFrame(n) && n.Root() == d {
				if b, ok := n.Wrapper.(based); ok && b.base().frame != nil {
					w.kids.list = append(w.kids.list, b.base().frame)
				}
			}
		})
	}
	return w.kids.list
}

type children struct {
	doc     *dom.Document
	version uint64
	framed  int
	list    []*Frame
}

func (n *node) ContentWindow() api.Window {
	if n.frame == nil {
		return nil
	}
	n.frame.window()
	return n.frame.face()
}

func (n *node) ContentDocument() api.Document {
	if n.frame == nil {
		return nil
	}
	if v := n.frame.window(); v != nil {
		return v.doc
	}
	return nil
}
func (n *node) GetSVGDocument() (api.Document, error) {
	d := n.ContentDocument()
	if d != nil && d.ContentType() == "image/svg+xml" {
		return d, nil
	}
	return nil, nil
}

// The members of Window.

func (w *Window) Top() api.Window {
	if w.gone && w.frame.info.Closed {
		return nil
	}
	if id := w.frame.info.Top; id != 0 && id != w.frame.id {
		return w.page.all.frame(id).face()
	}
	return w
}

func (w *Window) Parent() api.Window {
	if w.gone && w.frame.info.Closed {
		return nil
	}
	if id := w.frame.info.Parent; id != 0 {
		return w.page.all.frame(id).face()
	}
	return w
}

func (w *Window) Name() string { return w.frame.name }
func (w *Window) SetName(v string) error {
	v = js.USVString(v)
	w.frame.name = v[:min(len(v), maxName)]
	if h := w.frameHost(); h != nil && !w.gone && (w.framed > 0 || w.frame.id != 0) {
		h.SetFrame(w.frame.number(), &w.frame.name, nil)
	}
	return nil
}
func (w *Window) Closed() bool   { return w.frame.info.Closed }
func (w *Window) Length() uint32 { return uint32(len(w.children())) }

func (w *Window) Opener() idl.Any {
	if w.opened {
		return w.opener
	}
	id := w.frame.info.Opener
	if id == 0 || w.gone {
		return nil
	}
	f := w.page.all.frame(id)
	if f.win == nil && w.frameHost().FrameInfo(id).Closed {
		return nil
	}
	return f.face()
}

func (w *Window) SetOpener(v idl.Any) error { w.opener, w.opened = v, true; return nil }

func (w *Window) FrameElement() api.Element {
	if w.frame.parent == nil || w.gone {
		return nil
	}
	return as[api.Element](w.frame.n)
}

// Close is window.close. Only a popup closes by it.
func (w *Window) Close() error {
	if h := w.frameHost(); h != nil && !w.gone && w.frame.info.Parent == 0 && w.frame.id != 0 {
		h.CloseWindow(w.frame.id)
	}
	return nil
}

// Open is window.open.
func (w *Window) Open(ref, target, features string) (api.Window, error) {
	from := w.caller()
	address := ""
	if ref != "" {
		u, err := from.resolve(from.doc.n, ref)
		if err != nil {
			return nil, syntaxError("%q is not a URL", ref)
		}
		address = u.Href()
	}
	o := OpenWindow{URL: address, Name: target}
	for _, v := range strings.FieldsFunc(lower(features), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		name, value, _ := strings.Cut(v, "=")
		off := value == "0" || value == "no" || value == "false"
		switch name {
		case "noopener":
			o.NoOpener = !off
		case "noreferrer":
			o.NoReferrer = !off
		}
	}
	if target == "" {
		target = "_blank" // as in browsers
	}
	f, fresh := w.choose(target, o)
	if f == nil {
		return nil, nil
	}
	if !fresh && address != "" {
		w.send(f, Navigation{URL: address, Method: "GET"})
	}
	if o.NoOpener || o.NoReferrer {
		return nil, nil
	}
	f.window()
	return f.face(), nil
}

// choose is "choose a navigable". It opens a popup for a name that no frame has
// and tells whether it did. A frame of nil is none, or one to know nothing of.
func (w *Window) choose(name string, o OpenWindow) (f *Frame, fresh bool) {
	if f := w.existing(name); f != nil {
		return f, false
	}
	switch lower(name) {
	case "", "_self", "_parent", "_top":
		return nil, false
	}
	a, h := w.page.all, w.frameHost()
	if h == nil {
		return nil, false
	}
	if name = js.USVString(name); len(name) > maxName {
		return nil, false
	}
	if lower(name) == "_blank" {
		name = ""
	}
	o.Name, o.Base = name, w.base(w.doc.n).Href()
	if strings.HasPrefix(o.URL, "javascript:") {
		o.URL = ""
	}
	id, document, err := h.OpenWindow(o)
	if err != nil || id == 0 {
		return nil, true
	}
	f = &Frame{all: a, id: id, name: name, blank: document, maker: w, first: true}
	f.info = FrameInfo{Top: id, Opener: w.frame.number()}
	a.frames[id] = f
	return f, true
}

// existing finds the frame of a target without opening one.
func (w *Window) existing(name string) *Frame {
	a := w.page.all
	switch lower(name) {
	case "", "_self":
		return w.frame
	case "_parent":
		if id := w.frame.info.Parent; id != 0 {
			return a.frame(id)
		}
		return w.frame
	case "_top":
		if id := w.frame.info.Top; id != 0 {
			return a.frame(id)
		}
		return w.frame
	case "_blank":
		return nil
	}
	h := w.frameHost()
	if name = js.USVString(name); h == nil || len(name) > maxName {
		return nil
	}
	if name == w.frame.name {
		return w.frame
	}
	if id := h.FindFrame(name); id != 0 {
		return a.frame(id)
	}
	return nil
}

// targetOf is the target attribute of an element, or that of the base element.
func (w *Window) targetOf(n *dom.Node, attr string) string {
	if v, ok := n.GetAttributeNS("", attr); ok {
		return v
	}
	if b := find(n.Document(), func(n *dom.Node) bool { return n.Is(atom.Base) && n.HasAttributeNS("", "target") }); b != nil {
		return getAttr(b, "target")
	}
	return ""
}

// follow is a hyperlink or a form that goes to a target.
func (w *Window) follow(n *dom.Node, target string, nav Navigation) {
	rel := dom.Tokens(lower(getAttr(n, "rel")))
	o := OpenWindow{URL: nav.URL, NoReferrer: slices.Contains(rel, "noreferrer")}
	o.NoOpener = o.NoReferrer || slices.Contains(rel, "noopener") || lower(target) == "_blank" && !slices.Contains(rel, "opener")
	post := nav.Method == "POST"
	if post {
		o.URL, o.NoOpener, o.NoReferrer = "", false, false // the popup has to be known to send it there
	}
	f, fresh := w.choose(target, o)
	if f == nil || fresh && !post {
		return
	}
	w.send(f, nav)
}

// Messages between documents.

// Deliver gives a message from the document in a frame, which is of the origin.
// It runs in a task.
func (p *Page) Deliver(from uint64, origin, data string, ports []uint32) error {
	w := p.w
	if w == nil || w.gone {
		return nil
	}
	source, err := binding.Classes.Wrap(w.rl, p.all.frame(from).face().(idl.Object))
	if err != nil {
		return err
	}
	return w.received("receive", data, ports, func(rl *js.Realm) (js.Value, error) { return rl.NewString(origin) }, source)
}

func (w *Window) received(name, data string, ports []uint32, first func(*js.Realm) (js.Value, error), rest ...js.Value) error {
	text, err := w.rl.NewString(data)
	if err != nil {
		return err
	}
	list := make([]js.Value, len(ports))
	for i, p := range ports {
		list[i] = js.Number(float64(p))
	}
	array, err := w.rl.NewArray(list...)
	if err != nil {
		return err
	}
	v, err := first(w.rl)
	if err != nil {
		return err
	}
	_, err = w.call("messaging", name, append([]js.Value{text, array, v}, rest...)...)
	return err
}

// PortMessage gives what came through a channel, in a task.
func (p *Page) PortMessage(port uint32, data string, ports []uint32) error {
	return p.all.first.w.received("through", data, ports, func(*js.Realm) (js.Value, error) { return js.Number(float64(port)), nil })
}

// PortClosed tells that the other end of a channel has gone, in a task.
func (p *Page) PortClosed(port uint32) error {
	_, err := p.all.first.w.call("messaging", "closed", js.Number(float64(port)))
	return err
}

// framing is what jsapi/frames.js and jsapi/messaging.js need.
func (n *natives) framing() {
	w := n.w
	a := w.page.all
	number := func(c *js.Call, i int) (uint64, error) {
		v, err := c.Realm.ToNumber(c.Arg(i))
		return uint64(v), err
	}
	frame := func(c *js.Call) (*Frame, error) {
		id, err := number(c, 0)
		if err != nil {
			return nil, err
		}
		if f := a.frames[id]; f != nil || id == 1 && a.first.w.frame.id == 0 {
			return a.frame(id), nil
		}
		return &Frame{all: a, id: id, info: FrameInfo{Closed: true}}, nil
	}
	face := func(rl *js.Realm, id uint64) (js.Value, error) {
		if id == 0 {
			return js.Null, nil
		}
		return binding.Classes.Wrap(rl, a.frame(id).face().(idl.Object))
	}
	// shared is an object of the first window, for what all windows have to
	// find.
	n.add("shared", 0, func(c *js.Call) (js.Value, error) {
		rl := a.first.w.rl
		if v := rl.Cached("web.shared"); !v.IsUndefined() {
			return v, nil
		}
		v, err := rl.NewObject()
		if err == nil {
			rl.SetCached("web.shared", v)
		}
		return v, err
	})
	// inner is the global object of the document in a frame, if it is here.
	n.add("inner", 1, func(c *js.Call) (js.Value, error) {
		f, err := frame(c)
		if err != nil || f.win == nil || !f.win.rl.Alive() {
			return js.Undefined, err
		}
		return f.win.rl.Global(), nil
	})
	// info(id) is [closed, parent, top, opener, ...children] as windows, for a
	// frame elsewhere.
	n.add("info", 1, func(c *js.Call) (js.Value, error) {
		f, err := frame(c)
		if err != nil {
			return js.Undefined, err
		}
		i := FrameInfo{Closed: true}
		if h := w.frameHost(); h != nil && !f.info.Closed {
			i = h.FrameInfo(f.number())
		}
		out := []js.Value{js.Bool(i.Closed)}
		if i.Parent == 0 {
			i.Parent = i.Top
		}
		for _, id := range append([]uint64{i.Parent, i.Top, i.Opener}, i.Children...) {
			v, err := face(c.Realm, id)
			if err != nil {
				return js.Undefined, err
			}
			out = append(out, v)
		}
		return c.Realm.NewArray(out...)
	})
	// go(id, address, replace) is a write to the location of a frame elsewhere.
	n.add("go", 3, func(c *js.Call) (js.Value, error) {
		f, err := frame(c)
		if err != nil {
			return js.Undefined, err
		}
		ref, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		from := w.caller()
		u, err := from.resolve(from.doc.n, ref)
		if err != nil {
			return js.Undefined, w.exception(c.Realm, idl.NewDOMException("SyntaxError", "%q is not a URL", ref))
		}
		if u.Protocol() != "javascript:" && !f.info.Closed {
			from.send(f, Navigation{URL: u.Href(), Method: "GET", Replace: w.rt.ToBool(c.Arg(2))})
		}
		return js.Undefined, nil
	})
	n.add("closeWindow", 1, func(c *js.Call) (js.Value, error) {
		f, err := frame(c)
		if h := w.caller().frameHost(); err == nil && h != nil {
			h.CloseWindow(f.number())
		}
		return js.Undefined, err
	})
	// sender is [window, origin] of the script that calls.
	n.add("sender", 0, func(c *js.Call) (js.Value, error) {
		from := w.caller()
		v, err := binding.Classes.Wrap(c.Realm, from)
		if err != nil {
			return js.Undefined, err
		}
		origin, err := c.Realm.NewString(from.Origin())
		if err != nil {
			return js.Undefined, err
		}
		return c.Realm.NewArray(v, origin)
	})
	// channel gives a number to a new end of a channel.
	n.add("channel", 0, func(c *js.Call) (js.Value, error) {
		if w.scope != nil {
			return js.Number(float64(a.pool.channel())), nil
		}
		a.ports += 2
		return js.Number(float64(a.ports)), nil
	})
	// postTo(id, target, data, ports) and postPort(port, data, ports) send.
	n.add("postTo", 4, func(c *js.Call) (js.Value, error) {
		f, err := frame(c)
		if err != nil {
			return js.Undefined, err
		}
		target, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		data, err := str0(c, 2)
		if err != nil {
			return js.Undefined, err
		}
		list, err := portList(c, 3)
		if h := w.caller().frameHost(); err == nil && h != nil {
			h.PostMessage(f.number(), target, data, list)
		}
		return js.Undefined, err
	})
	n.add("postPort", 3, func(c *js.Call) (js.Value, error) {
		id, err := number(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		data, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		list, err := portList(c, 2)
		if err == nil && a.pool.sendPort(w, uint32(id), data, list) {
			return js.Undefined, nil
		}
		if h := w.frameHost(); err == nil && h != nil {
			h.PostPort(uint32(id), data, list)
		}
		return js.Undefined, err
	})
	n.add("closePort", 1, func(c *js.Call) (js.Value, error) {
		id, err := number(c, 0)
		if err == nil && a.pool.closePort(uint32(id)) {
			return js.Undefined, nil
		}
		if h := w.frameHost(); err == nil && h != nil {
			h.ClosePort(uint32(id))
		}
		return js.Undefined, err
	})
	n.add("toBase64", 1, func(c *js.Call) (js.Value, error) {
		b, err := bytesArg(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		return c.Realm.NewString(base64.StdEncoding.EncodeToString(b))
	})
	n.add("fromBase64", 1, func(c *js.Call) (js.Value, error) {
		s, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return js.Undefined, js.TypeErrorf("bad data")
		}
		return newBytes(c.Realm, b)
	})
}

func portList(c *js.Call, i int) ([]uint32, error) {
	v := c.Arg(i)
	size, err := c.Realm.Get(v, "length")
	if err != nil {
		return nil, err
	}
	count, _ := size.Float()
	var out []uint32
	for k := range int(count) {
		x, err := c.Realm.Get(v, k)
		if err != nil {
			return nil, err
		}
		f, _ := x.Float()
		out = append(out, uint32(f))
	}
	return out, nil
}
