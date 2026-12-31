package layout

import (
	"slices"

	"github.com/AriT93/bobo/engine/dom"
)

// laidOut returns the placed boxes of a node.
func (v *View) laidOut(n *dom.Node) ([]*box, error) {
	if !v.connected(n) {
		return nil, nil
	}
	if err := v.Update(); err != nil {
		return nil, err
	}
	boxes := v.tree.of(n)
	if slices.ContainsFunc(boxes, func(b *box) bool { return b.port == nil }) {
		// A box that is in no line, such as a table column outside a table.
		boxes = slices.DeleteFunc(slices.Clone(boxes), func(b *box) bool { return b.port == nil })
	}
	return boxes, nil
}

// rects returns the border box rectangles of a box in layout coordinates of
// the document: one for a box, one for each line of an inline or text box.
func (b *box) rects(out []Rect) []Rect {
	if b.kind != kInline && b.kind != kText && b.kind != kBreak {
		return append(out, Rect{b.ax, b.ay, b.w, b.h})
	}
	ox, oy := b.ax-b.x, b.ay-b.y
	for _, f := range b.frags {
		out = append(out, Rect{f.X + ox, f.Y + oy, f.W, f.H})
	}
	return out
}

// ClientRects returns what getClientRects returns for an element, or the
// rectangles of a text node, in viewport coordinates.
func (v *View) ClientRects(n *dom.Node) ([]Rect, error) {
	boxes, err := v.laidOut(n)
	var out []Rect
	for _, b := range boxes {
		for _, r := range b.rects(nil) {
			out = append(out, b.port.m.rect(r))
		}
	}
	return out, err
}

// BoundingClientRect returns what getBoundingClientRect returns (CSSOM View
// §6).
func (v *View) BoundingClientRect(n *dom.Node) (Rect, error) {
	rects, err := v.ClientRects(n)
	if len(rects) == 0 {
		return Rect{}, err
	}
	u, found := rects[0], rects[0].W != 0 || rects[0].H != 0
	for _, r := range rects[1:] {
		if r.W == 0 && r.H == 0 {
			continue
		}
		if found {
			u = u.Union(r)
		} else {
			u, found = r, true
		}
	}
	return u, err
}

// BoxModel returns the border, padding and content boxes of an element in
// viewport coordinates, and whether it has a box. For an inline element they
// surround all its lines.
func (v *View) BoxModel(el *dom.Node) (border, padding, content Rect, ok bool, err error) {
	boxes, err := v.laidOut(el)
	if len(boxes) == 0 {
		return Rect{}, Rect{}, Rect{}, false, err
	}
	b := boxes[0]
	var rects []Rect
	for _, x := range boxes {
		rects = x.rects(rects)
	}
	if len(rects) == 0 {
		return Rect{}, Rect{}, Rect{}, false, err
	}
	r := rects[0]
	for _, x := range rects[1:] {
		r = r.Union(x)
	}
	shrink := func(r Rect, e edges) Rect {
		return Rect{r.X + e[left], r.Y + e[top], max(r.W-e.horizontal(), 0), max(r.H-e.vertical(), 0)}
	}
	p := shrink(r, b.border)
	return b.port.m.rect(r), b.port.m.rect(p), b.port.m.rect(shrink(p, b.padding)), true, err
}

// OffsetParent returns what offsetParent returns (CSSOM View §7).
func (v *View) OffsetParent(el *dom.Node) (*dom.Node, error) {
	boxes, err := v.laidOut(el)
	if len(boxes) == 0 {
		return nil, err
	}
	return v.offsetParent(el, boxes[0]), nil
}

func (v *View) offsetParent(el *dom.Node, b *box) *dom.Node {
	if b == v.tree.root || el.Data == "body" || b.s.position == posFixed && b.containing() == nil {
		return nil
	}
	i := 0
	for p := flatParent(el); p != nil && i < 2*MaxDepth; p, i = flatParent(p), i+1 {
		pb := v.tree.boxes[p]
		if pb == nil {
			continue
		}
		s := pb.s
		if b.s.position == posFixed && !s.containsFixed() {
			continue
		}
		switch {
		case s.position != posStatic || s.containsFixed():
			return p
		case p.NamespaceURI == dom.HTML && p.Data == "body":
			return p
		case b.s.position == posStatic && p.NamespaceURI == dom.HTML && (p.Data == "td" || p.Data == "th" || p.Data == "table"):
			return p
		}
	}
	return nil
}

// OffsetRect returns offsetLeft, offsetTop, offsetWidth and offsetHeight.
// Scrolling and transforms do not change them.
func (v *View) OffsetRect(el *dom.Node) (Rect, error) {
	boxes, err := v.laidOut(el)
	var rects []Rect
	for _, b := range boxes {
		rects = b.rects(rects)
	}
	if len(rects) == 0 {
		return Rect{}, err
	}
	r := rects[0]
	u := r
	for _, x := range rects[1:] {
		u = u.Union(x)
	}
	out := Rect{r.X, r.Y, u.W, u.H}
	if el.NamespaceURI == dom.HTML && el.Data == "body" {
		out.X, out.Y = 0, 0
		return out, err
	}
	if p := v.offsetParent(el, boxes[0]); p != nil {
		pb := v.tree.boxes[p]
		if !(p.Data == "body" && pb.s.position == posStatic) {
			pad := pb.paddingBox()
			if pb.kind == kInline {
				pad.X, pad.Y = pb.ax+pb.border[left], pb.ay+pb.border[top]
			}
			out.X, out.Y = out.X-pad.X, out.Y-pad.Y
		}
	}
	return out, err
}

