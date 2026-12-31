package layout

import (
	"cmp"
	"slices"

	"github.com/AriT93/bobo/engine/dom"
)

// target is one rectangle of the display list, in paint order.
type target struct {
	el   *dom.Node
	r    Rect // in layout coordinates
	port *port
}

type unit struct {
	z     int
	items []*box
}

// stacking holds the positioned boxes of one stacking context.
type stacking struct{ units []*unit }

// layers are the paint layers of one box (CSS 2 Appendix E).
type layers struct{ blocks, floats, lines []*box }

func (x layers) all() []*box { return slices.Concat(x.blocks, x.floats, x.lines) }

type painter struct {
	l *layouter
	// marks, if not nil, receives where contexts end in the result of context.
	marks *paintMarks
}

// paintMarks are places in the flat list of boxes that painting needs and hit
// testing does not.
type paintMarks struct {
	ends map[*box]*box // the last box of each stacking context
	// outlines holds, by the last box of a layer, the first ones of the layers
	// that end there, inner ones first: their outlines are painted then, over
	// the layer and under the positioned boxes above it.
	outlines map[*box][]*box
}

func (m *paintMarks) layer(items []*box) {
	if m != nil {
		last := items[len(items)-1]
		m.outlines[last] = append(m.outlines[last], items[0])
	}
}

func createsContext(b *box) bool {
	s := b.s
	if s.position == posFixed || s.position == posSticky || s.opacity < 1 || s.isolated {
		return true
	}
	if !s.zAuto && (s.position != posStatic || b.parent != nil && (b.parent.kind == kFlex || b.parent.kind == kGrid)) {
		return true
	}
	return s.c != nil && b.kind != kInline && b.kind != kText && s.containsFixed()
}

// add records the rectangles of a box that can be hit.
func (p *painter) add(out []target, b *box) []target {
	if b.s.hidden || b.s.noPointer || b.port == nil {
		return out
	}
	owner := b
	for owner.el == nil && owner.parent != nil {
		owner = owner.parent
	}
	for _, r := range b.rects(nil) {
		out = append(out, target{owner.el, r, b.port})
	}
	return out
}

// context paints a box that forms a stacking context.
func (p *painter) context(b *box, depth int) []*box {
	ctx := &stacking{}
	var own layers
	p.kids(b, &own, ctx, depth)
	slices.SortStableFunc(ctx.units, func(a, b *unit) int { return cmp.Compare(a.z, b.z) })
	out := []*box{b}
	i := 0
	for ; i < len(ctx.units) && ctx.units[i].z < 0; i++ {
		out = append(out, ctx.units[i].items...)
	}
	out = append(out, own.all()...)
	p.marks.layer(out)
	for ; i < len(ctx.units); i++ {
		out = append(out, ctx.units[i].items...)
	}
	if p.marks != nil {
		p.marks.ends[b] = out[len(out)-1]
	}
	return out
}

func (p *painter) kids(b *box, into *layers, ctx *stacking, depth int) {
	if depth > 3*MaxDepth {
		return
	}
	kids := b.kids
	if b.kind == kGrid {
		kids = orderChildren(b, true)
	}
	for _, k := range kids {
		p.l.step(1)
		positioned := k.kind != kText && (k.s.position != posStatic || createsContext(k))
		switch {
		case positioned:
			u := &unit{}
			if !k.s.zAuto {
				u.z = k.s.z
			}
			ctx.units = append(ctx.units, u)
			if createsContext(k) {
				u.items = p.context(k, depth+1)
				break
			}
			// Positioned descendants belong to the surrounding context.
			var own layers
			p.kids(k, &own, ctx, depth+1)
			u.items = append([]*box{k}, own.all()...)
			p.marks.layer(u.items)
		case k.kind != kText && k.s.float != noFloat && b.kind != kGrid:
			var own layers
			p.kids(k, &own, ctx, depth+1)
			into.floats = append(append(into.floats, k), own.all()...)
		case k.atomic():
			var own layers
			p.kids(k, &own, ctx, depth+1)
			into.lines = append(append(into.lines, k), own.all()...)
		case k.inlineLevel():
			into.lines = append(into.lines, k)
			p.kids(k, into, ctx, depth+1)
		default:
			into.blocks = append(into.blocks, k)
			p.kids(k, into, ctx, depth+1)
		}
	}
}

// displayList returns the hit rectangles in paint order.
func (v *View) displayList() ([]target, error) {
	if err := v.Update(); err != nil {
		return nil, err
	}
	if v.hits != nil || v.tree.root == nil {
		return v.hits, nil
	}
	p := &painter{l: v.newLayouter()}
	err := v.guard(&p.l.work, func() {
		for _, b := range p.context(v.tree.root, 0) {
			v.hits = p.add(v.hits, b)
		}
	})
	return v.hits, err
}

// ElementsFromPoint returns what elementsFromPoint returns for the viewport
// point, topmost first. Elements in shadow trees are not retargeted.
func (v *View) ElementsFromPoint(x, y float64) ([]*dom.Node, error) {
	return v.fromPoint(x, y, -1)
}

// ElementFromPoint returns the topmost element at the viewport point, or nil.
func (v *View) ElementFromPoint(x, y float64) (*dom.Node, error) {
	out, err := v.fromPoint(x, y, 1)
	if len(out) == 0 {
		return nil, err
	}
	return out[0], err
}

func (v *View) fromPoint(x, y float64, most int) ([]*dom.Node, error) {
	list, err := v.displayList()
	if err != nil || v.tree.root == nil || !(x >= 0 && y >= 0 && x <= v.opts.Width && y <= v.opts.Height) {
		return nil, err
	}
	var out []*dom.Node
	seen := map[*dom.Node]bool{}
	add := func(el *dom.Node) {
		if el != nil && !seen[el] {
			seen[el] = true
			out = append(out, el)
		}
	}
	for i := len(list) - 1; i >= 0 && len(out) != most; i-- {
		t := &list[i]
		clip := t.port.clip
		if clip.on && (x < clip.r.X || y < clip.r.Y || x >= clip.r.Right() || y >= clip.r.Bottom()) {
			continue
		}
		if px, py, ok := t.port.m.invert(x, y); ok && px >= t.r.X && py >= t.r.Y && px < t.r.Right() && py < t.r.Bottom() {
			add(t.el)
		}
	}
	// The root element is under everything.
	if len(out) != most {
		add(v.tree.root.el)
	}
	return out, nil
}
