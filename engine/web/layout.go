package web

import (
	"math"
	"time"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// Layout answers what depends on styles and boxes, for the bindings in this
// file. Options.Layout makes one for the document. Sizes are in CSS pixels and
// relative to the window. It must stop with an error when the script does.
// It sees changes of the tree and calls of dom.Node.Changed by itself.
type Layout interface {
	// Environment is what media queries see, with the size of the viewport.
	Environment() sheet.Environment
	SetViewport(w, h float64)
	// SheetsChanged tells that LayoutContext.Sheets has another answer.
	SheetsChanged()
	// RuleAdded tells that r is now the last rule of s.
	RuleAdded(s *sheet.Sheet, r sheet.Rule)
	// ResolvedValue is what getComputedStyle has for a longhand, a shorthand or
	// a custom property. The pseudo-element may be "".
	ResolvedValue(el *dom.Node, pseudo, name string) (string, error)
	InnerText(el *dom.Node) (string, error)
	CheckVisibility(el *dom.Node, opacity, visibility bool) (bool, error)
	BoundingClientRect(n *dom.Node) (Rect, error)
	ClientRects(n *dom.Node) ([]Rect, error)
	OffsetParent(el *dom.Node) (*dom.Node, error)
	OffsetRect(el *dom.Node) (Rect, error)
	ClientRect(el *dom.Node) (Rect, error) // clientLeft, clientTop, clientWidth and clientHeight
	ScrollSize(el *dom.Node) (w, h float64, err error)
	// ElementsFromPoint gives the topmost element, or all from the top. They
	// can be in shadow trees.
	ElementsFromPoint(x, y float64, all bool) ([]*dom.Node, error)
	// Intersection compares the element with the window.
	Intersection(el *dom.Node) (r Rect, ratio float64, intersecting bool, err error)
	Scroll() (x, y float64)
	ScrollTo(x, y float64)
	ElementScroll(el *dom.Node) (x, y float64)
	SetElementScroll(el *dom.Node, x, y float64)
}

// LayoutContext is what a layout gets from the page.
type LayoutContext struct {
	Document *dom.Document
	// Check gives an error when the script that asks has to stop.
	Check func() error
	Warn  func(text string)
	// Sheets lists the style sheets that apply.
	Sheets func() []layout.Sheet
}

// Rect is a rectangle.
type Rect = layout.Rect

// noLayout is the layout of a page that has none: every element is a box
// without a size at the top left. It says that everything is visible, so that
// pages load what they show late. Styles are those of style attributes.
type noLayout struct{ w *Window }

// The size of the window without a layout.
const (
	viewWidth  = 1280
	viewHeight = 720
)

func (noLayout) Environment() sheet.Environment {
	env := sheet.DefaultEnvironment()
	env.Width, env.Height, env.Scripting = viewWidth, viewHeight, "enabled"
	return env
}
func (noLayout) SetViewport(w, h float64)           {}
func (noLayout) RuleAdded(*sheet.Sheet, sheet.Rule) {}
func (noLayout) SheetsChanged()                     {}
func (l noLayout) ResolvedValue(el *dom.Node, pseudo, name string) (string, error) {
	if pseudo != "" {
		return "", nil
	}
	return (&style{w: l.w, n: l.w.obj(el).(based).base()}).GetPropertyValue(name)
}
func (noLayout) InnerText(el *dom.Node) (string, error)     { return el.TextContent(), nil }
func (noLayout) BoundingClientRect(*dom.Node) (Rect, error) { return Rect{}, nil }
func (noLayout) ClientRects(*dom.Node) ([]Rect, error)      { return nil, nil }
func (noLayout) OffsetParent(*dom.Node) (*dom.Node, error)  { return nil, nil }
func (noLayout) OffsetRect(*dom.Node) (Rect, error)         { return Rect{}, nil }
func (noLayout) ElementsFromPoint(x, y float64, all bool) ([]*dom.Node, error) {
	return nil, nil
}
func (noLayout) CheckVisibility(el *dom.Node, opacity, visibility bool) (bool, error) {
	return el.Connected(), nil
}
func (noLayout) Scroll() (x, y float64)                      { return 0, 0 }
func (noLayout) ScrollTo(x, y float64)                       {}
func (noLayout) ElementScroll(*dom.Node) (x, y float64)      { return 0, 0 }
func (noLayout) SetElementScroll(el *dom.Node, x, y float64) {}
func (noLayout) ClientRect(el *dom.Node) (r Rect, err error) {
	if el.IsRoot() {
		r = Rect{W: viewWidth, H: viewHeight}
	}
	return r, nil
}
func (l noLayout) ScrollSize(el *dom.Node) (w, h float64, err error) {
	r, _ := l.ClientRect(el)
	return r.W, r.H, nil
}
func (noLayout) Intersection(*dom.Node) (Rect, float64, bool, error) { return Rect{}, 1, true, nil }

// view returns the layout of the document.
func (w *Window) view() Layout {
	w.flushSheets()
	if w.layout.of != w.doc.n {
		w.layout.of, w.layout.Layout = w.doc.n, noLayout{w}
		if f := w.page.opt.Layout; f != nil {
			w.layout.Layout = f(LayoutContext{Document: w.doc.n, Check: w.interrupted, Sheets: w.styleSheets, Warn: func(s string) { w.host.Console("warn", s) }})
		}
	}
	return w.layout
}

func (w *Window) interrupted() error {
	if w.rt.Interrupted() {
		return js.ErrInterrupted
	}
	return nil
}

// SetViewport changes the size of the window, in a task. The page hears of it
// at the next frame.
func (p *Page) SetViewport(w, h float64) {
	p.w.view().SetViewport(w, h)
	p.w.resized = true
	p.Loop.RequestRender()
}

// box asks for a rectangle. Only an element of the window's document has one,
// and an attribute has no way to fail.
func (n *node) box(f func(*dom.Node) (Rect, error)) *rect {
	if n.n.Document() != n.w.doc.n {
		return &rect{}
	}
	r, err := f(n.n)
	n.w.report(err)
	return &rect{r.X, r.Y, r.W, r.H}
}

func whole(v float64) int32 { return int32(math.Round(min(max(v, math.MinInt32), math.MaxInt32))) }

type rect struct{ x, y, width, height float64 }

func (*rect) IDLName() string             { return "DOMRect" }
func (r *rect) X() float64                { return r.x }
func (r *rect) Y() float64                { return r.y }
func (r *rect) Width() float64            { return r.width }
func (r *rect) Height() float64           { return r.height }
func (r *rect) SetX(v float64) error      { r.x = v; return nil }
func (r *rect) SetY(v float64) error      { r.y = v; return nil }
func (r *rect) SetWidth(v float64) error  { r.width = v; return nil }
func (r *rect) SetHeight(v float64) error { r.height = v; return nil }
func (r *rect) Top() float64              { return min(r.y, r.y+r.height) }
func (r *rect) Bottom() float64           { return max(r.y, r.y+r.height) }
func (r *rect) Left() float64             { return min(r.x, r.x+r.width) }
func (r *rect) Right() float64            { return max(r.x, r.x+r.width) }

type fixedRect struct{ rect }

func (*fixedRect) IDLName() string { return "DOMRectReadOnly" }

type rects struct{}

func (rects) New(x, y, w, h float64) (api.DOMRect, error) { return &rect{x, y, w, h}, nil }

type fixedRects struct{}

func (fixedRects) New(x, y, w, h float64) (api.DOMRectReadOnly, error) {
	return &fixedRect{rect{x, y, w, h}}, nil
}

type optionalAny = idl.Optional[idl.Any]

// scrollArgs reads (x, y) or ({left, top}). What is missing is NaN.
func (w *Window) scrollArgs(a, b optionalAny) (x, y float64, err error) {
	x, y = math.NaN(), math.NaN()
	c := &bind.Ctx{Realm: w.rl}
	if b.Set {
		for i, o := range []optionalAny{a, b} {
			v, err := bind.ToAny(binding.Classes)(c, o.Value)
			if err != nil {
				return 0, 0, err
			}
			n, err := w.rl.ToNumber(v)
			if err != nil {
				return 0, 0, err
			}
			if math.IsNaN(n) || math.IsInf(n, 0) {
				n = 0
			}
			*[]*float64{&x, &y}[i] = n
		}
		return x, y, nil
	}
	v, err := bind.ToAny(binding.Classes)(c, a.Value)
	if err != nil || !v.IsObject() {
		return x, y, err
	}
	for i, name := range []string{"left", "top"} {
		p, err := w.rl.Get(v, name)
		if err != nil {
			return 0, 0, err
		}
		if p.Kind() == js.KindUndefined {
			continue
		}
		n, err := w.rl.ToNumber(p)
		if err != nil {
			return 0, 0, err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			n = 0
		}
		*[]*float64{&x, &y}[i] = n
	}
	return x, y, nil
}

// scroll moves to or by the arguments.
func (w *Window) scroll(a, b optionalAny, by bool, get func() (x, y float64), set func(x, y float64)) error {
	x, y, err := w.scrollArgs(a, b)
	if err != nil {
		return err
	}
	x0, y0 := get()
	move := func(v, old float64) float64 {
		switch {
		case math.IsNaN(v):
			return old
		case by:
			return old + v
		}
		return v
	}
	set(move(x, x0), move(y, y0))
	return nil
}

func (n *node) scroll(a, b optionalAny, by bool) error {
	return n.w.scroll(a, b, by, func() (x, y float64) { return n.ScrollLeft(), n.ScrollTop() }, n.setScroll)
}
func (n *node) setScroll(x, y float64) {
	switch {
	case n.n.Document() != n.w.doc.n:
	case n.n == scroller(n.w.doc.n):
		n.w.view().ScrollTo(x, y)
	default:
		n.w.view().SetElementScroll(n.n, x, y)
	}
}
func (n *node) at() (x, y float64) {
	switch {
	case n.n.Document() != n.w.doc.n:
		return 0, 0
	case n.n == scroller(n.w.doc.n):
		return n.w.view().Scroll()
	}
	return n.w.view().ElementScroll(n.n)
}

func (n *node) GetClientRects() ([]api.DOMRect, error) {
	if n.n.Document() != n.w.doc.n {
		return nil, nil
	}
	list, err := n.w.view().ClientRects(n.n)
	var out []api.DOMRect
	for _, r := range list {
		out = append(out, &rect{r.X, r.Y, r.W, r.H})
	}
	return out, err
}
func (n *node) GetBoundingClientRect() (api.DOMRect, error) {
	return n.box(n.w.view().BoundingClientRect), nil
}

// ScrollIntoView puts the element at the top of the window.
func (n *node) ScrollIntoView(optionalAny) error {
	x, y := n.w.view().Scroll()
	n.w.view().ScrollTo(x, y+n.box(n.w.view().BoundingClientRect).y)
	return nil
}
func (n *node) Scroll(a, b optionalAny) error   { return n.scroll(a, b, false) }
func (n *node) ScrollTo(a, b optionalAny) error { return n.scroll(a, b, false) }
func (n *node) ScrollBy(a, b optionalAny) error { return n.scroll(a, b, true) }
func (n *node) ScrollLeft() float64             { x, _ := n.at(); return x }
func (n *node) ScrollTop() float64              { _, y := n.at(); return y }
func (n *node) SetScrollLeft(v float64) error   { n.setScroll(v, n.ScrollTop()); return nil }
func (n *node) SetScrollTop(v float64) error    { n.setScroll(n.ScrollLeft(), v); return nil }
func (n *node) scrollSize() *rect {
	return n.box(func(e *dom.Node) (Rect, error) {
		w, h, err := n.w.view().ScrollSize(e)
		return Rect{W: w, H: h}, err
	})
}
func (n *node) ScrollWidth() int32  { return whole(n.scrollSize().width) }
func (n *node) ScrollHeight() int32 { return whole(n.scrollSize().height) }
func (n *node) ClientTop() int32    { return whole(n.box(n.w.view().ClientRect).y) }
func (n *node) ClientLeft() int32   { return whole(n.box(n.w.view().ClientRect).x) }
func (n *node) ClientWidth() int32  { return whole(n.box(n.w.view().ClientRect).width) }
func (n *node) ClientHeight() int32 { return whole(n.box(n.w.view().ClientRect).height) }
func (n *node) OffsetTop() int32    { return whole(n.box(n.w.view().OffsetRect).y) }
func (n *node) OffsetLeft() int32   { return whole(n.box(n.w.view().OffsetRect).x) }
func (n *node) OffsetWidth() int32  { return whole(n.box(n.w.view().OffsetRect).width) }
func (n *node) OffsetHeight() int32 { return whole(n.box(n.w.view().OffsetRect).height) }
func (n *node) OffsetParent() api.Element {
	if n.n.Document() != n.w.doc.n {
		return nil
	}
	p, err := n.w.view().OffsetParent(n.n)
	n.w.report(err)
	return as[api.Element](dom.Retarget(p, n.n))
}

func (n *node) CheckVisibility(o api.CheckVisibilityOptions) (bool, error) {
	if n.n.Document() != n.w.doc.n {
		return false, nil
	}
	return n.w.view().CheckVisibility(n.n, o.OpacityProperty || o.CheckOpacity, o.VisibilityProperty || o.CheckVisibilityCSS)
}

// fromPoint hits elements as the tree of root sees them: one in a shadow tree
// below it is its host.
func (w *Window) fromPoint(root *dom.Node, x, y float64, all bool) ([]api.Element, error) {
	if root.Document() != w.doc.n || !root.Connected() {
		return nil, nil
	}
	list, err := w.view().ElementsFromPoint(x, y, all)
	var out []api.Element
	var last *dom.Node
	for _, e := range list {
		if e = dom.Retarget(e, root); e != nil && e != last && e.Root() == root {
			out, last = append(out, as[api.Element](e)), e
		}
	}
	return out, err
}

func (w *Window) atPoint(root *dom.Node, x, y float64) (api.Element, error) {
	list, err := w.fromPoint(root, x, y, false)
	if len(list) == 0 {
		return nil, err
	}
	return list[0], err
}

func (d *document) ElementFromPoint(x, y float64) (api.Element, error) { return d.w.atPoint(d.n, x, y) }
func (d *document) ElementsFromPoint(x, y float64) ([]api.Element, error) {
	return d.w.fromPoint(d.n, x, y, true)
}
func (s *shadowRoot) ElementFromPoint(x, y float64) (api.Element, error) {
	return s.w.atPoint(s.n, x, y)
}
func (s *shadowRoot) ElementsFromPoint(x, y float64) ([]api.Element, error) {
	return s.w.fromPoint(s.n, x, y, true)
}
func (d *document) ScrollingElement() api.Element { return as[api.Element](scroller(d.n)) }

// scroller is the element that stands for the window in scrollTop and the like.
func scroller(d *dom.Document) *dom.Node {
	n := root(d)
	if d.Mode == dom.Quirks && n != nil {
		return child(n, atom.Body)
	}
	return n
}

type screen struct{ w *Window }

func (*screen) IDLName() string      { return "Screen" }
func (s *screen) AvailWidth() int32  { return s.w.InnerWidth() }
func (s *screen) AvailHeight() int32 { return s.w.InnerHeight() }
func (s *screen) Width() int32       { return s.w.InnerWidth() }
func (s *screen) Height() int32      { return s.w.InnerHeight() }
func (*screen) ColorDepth() uint32   { return 24 }
func (*screen) PixelDepth() uint32   { return 24 }

func (w *Window) Screen() api.Screen            { return w.screen }
func (w *Window) InnerWidth() int32             { return whole(w.view().Environment().Width) }
func (w *Window) InnerHeight() int32            { return whole(w.view().Environment().Height) }
func (w *Window) OuterWidth() int32             { return w.InnerWidth() }
func (w *Window) OuterHeight() int32            { return w.InnerHeight() }
func (w *Window) ScrollX() float64              { x, _ := w.view().Scroll(); return x }
func (w *Window) ScrollY() float64              { _, y := w.view().Scroll(); return y }
func (w *Window) PageXOffset() float64          { return w.ScrollX() }
func (w *Window) PageYOffset() float64          { return w.ScrollY() }
func (w *Window) ScreenX() int32                { return 0 }
func (w *Window) ScreenY() int32                { return 0 }
func (w *Window) DevicePixelRatio() float64     { return w.view().Environment().Resolution }
func (w *Window) Scroll(a, b optionalAny) error { return w.ScrollTo(a, b) }
func (w *Window) ScrollTo(a, b optionalAny) error {
	return w.scroll(a, b, false, w.view().Scroll, w.view().ScrollTo)
}
func (w *Window) ScrollBy(a, b optionalAny) error {
	return w.scroll(a, b, true, w.view().Scroll, w.view().ScrollTo)
}

// mediaQuery is a MediaQueryList. One with a listener stays until the page ends.
type mediaQuery struct {
	target
	w       *Window
	list    sheet.MediaList
	matched bool // when a change was last told
	kept    bool
}

func (w *Window) MatchMedia(query string) (api.MediaQueryList, error) {
	m := &mediaQuery{w: w, list: sheet.ParseMediaText(js.USVString(query))}
	m.init(w, m)
	m.matched = m.Matches()
	return m, nil
}

const maxQueries = 10_000

func (m *mediaQuery) keep() error {
	if m.kept || len(m.w.queries) >= maxQueries {
		return nil
	}
	m.kept = true
	m.w.queries = append(m.w.queries, m)
	return m.w.rt.Pin(m)
}

func (m *mediaQuery) AddEventListener(name string, cb api.EventListener, o any) error {
	if err := m.keep(); err != nil {
		return err
	}
	return m.target.AddEventListener(name, cb, o)
}
func (m *mediaQuery) SetEventHandler(c *bind.Ctx, name string, v js.Value) error {
	if err := m.keep(); err != nil {
		return err
	}
	return m.target.SetEventHandler(c, name, v)
}

// mediaChanged tells the queries whose answer changed.
func (w *Window) mediaChanged() {
	for _, m := range w.queries {
		if v := m.Matches(); v != m.matched {
			m.matched = v
			e := &mediaQueryListEvent{event{w: w}, api.MediaQueryListEventInit{Media: m.Media(), Matches: v}}
			e.init("change", api.EventInit{})
			w.fireEvent(&m.own, e)
		}
	}
}

func (*mediaQuery) IDLName() string { return "MediaQueryList" }
func (m *mediaQuery) Media() string { return m.list.String() }
func (m *mediaQuery) Matches() bool {
	env := m.w.view().Environment()
	return m.list.Matches(&env)
}
func (m *mediaQuery) AddListener(cb api.EventListener) error {
	return m.AddEventListener("change", cb, nil)
}
func (m *mediaQuery) RemoveListener(cb api.EventListener) error {
	return m.RemoveEventListener("change", cb, nil)
}

// RequestIdleCallback is a short timer. Its deadline is a plain object.
func (w *Window) RequestIdleCallback(cb api.IdleRequestCallback, _ optionalAny) (uint32, error) {
	id, err := w.loop.SetTimer(time.Millisecond, false, func() error {
		v, err := w.rl.Eval("start", "({didTimeout: false, timeRemaining: () => 10})")
		if err != nil {
			return err
		}
		deadline, err := bind.Any(&bind.Ctx{Realm: w.rl}, v)
		if err == nil {
			err = cb.Call(nil, deadline)
		}
		w.report(err)
		return nil
	})
	return uint32(id), err
}
func (w *Window) CancelIdleCallback(id uint32) error { return w.ClearTimeout(int32(id)) }

// intersectionObserver compares once, when it is asked to observe. Later changes
// need a layout that tells about them.
type intersectionObserver struct {
	w    *Window
	cb   api.IntersectionObserverCallback
	list []*intersection
}

type intersectionObservers struct{ w *Window }

func (s intersectionObservers) New(cb api.IntersectionObserverCallback, _ optionalAny) (api.IntersectionObserver, error) {
	return &intersectionObserver{w: s.w, cb: cb}, nil
}

func (*intersectionObserver) IDLName() string { return "IntersectionObserver" }
func (o *intersectionObserver) TraceJS(t idl.Trace) {
	for _, e := range o.list {
		e.TraceJS(t)
	}
}
func (o *intersectionObserver) Observe(e api.Element) error {
	v := &intersection{w: o.w, n: domNode(e), at: o.w.now()}
	if v.n.Document() == o.w.doc.n {
		r, ratio, in, err := o.w.view().Intersection(v.n)
		if err != nil {
			return err
		}
		v.box, v.ratio, v.in = r, ratio, in
	}
	o.list = append(o.list, v)
	if len(o.list) > 1 {
		return nil
	}
	if err := o.w.rt.Pin(o); err != nil {
		return err
	}
	_, err := o.w.loop.SetTimer(0, false, func() error {
		defer o.w.rt.Unpin(o)
		if list, _ := o.TakeRecords(); len(list) > 0 {
			o.w.report(o.cb.Call(o, list, o))
		}
		return nil
	})
	return err
}
func (o *intersectionObserver) Unobserve(e api.Element) error {
	for i, v := range o.list {
		if v.n == domNode(e) {
			o.list = append(o.list[:i:i], o.list[i+1:]...)
			break
		}
	}
	return nil
}
func (o *intersectionObserver) Disconnect() error { o.list = nil; return nil }
func (o *intersectionObserver) TakeRecords() ([]api.IntersectionObserverEntry, error) {
	var out []api.IntersectionObserverEntry
	for _, e := range o.list {
		out = append(out, e)
	}
	o.list = nil
	return out, nil
}

type intersection struct {
	w  *Window
	n  *dom.Node
	at float64

	box   Rect // the part that can be seen
	ratio float64
	in    bool
}

func (*intersection) IDLName() string       { return "IntersectionObserverEntry" }
func (e *intersection) TraceJS(t idl.Trace) { e.n.TraceTo(t) }
func (e *intersection) Time() float64       { return e.at }
func (e *intersection) BoundingClientRect() api.DOMRectReadOnly {
	return &fixedRect{*e.w.obj(e.n).(based).base().box(e.w.view().BoundingClientRect)}
}
func (e *intersection) IntersectionRect() api.DOMRectReadOnly {
	return &fixedRect{rect{e.box.X, e.box.Y, e.box.W, e.box.H}}
}
func (e *intersection) RootBounds() api.DOMRectReadOnly {
	env := e.w.view().Environment()
	return &fixedRect{rect{width: env.Width, height: env.Height}}
}
func (e *intersection) IsIntersecting() bool       { return e.in }
func (e *intersection) IntersectionRatio() float64 { return e.ratio }
func (e *intersection) Target() api.Element        { return as[api.Element](e.n) }

// resizeObserver never sees a change.
type resizeObserver struct{ _ int }

type resizeObservers struct{}

func (resizeObservers) New(idl.Any) (api.ResizeObserver, error) { return &resizeObserver{}, nil }

func (*resizeObserver) IDLName() string                        { return "ResizeObserver" }
func (*resizeObserver) Observe(api.Element, optionalAny) error { return nil }
func (*resizeObserver) Unobserve(api.Element) error            { return nil }
func (*resizeObserver) Disconnect() error                      { return nil }