// viewportElement reports whether the client and scroll sizes of the element
// are those of the viewport.
func (v *View) viewportElement(el *dom.Node) bool {
	root := v.tree.root
	if root == nil {
		return false
	}
	if v.quirks {
		return el.NamespaceURI == dom.HTML && el.Data == "body" && el.Parent == root.el
	}
	return el == root.el
}

// ClientRect returns clientLeft, clientTop, clientWidth and clientHeight.
// Scrollbars take no room.
func (v *View) ClientRect(el *dom.Node) (Rect, error) {
	boxes, err := v.laidOut(el)
	if len(boxes) == 0 {
		return Rect{}, err
	}
	b := boxes[0]
	if v.viewportElement(el) {
		return Rect{0, 0, v.opts.Width, v.opts.Height}, nil
	}
	if b.kind == kInline {
		return Rect{}, nil
	}
	p := b.paddingBox()
	return Rect{b.border[left], b.border[top], p.W, p.H}, nil
}

// ScrollSize returns scrollWidth and scrollHeight.
func (v *View) ScrollSize(el *dom.Node) (w, h float64, err error) {
	boxes, err := v.laidOut(el)
	if len(boxes) == 0 {
		return 0, 0, err
	}
	b := boxes[0]
	if v.viewportElement(el) {
		root := v.tree.root
		return max(v.opts.Width, root.extentR, root.ax+root.w), max(v.opts.Height, root.extentB, root.ay+root.h+root.margin[bottom]), nil
	}
	if b.kind == kInline {
		return 0, 0, nil
	}
	p := b.paddingBox()
	w, h = p.W, p.H
	if b.extentR > b.ax {
		w = max(w, b.extentR-p.X+b.padding[right])
	}
	if b.extentB > b.ay {
		h = max(h, b.extentB-p.Y+b.padding[bottom])
	}
	return w, h, nil
}

// Crossing is where a target and the root of an IntersectionObserver meet, in
// viewport coordinates.
type Crossing struct {
	Target, Root Rect
	// Both is the visible part of the target. In is set if they touch at all.
	Both  Rect
	Ratio float64
	In    bool
}

// Intersection compares an element with the viewport, or with root if it is not
// nil and holds the element (Intersection Observer §3.2). grow applies the root
// margin. It may be nil.
func (v *View) Intersection(el, root *dom.Node, grow func(Rect) Rect) (c Crossing, err error) {
	boxes, err := v.laidOut(el)
	if len(boxes) == 0 {
		return c, err
	}
	clips := boxes[0].port.clip
	visible := Rect{0, 0, v.opts.Width, v.opts.Height}
	if root != nil && root.Type == dom.ElementNode {
		at := v.tree.boxes[root]
		if at == nil || at.port == nil {
			return c, nil
		}
		clips = clip{}
		b := boxes[0].containing()
		for ; b != nil && b != at; b = b.containing() {
			if b.clipsContent() {
				clips = clips.with(b.port.m.rect(b.paddingBox()), b)
			}
		}
		if b == nil {
			return c, nil // the root does not hold the target
		}
		if at.clipsContent() {
			visible = at.port.m.rect(at.paddingBox())
		} else if visible, err = v.BoundingClientRect(root); err != nil {
			return c, err
		}
	}
	if c.Target, err = v.BoundingClientRect(el); err != nil {
		return c, err
	}
	if grow != nil {
		visible = grow(visible)
	}
	c.Root = visible
	if clips.on {
		visible = visible.Intersect(clips.r)
	}
	// Rectangles that only share an edge intersect.
	t := c.Target
	if t.X > visible.Right() || t.Right() < visible.X || t.Y > visible.Bottom() || t.Bottom() < visible.Y {
		return c, nil
	}
	c.In, c.Both, c.Ratio = true, t.Intersect(visible), 1
	if area := t.W * t.H; area > 0 {
		c.Ratio = min(c.Both.W*c.Both.H/area, 1)
	}
	return c, nil
}

func (b *box) clipsContent() bool {
	return b.kind != kInline && b.parent != nil && b.s.clips()
}

// containing returns the box that b is placed in: the parent, or the containing
// block of a positioned box. It is nil for the viewport.
func (b *box) containing() *box {
	if b.kind == kText || !b.s.outOfFlow() {
		return b.parent
	}
	for p := b.parent; p != nil; p = p.parent {
		if p.kind != kText && p.s.c != nil && (b.s.position == posAbsolute && p.s.position != posStatic || p.s.containsFixed()) {
			return p
		}
	}
	return nil
}

// Size returns the border box size of an element and its content box, whose
// place is from the padding box. Transforms do not change them. An inline box
// has none.
func (v *View) Size(el *dom.Node) (w, h float64, content Rect, err error) {
	boxes, err := v.laidOut(el)
	if len(boxes) == 0 || boxes[0].kind == kInline || boxes[0].kind == kText || boxes[0].kind == kBreak {
		return 0, 0, Rect{}, err
	}
	b := boxes[0]
	p := b.paddingBox()
	return b.w, b.h, Rect{b.padding[left], b.padding[top], max(p.W-b.padding.horizontal(), 0), max(p.H-b.padding.vertical(), 0)}, err
}
