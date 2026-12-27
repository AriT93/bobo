package web

import (
	"math"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// observe asks for a frame if something watches the layout.
func (w *Window) observe() {
	if len(w.crossings)+len(w.sizes)+len(w.images.lazy) > 0 {
		w.loop.RequestRender()
	}
}

// watching keeps an observer in list, and alive, while it has targets.
func watching[T comparable](w *Window, list *[]T, o T, targets int) error {
	i := slices.Index(*list, o)
	switch {
	case i < 0 && targets > 0:
		*list = append(*list, o)
		return w.rt.Pin(o)
	case i >= 0 && targets == 0:
		*list = slices.Delete(slices.Clone(*list), i, i+1)
		w.rt.Unpin(o)
	}
	return nil
}

// intersectionObserver follows Intersection Observer §3.
type intersectionObserver struct {
	w          *Window
	cb         api.IntersectionObserverCallback
	root       *dom.Node
	margin     [4]margin
	thresholds []float64
	targets    []*crossing
	at         map[*dom.Node]*crossing
	queue      []api.IntersectionObserverEntry
	posted     bool
}

// crossing is what an observer last told about a target.
type crossing struct {
	n     *dom.Node
	index int // of the threshold, -1 before the first time
	in    bool
}

// margin is a side of the root margin: pixels or a percentage.
type margin struct {
	n       float64
	percent bool
}

func (m margin) of(size float64) float64 {
	n := m.n
	if m.percent {
		n *= size / 100
	}
	return min(max(n, -1e9), 1e9)
}

func (m margin) String() string {
	if m.percent {
		return syntax.FormatNumber(m.n) + "%"
	}
	return syntax.FormatNumber(m.n) + "px"
}

type intersectionObservers struct{ w *Window }

func (s intersectionObservers) New(cb api.IntersectionObserverCallback, i api.IntersectionObserverInit) (api.IntersectionObserver, error) {
	o := &intersectionObserver{w: s.w, cb: cb, at: map[*dom.Node]*crossing{}}
	if n, ok := i.Root.(based); ok {
		o.root = n.base().n
	}
	var ok bool
	if o.margin, ok = parseMargin(i.RootMargin); !ok {
		return nil, idl.NewDOMException("SyntaxError", "rootMargin must be in pixels or percent")
	}
	switch t := i.Threshold.(type) {
	case float64:
		o.thresholds = []float64{t}
	case []float64:
		o.thresholds = slices.Clone(t)
	}
	if len(o.thresholds) == 0 {
		o.thresholds = []float64{0}
	}
	for _, t := range o.thresholds {
		if !(t >= 0 && t <= 1) {
			return nil, &idl.Error{Kind: idl.RangeError, Message: "a threshold must be from 0 to 1"}
		}
	}
	slices.Sort(o.thresholds)
	return o, nil
}

func parseMargin(s string) (m [4]margin, ok bool) {
	n := 0
	for _, v := range syntax.ParseValues(s) {
		switch {
		case v.Type == syntax.Whitespace:
			continue
		case n == 4:
			return m, false
		case v.Type == syntax.Percentage:
			m[n] = margin{v.Num, true}
		case v.Type == syntax.Dimension && strings.EqualFold(v.Text, "px"), v.Type == syntax.Number && v.Num == 0:
			m[n] = margin{n: v.Num}
		default:
			return m, false
		}
		n++
	}
	switch n {
	case 0:
		return m, true
	case 1:
		m[1] = m[0]
		fallthrough
	case 2:
		m[2] = m[0]
		fallthrough
	case 3:
		m[3] = m[1]
	}
	return m, true
}

func (o *intersectionObserver) grow(r Rect) Rect {
	t, right, b, l := o.margin[0].of(r.H), o.margin[1].of(r.W), o.margin[2].of(r.H), o.margin[3].of(r.W)
	return Rect{X: r.X - l, Y: r.Y - t, W: max(r.W+l+right, 0), H: max(r.H+t+b, 0)}
}

func (*intersectionObserver) IDLName() string { return "IntersectionObserver" }
func (o *intersectionObserver) TraceJS(t idl.Trace) {
	if o.root != nil {
		o.root.TraceTo(t)
	}
	for _, c := range o.targets {
		c.n.TraceTo(t)
	}
	for _, e := range o.queue {
		e.(*intersection).TraceJS(t)
	}
}
func (o *intersectionObserver) Root() any {
	if o.root == nil {
		return nil
	}
	return o.w.obj(o.root)
}
func (o *intersectionObserver) RootMargin() string {
	var s []string
	for _, m := range o.margin {
		s = append(s, m.String())
	}
	return strings.Join(s, " ")
}
func (o *intersectionObserver) Thresholds() []float64 { return o.thresholds }

func (o *intersectionObserver) Observe(e api.Element) error {
	n := domNode(e)
	if o.at[n] != nil {
		return nil
	}
	c := &crossing{n: n, index: -1}
	o.at[n] = c
	o.targets = append(o.targets, c)
	o.w.lazy.Store(true)
	err := watching(o.w, &o.w.crossings, o, len(o.targets))
	o.w.observe()
	return err
}
func (o *intersectionObserver) Unobserve(e api.Element) error {
	if c := o.at[domNode(e)]; c != nil {
		delete(o.at, c.n)
		o.targets = minus(o.targets, c)
	}
	return watching(o.w, &o.w.crossings, o, len(o.targets))
}
func (o *intersectionObserver) Disconnect() error {
	clear(o.at)
	o.targets, o.queue = nil, nil
	return watching(o.w, &o.w.crossings, o, 0)
}
func (o *intersectionObserver) TakeRecords() ([]api.IntersectionObserverEntry, error) {
	list := o.queue
	o.queue = nil
	return list, nil
}

// minus copies, so that a loop over list can go on.
func minus[T comparable](list []T, x T) []T {
	i := slices.Index(list, x)
	return slices.Concat(list[:i], list[i+1:])
}

// intersections is "run the update intersection observations steps".
func (w *Window) intersections() {
	now := w.now()
	for _, o := range w.crossings {
		for _, c := range o.targets {
			if w.rt.Interrupted() {
				return
			}
			if err := o.compare(c, now); err != nil {
				w.report(err)
				return
			}
		}
		if len(o.queue) > 0 && !o.posted {
			o.posted = true
			if err := w.rt.Pin(o); err != nil {
				w.report(err)
				return
			}
			w.post(func() error {
				o.posted = false
				defer w.rt.Unpin(o)
				if list, _ := o.TakeRecords(); len(list) > 0 {
					w.report(o.cb.Call(o, list, o))
				}
				return nil
			})
		}
	}
}

func (o *intersectionObserver) compare(c *crossing, now float64) error {
	var x layout.Crossing
	if d := o.w.doc.n; c.n.Document() == d && c.n.Connected() && (o.root == nil || o.root.Document() == d) {
		var err error
		if x, err = o.w.view().Intersection(c.n, o.root, o.grow); err != nil {
			return err
		}
	}
	index := 0
	if x.In {
		for index < len(o.thresholds) && o.thresholds[index] <= x.Ratio {
			index++
		}
	}
	// An element that touches the root below the first threshold does not
	// intersect for this observer.
	in := x.In && index > 0
	if index != c.index || in != c.in {
		c.index, c.in = index, in
		o.queue = append(o.queue, &intersection{x, c.n, now, in})
	}
	return nil
}

type intersection struct {
	x  layout.Crossing
	n  *dom.Node
	at float64
	in bool
}

func (*intersection) IDLName() string       { return "IntersectionObserverEntry" }
func (e *intersection) TraceJS(t idl.Trace) { e.n.TraceTo(t) }
func (e *intersection) Time() float64       { return e.at }
func (e *intersection) BoundingClientRect() api.DOMRectReadOnly {
	return fixed(e.x.Target)
}
func (e *intersection) IntersectionRect() api.DOMRectReadOnly { return fixed(e.x.Both) }
func (e *intersection) RootBounds() api.DOMRectReadOnly       { return fixed(e.x.Root) }
func (e *intersection) IsIntersecting() bool                  { return e.in }
func (e *intersection) IntersectionRatio() float64            { return e.x.Ratio }
func (e *intersection) Target() api.Element                   { return as[api.Element](e.n) }

func fixed(r Rect) *fixedRect { return &fixedRect{rect{r.X, r.Y, r.W, r.H}} }

// resizeObserver follows Resize Observer §3.
type resizeObserver struct {
	w       *Window
	cb      api.ResizeObserverCallback
	targets []*resizing
	at      map[*dom.Node]*resizing
}

// resizing is a ResizeObservation.
type resizing struct {
	n    *dom.Node
	box  api.ResizeObserverBoxOptions
	told [2]float64
	now  *resize // set while it is active
}

type resizeObservers struct{ w *Window }

func (s resizeObservers) New(cb api.ResizeObserverCallback) (api.ResizeObserver, error) {
	return &resizeObserver{w: s.w, cb: cb, at: map[*dom.Node]*resizing{}}, nil
}

func (*resizeObserver) IDLName() string { return "ResizeObserver" }
func (o *resizeObserver) TraceJS(t idl.Trace) {
	for _, r := range o.targets {
		r.n.TraceTo(t)
	}
}
func (o *resizeObserver) Observe(e api.Element, i api.ResizeObserverOptions) error {
	n := domNode(e)
	if r := o.at[n]; r != nil {
		if r.box == i.Box {
			return nil
		}
		o.targets = minus(o.targets, r)
	}
	r := &resizing{n: n, box: i.Box, told: [2]float64{-1, -1}} // the first size is always told
	o.at[n] = r
	o.targets = append(o.targets, r)
	err := watching(o.w, &o.w.sizes, o, len(o.targets))
	o.w.observe()
	return err
}
func (o *resizeObserver) Unobserve(e api.Element) error {
	if r := o.at[domNode(e)]; r != nil {
		delete(o.at, r.n)
		o.targets = minus(o.targets, r)
	}
	return watching(o.w, &o.w.sizes, o, len(o.targets))
}
func (o *resizeObserver) Disconnect() error {
	clear(o.at)
	o.targets = nil
	return watching(o.w, &o.w.sizes, o, 0)
}

// resizeObservations tells about sizes that changed. What the callbacks
// change is told in the same frame if it is deeper in the tree, and in the
// next one if not, so this ends.
func (w *Window) resizeObservations() {
	for depth := -1; ; {
		found, skipped, next := false, false, math.MaxInt
		for _, o := range w.sizes {
			for _, r := range o.targets {
				if w.rt.Interrupted() {
					return
				}
				now, err := w.sizeOf(r.n)
				if err != nil {
					w.report(err)
					return
				}
				r.now = nil
				if now.of(r.box) == r.told {
					continue
				}
				if d := flatDepth(r.n); d > depth {
					r.now, found, next = now, true, min(next, d)
				} else {
					skipped = true
				}
			}
		}
		if !found {
			if skipped {
				const text = "ResizeObserver loop completed with undelivered notifications."
				e := &errorEvent{event: event{w: w}, message: text}
				e.init("error", api.EventInit{Cancelable: true})
				w.reportEvent(e, text)
				w.loop.RequestRender()
			}
			return
		}
		depth = next
		for _, o := range w.sizes {
			var list []api.ResizeObserverEntry
			for _, r := range o.targets {
				if r.now != nil {
					r.told = r.now.of(r.box)
					list, r.now = append(list, r.now), nil
				}
			}
			if len(list) > 0 {
				w.report(o.cb.Call(o, list, o))
				if w.rt.Interrupted() {
					return
				}
			}
		}
	}
}

// flatDepth counts the ancestors of n across shadow roots.
func flatDepth(n *dom.Node) (d int) {
	for ; n != nil; d++ {
		if n.Parent == nil && n.Host != nil {
			n = n.Host
		} else {
			n = n.Parent
		}
	}
	return d
}

// resize is a ResizeObserverEntry.
type resize struct {
	n               *dom.Node
	content         Rect
	border, in, dev [2]float64 // inline and block sizes
}

func (w *Window) sizeOf(n *dom.Node) (*resize, error) {
	e := &resize{n: n}
	if n.Document() != w.doc.n || !n.Connected() {
		return e, nil
	}
	v := w.view()
	width, height, content, err := v.Size(n)
	if err != nil {
		return nil, err
	}
	e.content = content
	e.border, e.in = [2]float64{width, height}, [2]float64{content.W, content.H}
	if m, _ := v.ResolvedValue(n, "", "writing-mode"); strings.HasPrefix(m, "vertical") || strings.HasPrefix(m, "sideways") {
		e.border[0], e.border[1] = height, width
		e.in[0], e.in[1] = content.H, content.W
	}
	dpr := v.Environment().Resolution
	e.dev = [2]float64{math.Round(e.in[0] * dpr), math.Round(e.in[1] * dpr)}
	return e, nil
}

func (e *resize) of(box api.ResizeObserverBoxOptions) [2]float64 {
	switch box {
	case api.ResizeObserverBoxOptionsBorderBox:
		return e.border
	case api.ResizeObserverBoxOptionsDevicePixelContentBox:
		return e.dev
	}
	return e.in
}

func (*resize) IDLName() string                    { return "ResizeObserverEntry" }
func (e *resize) TraceJS(t idl.Trace)              { e.n.TraceTo(t) }
func (e *resize) Target() api.Element              { return as[api.Element](e.n) }
func (e *resize) ContentRect() api.DOMRectReadOnly { return fixed(e.content) }
func (e *resize) BorderBoxSize() []api.ResizeObserverSize {
	return []api.ResizeObserverSize{&boxSize{e.border}}
}
func (e *resize) ContentBoxSize() []api.ResizeObserverSize {
	return []api.ResizeObserverSize{&boxSize{e.in}}
}
func (e *resize) DevicePixelContentBoxSize() []api.ResizeObserverSize {
	return []api.ResizeObserverSize{&boxSize{e.dev}}
}

type boxSize struct{ size [2]float64 }

func (*boxSize) IDLName() string       { return "ResizeObserverSize" }
func (s *boxSize) InlineSize() float64 { return s.size[0] }
func (s *boxSize) BlockSize() float64  { return s.size[1] }
