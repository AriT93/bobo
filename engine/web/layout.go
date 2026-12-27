package web

import (
	"time"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// This file answers questions about layout for a page that has none: every
// element is a box without a size at the top left. An IntersectionObserver
// calls everything visible once, so that pages load what they show late.

// The size of the window that scripts and media queries see.
const (
	viewWidth  = 1280
	viewHeight = 720
)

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

func (n *node) GetClientRects() ([]api.DOMRect, error)      { return nil, nil }
func (n *node) GetBoundingClientRect() (api.DOMRect, error) { return &rect{}, nil }
func (n *node) ScrollIntoView(optionalAny) error            { return nil }
func (n *node) Scroll(_, _ optionalAny) error               { return nil }
func (n *node) ScrollTo(_, _ optionalAny) error             { return nil }
func (n *node) ScrollBy(_, _ optionalAny) error             { return nil }
func (n *node) ScrollTop() float64                          { return 0 }
func (n *node) ScrollLeft() float64                         { return 0 }
func (n *node) SetScrollTop(float64) error                  { return nil }
func (n *node) SetScrollLeft(float64) error                 { return nil }
func (n *node) ScrollWidth() int32                          { return n.ClientWidth() }
func (n *node) ScrollHeight() int32                         { return n.ClientHeight() }
func (n *node) ClientTop() int32                            { return 0 }
func (n *node) ClientLeft() int32                           { return 0 }
func (n *node) OffsetParent() api.Element                   { return nil }
func (n *node) OffsetTop() int32                            { return 0 }
func (n *node) OffsetLeft() int32                           { return 0 }
func (n *node) OffsetWidth() int32                          { return 0 }
func (n *node) OffsetHeight() int32                         { return 0 }

// The root has the size of the window.
func (n *node) ClientWidth() int32 {
	if n.n.IsRoot() {
		return viewWidth
	}
	return 0
}
func (n *node) ClientHeight() int32 {
	if n.n.IsRoot() {
		return viewHeight
	}
	return 0
}

func (d *document) ElementFromPoint(x, y float64) (api.Element, error) { return nil, nil }
func (d *document) ScrollingElement() api.Element                      { return d.DocumentElement() }

type screen struct{ _ int }

func (*screen) IDLName() string    { return "Screen" }
func (*screen) AvailWidth() int32  { return viewWidth }
func (*screen) AvailHeight() int32 { return viewHeight }
func (*screen) Width() int32       { return viewWidth }
func (*screen) Height() int32      { return viewHeight }
func (*screen) ColorDepth() uint32 { return 24 }
func (*screen) PixelDepth() uint32 { return 24 }

func (w *Window) Screen() api.Screen              { return &screen{} }
func (w *Window) InnerWidth() int32               { return viewWidth }
func (w *Window) InnerHeight() int32              { return viewHeight }
func (w *Window) OuterWidth() int32               { return viewWidth }
func (w *Window) OuterHeight() int32              { return viewHeight }
func (w *Window) ScrollX() float64                { return 0 }
func (w *Window) ScrollY() float64                { return 0 }
func (w *Window) PageXOffset() float64            { return 0 }
func (w *Window) PageYOffset() float64            { return 0 }
func (w *Window) ScreenX() int32                  { return 0 }
func (w *Window) ScreenY() int32                  { return 0 }
func (w *Window) DevicePixelRatio() float64       { return 1 }
func (w *Window) Scroll(_, _ optionalAny) error   { return nil }
func (w *Window) ScrollTo(_, _ optionalAny) error { return nil }
func (w *Window) ScrollBy(_, _ optionalAny) error { return nil }

// mediaQuery never changes, as the window does not.
type mediaQuery struct {
	target
	list sheet.MediaList
}

func (w *Window) MatchMedia(query string) (api.MediaQueryList, error) {
	m := &mediaQuery{list: sheet.ParseMediaText(js.USVString(query))}
	m.init(w, m)
	return m, nil
}
func (*mediaQuery) IDLName() string { return "MediaQueryList" }
func (m *mediaQuery) Media() string { return m.list.String() }
func (m *mediaQuery) Matches() bool {
	env := sheet.DefaultEnvironment()
	env.Width, env.Height, env.Scripting = viewWidth, viewHeight, "enabled"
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
	o.list = append(o.list, &intersection{o.w, domNode(e), o.w.now()})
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
}

func (*intersection) IDLName() string                           { return "IntersectionObserverEntry" }
func (e *intersection) TraceJS(t idl.Trace)                     { e.n.TraceTo(t) }
func (e *intersection) Time() float64                           { return e.at }
func (e *intersection) BoundingClientRect() api.DOMRectReadOnly { return &fixedRect{} }
func (e *intersection) IntersectionRect() api.DOMRectReadOnly   { return &fixedRect{} }
func (e *intersection) RootBounds() api.DOMRectReadOnly {
	return &fixedRect{rect{width: viewWidth, height: viewHeight}}
}
func (e *intersection) IsIntersecting() bool       { return true }
func (e *intersection) IntersectionRatio() float64 { return 1 }
func (e *intersection) Target() api.Element        { return as[api.Element](e.n) }

// resizeObserver never sees a change.
type resizeObserver struct{ _ int }

type resizeObservers struct{}

func (resizeObservers) New(idl.Any) (api.ResizeObserver, error) { return &resizeObserver{}, nil }

func (*resizeObserver) IDLName() string                        { return "ResizeObserver" }
func (*resizeObserver) Observe(api.Element, optionalAny) error { return nil }
func (*resizeObserver) Unobserve(api.Element) error            { return nil }
func (*resizeObserver) Disconnect() error                      { return nil }
