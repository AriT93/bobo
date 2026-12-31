package layout

import (
	"math"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/paint"
)

// matrix is a 2D transform: x' = a*x + c*y + e, y' = b*x + d*y + f.
type matrix struct{ a, b, c, d, e, f float64 }

var identity = matrix{a: 1, d: 1}

func translate(x, y float64) matrix { return matrix{1, 0, 0, 1, x, y} }

// mul returns the transform that applies n and then m.
func (m matrix) mul(n matrix) matrix {
	return matrix{
		clamp(m.a*n.a + m.c*n.b), clamp(m.b*n.a + m.d*n.b),
		clamp(m.a*n.c + m.c*n.d), clamp(m.b*n.c + m.d*n.d),
		clamp(m.a*n.e + m.c*n.f + m.e), clamp(m.b*n.e + m.d*n.f + m.f),
	}
}

// rect returns the rectangle around the transformed r.
func (m matrix) rect(r Rect) Rect {
	if m.a == 1 && m.b == 0 && m.c == 0 && m.d == 1 {
		return Rect{r.X + m.e, r.Y + m.f, r.W, r.H}
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float64{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X, r.Y + r.H}, {r.X + r.W, r.Y + r.H}} {
		x, y := m.a*p[0]+m.c*p[1]+m.e, m.b*p[0]+m.d*p[1]+m.f
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return Rect{clamp(x0), clamp(y0), clamp(x1 - x0), clamp(y1 - y0)}
}

// invert maps a client point back, and reports whether the transform can be
// inverted.
func (m matrix) invert(x, y float64) (float64, float64, bool) {
	det := m.a*m.d - m.b*m.c
	if det == 0 || det != det {
		return 0, 0, false
	}
	x, y = x-m.e, y-m.f
	return (m.d*x - m.c*y) / det, (m.a*y - m.b*x) / det, true
}

// clip is what overflow leaves visible, in client coordinates.
type clip struct {
	r  Rect
	on bool
	// Painting needs the parts of r: the clip outside, and what owner adds.
	parent *clip
	owner  *box
	area   Rect
}

func (c clip) with(r Rect, b *box) clip {
	parent := c
	area := r
	if c.on {
		r = c.r.Intersect(r)
	}
	return clip{r: r, on: true, parent: &parent, owner: b, area: area}
}

// place is where a box is, and its size.
type place struct {
	// x and y place the border box, from the border box of the nearest
	// ancestor that lays out its own content.
	x, y, w, h float64
	// ax and ay are the border box in layout coordinates of the document,
	// before scrolling and transforms.
	ax, ay float64
	// frags are the line pieces of inline and text boxes, placed as x and y.
	frags []Rect
	// textRuns retain the placed, transformed text only for display-list use.
	textRuns []textRun
	// port is nil for a box that is not placed.
	port *port
}

// port shows layout coordinates in the viewport. Boxes share it.
type port struct {
	m        matrix
	clip     clip
	paintMap *paint.Affine
}

func (p *port) moved(m matrix) *port { return &port{m: p.m.mul(m), clip: p.clip} }

// displayMap is shared by commands from this port. Translations stay in
// viewport coordinates, preserving the existing pixel snapping path.
func (p *port) displayMap() *paint.Affine {
	m := p.m
	if m.a == 1 && m.b == 0 && m.c == 0 && m.d == 1 {
		return nil
	}
	if p.paintMap == nil {
		p.paintMap = &paint.Affine{A: m.a, B: m.b, C: m.c, D: m.d, E: m.e, F: m.f}
	}
	return p.paintMap
}

func (p *port) displayRect(r Rect) Rect {
	if p.displayMap() == nil {
		return p.m.rect(r)
	}
	return r
}

// containing is a containing block for positioned boxes.
type containing struct {
	r    Rect
	port *port
}

type placer struct {
	*layouter
	port Rect // the scrollport for sticky boxes
}

// paddingBox returns the padding box of a placed box in layout coordinates.
func (b *box) paddingBox() Rect {
	return Rect{b.ax + b.border[left], b.ay + b.border[top],
		max(b.w-b.border.horizontal(), 0), max(b.h-b.border.vertical(), 0)}
}

// ownsContent reports whether what is inside the box is placed from it.
func (b *box) ownsContent() bool {
	switch b.kind {
	case kInline, kText, kBreak, kRow, kRowGroup, kCol, kColGroup:
		return false
	}
	return true
}

// layoutRoot lays out the root element in the initial containing block.
func (l *layouter) layoutRoot(root *box) {
	vw, vh := l.v.opts.Width, l.v.opts.Height
	if root.s.writingMode != horizontalTB {
		l.layout(root, input{vw, vh, none, none, false}, nil, 0, 0, false)
		root.x, root.y = root.margin[left], root.margin[top]
		return
	}
	l.edges(root, vw)
	w := l.borderWidth(root, vw, vh, vw, false)
	x := horizontalMargin(root, w, vw)
	keep := root.margin
	l.layout(root, input{vw, vh, w, none, false}, nil, 0, 0, false)
	root.margin = keep
	root.x, root.y = x, root.margin[top]
}

// place gives every box its position, and lays out the positioned ones, whose
// containing blocks are known by then.
func (l *layouter) place(root *box) {
	v := l.v
	view := &port{m: translate(-v.scrollX, -v.scrollY)}
	p := &placer{layouter: l, port: Rect{v.scrollX, v.scrollY, v.opts.Width, v.opts.Height}}
	icb := containing{r: Rect{0, 0, v.opts.Width, v.opts.Height}, port: view}
	fixed := containing{r: Rect{0, 0, v.opts.Width, v.opts.Height}, port: &port{m: identity}}
	p.box(root, 0, 0, view, icb, fixed, 0)
}

// box places b, whose parent's content is at origin (ox, oy) and is shown
// through at. It returns how far b reaches.
func (p *placer) box(b *box, ox, oy float64, at *port, abs, fixed containing, depth int) (float64, float64) {
	p.step(1)
	if depth > 3*MaxDepth {
		return 0, 0
	}
	if b.parent != nil && b.kind != kText && b.s.outOfFlow() {
		cb := abs
		if b.s.position == posFixed {
			cb = fixed
		}
		sx, sy := ox+b.staticX, oy+b.staticY
		area := cb.r
		if b.parent.kind == kGrid {
			if b.containing() == b.parent && b.parent.grid != nil {
				cb.r = b.parent.grid.containing(b, cb.r)
				area = cb.r
				sx, sy = area.X, area.Y
				if b.parent.s.rtl {
					sx = area.Right()
				}
			} else {
				area = b.parent.paddingBox()
			}
		}
		p.absolute(b, cb.r, sx, sy)
		if b.parent.kind == kGrid {
			o := b.s.offset
			if isAuto(o[left]) && isAuto(o[right]) {
				how := strings.TrimPrefix(gridAlign(b.parent, b, "justify"), "safe ")
				b.ax = area.X + gridOffset(b, how, area.W-b.w-b.margin.horizontal(), left, right, b.parent.s.rtl)
			}
			if isAuto(o[top]) && isAuto(o[bottom]) {
				how := strings.TrimPrefix(gridAlign(b.parent, b, "align"), "safe ")
				b.ay = area.Y + gridOffset(b, how, area.H-b.h-b.margin.vertical(), top, bottom, false)
			}
		}
		if b.parent.kind == kFlex {
			// The size is known now, and the position in the container
			// depends on it.
			// An axis with no inset is at the static position.
			x, y := staticOffset(b.parent, b, b.w+b.margin.horizontal(), b.h+b.margin.vertical())
			o := &b.s.offset
			if isAuto(o[left]) && isAuto(o[right]) {
				b.ax = sx + x + b.margin[left]
			}
			if isAuto(o[top]) && isAuto(o[bottom]) {
				b.ay = sy + y + b.margin[top]
			}
		}
		b.x, b.y = b.ax-ox, b.ay-oy
		at = cb.port
	} else {
		b.ax, b.ay = clamp(ox+b.x), clamp(oy+b.y)
		// Inline boxes and text get their offsets on their lines.
		if b.kind != kInline && b.kind != kText && b.kind != kBreak {
			b.ax, b.ay = clamp(b.ax+b.relX), clamp(b.ay+b.relY)
		}
	}
	text := b.kind == kText || b.kind == kBreak
	if b.s.position == posSticky && b.parent != nil {
		dx, dy := p.sticky(b)
		at = at.moved(translate(dx, dy))
	}
	transformed := false
	if !text && b.kind != kInline && b.s.transformed {
		if t, ok := transformOf(b.s, b.w, b.h); ok {
			transformed = true
			at = at.moved(translate(b.ax, b.ay).mul(t).mul(translate(-b.ax, -b.ay)))
		}
	}
	b.port = at

	inner := at
	view := p.port
	clips := !text && b.clipsContent()
	if clips {
		inner = &port{m: at.m, clip: at.clip.with(at.m.rect(b.paddingBox()), b)}
		if b.s.scrolls() && b.el != nil {
			sx, sy := p.v.ElementScroll(b.el)
			inner.m = at.m.mul(translate(-sx, -sy))
			pad := b.paddingBox()
			p.port = Rect{pad.X + sx, pad.Y + sy, pad.W, pad.H}
		}
	}
	if !text && b.s.c != nil && (b.s.position != posStatic || transformed || b.s.containsFixed()) {
		r := b.paddingBox()
		if b.kind == kInline {
			r.X, r.Y = ox+b.x+b.border[left], oy+b.y+b.border[top]
		}
		abs = containing{r, inner}
		if transformed || b.s.containsFixed() {
			fixed = abs
		}
	}
	cx, cy := ox, oy
	if b.ownsContent() {
		cx, cy = b.ax, b.ay+b.shift
	}
	right, bottomEdge := b.ax+b.w, b.ay+b.h
	cr, cbottom := b.ax, b.ay
	for _, k := range b.kids {
		r, btm := p.box(k, cx, cy, inner, abs, fixed, depth+1)
		if k.kind == kText || !k.s.outOfFlow() || k.s.position != posFixed {
			cr, cbottom = max(cr, r), max(cbottom, btm)
		}
	}
	p.port = view
	if !text {
		b.extentR, b.extentB = cr, cbottom
	}
	if clips {
		return right, bottomEdge
	}
	return max(right, cr), max(bottomEdge, cbottom)
}

// sticky returns the offset of a stickily positioned box for the current
// scroll position (CSS Position 3 §3.4).
func (p *placer) sticky(b *box) (dx, dy float64) {
	o := &b.s.offset
	cb := b.parent
	for cb.parent != nil && !cb.ownsContent() {
		cb = cb.parent
	}
	within := Rect{cb.ax + cb.border[left] + cb.padding[left], cb.ay + cb.border[top] + cb.padding[top],
		cb.w - cb.border.horizontal() - cb.padding.horizontal(), cb.h - cb.border.vertical() - cb.padding.vertical()}
	axis := func(pos, size, portPos, portSize, limitPos, limitSize float64, start, end length) float64 {
		d := 0.0
		if v, ok := start.resolve(portSize); ok {
			d = min(max(portPos+v-pos, 0), max(limitPos+limitSize-pos-size, 0))
		}
		if v, ok := end.resolve(portSize); ok && d == 0 {
			d = max(min(portPos+portSize-v-pos-size, 0), min(limitPos-pos, 0))
		}
		return d
	}
	dx = axis(b.ax, b.w, p.port.X, p.port.W, within.X, within.W, o[left], o[right])
	dy = axis(b.ay, b.h, p.port.Y, p.port.H, within.Y, within.H, o[top], o[bottom])
	return
}

// absolute lays out and places a box out of flow in the containing block cb,
// with its static position at (sx, sy) (CSS 2 §10.3.7 and §10.6.4).
func (p *placer) absolute(b *box, cb Rect, sx, sy float64) {
	l := p.layouter
	l.edges(b, cb.W)
	s := b.s
	lv, hasL := s.offset[left].resolve(cb.W)
	rv, hasR := s.offset[right].resolve(cb.W)
	tv, hasT := s.offset[top].resolve(cb.H)
	bv, hasB := s.offset[bottom].resolve(cb.H)
	rtl := b.parent.s.rtl

	room := cb.W - lv - rv
	if !hasL && !hasR {
		room = cb.X + cb.W - sx
		if rtl {
			room = sx - cb.X
		}
	}
	room = max(room, 0)
	stretch := b.kind != kReplaced && b.kind != kTable
	w := l.borderWidth(b, cb.W, cb.H, room, true)
	if stretch && hasL && hasR && isAuto(s.width) && !(s.ratio > 0 && !isAuto(s.height)) {
		pb := b.padding.horizontal() + b.border.horizontal()
		w = max(room-b.margin.horizontal(), pb)
		if v, ok := sized(s.maxW, cb.W, pb, s.borderBox); ok {
			w = min(w, v)
		}
		if v, ok := sized(s.minW, cb.W, pb, s.borderBox); ok {
			w = max(w, v)
		}
	}
	h := float64(none)
	if stretch && hasT && hasB && isAuto(s.height) && s.ratio == 0 {
		h = limitHeight(b, max(cb.H-tv-bv-b.margin.vertical(), 0), cb.H)
	}
	if b.kind == kBlock && s.writingMode != horizontalTB {
		// Its height is the inline size: fit it between the insets. Its width
		// comes from the contents unless both insets fix it.
		if isAuto(s.width) && !(hasL && hasR) {
			w = none
		}
		if h < 0 && isAuto(s.height) {
			free := cb.H - tv - bv
			if !hasT && !hasB {
				free = cb.Y + cb.H - sy
			}
			h = limitHeight(b, l.verticalFit(b, free-b.margin.vertical()), cb.H)
		}
	}
	keep := b.margin
	l.layout(b, input{cb.W, cb.H, w, h, false}, nil, 0, 0, false)
	b.margin = keep

	// Auto margins take what the insets and the size leave.
	share := func(start, end int, free float64, both bool) {
		a, z := isAuto(s.margin[start]), isAuto(s.margin[end])
		free -= b.margin[start] + b.margin[end]
		switch {
		case !both:
		case a && z:
			if free < 0 && start == left {
				if rtl {
					b.margin[start] = free
					return
				}
				b.margin[end] = free
				return
			}
			b.margin[start], b.margin[end] = free/2, free/2
		case a:
			b.margin[start] = free
		case z:
			b.margin[end] = free
		}
	}
	share(left, right, cb.W-lv-rv-b.w, hasL && hasR)
	share(top, bottom, cb.H-tv-bv-b.h, hasT && hasB)
	switch {
	case hasL && (!hasR || !rtl):
		b.ax = cb.X + lv + b.margin[left]
	case hasR:
		b.ax = cb.X + cb.W - rv - b.margin[right] - b.w
	case rtl:
		b.ax = sx - b.margin[right] - b.w
	default:
		b.ax = sx + b.margin[left]
	}
	switch {
	case hasT:
		b.ay = cb.Y + tv + b.margin[top]
	case hasB:
		b.ay = cb.Y + cb.H - bv - b.margin[bottom] - b.h
	default:
		b.ay = sy + b.margin[top]
	}
	b.ax, b.ay = clamp(b.ax), clamp(b.ay)
}

// transform returns the transform of a box w by h, around its origin, from
// the translate, rotate, scale and transform properties (CSS Transforms 2
// §5). Three dimensional functions keep their 2D part.
func transformOf(s *sty, w, h float64) (matrix, bool) {
	number := func(it property.Item, base float64) float64 {
		switch it.Kind {
		case property.Dimension, property.Number:
			return clamp(it.Num)
		case property.Percentage:
			return clamp(it.Num * base / 100)
		case property.MathValue:
			return lengthOf(property.Value{it}).or(base, 0)
		}
		return 0
	}
	factor := func(it property.Item) float64 {
		if it.Kind == property.Percentage {
			return clamp(it.Num / 100)
		}
		return number(it, 0)
	}
	rotation := func(deg float64) matrix {
		sin, cos := math.Sincos(math.Mod(deg, 360) * math.Pi / 180)
		// Right angles are exact.
		sin, cos = math.Round(sin*1e12)/1e12, math.Round(cos*1e12)/1e12
		return matrix{cos, sin, -sin, cos, 0, 0}
	}
	m := identity
	any := false
	list := func(name string) property.Value {
		v := s.value(name)
		if v.Keyword() == "none" {
			return nil
		}
		any = any || len(v) > 0
		return v
	}
	if v := list("translate"); len(v) > 0 {
		y := 0.0
		if len(v) > 1 {
			y = number(v[1], h)
		}
		m = m.mul(translate(number(v[0], w), y))
	}
	if v := list("rotate"); len(v) > 0 {
		m = m.mul(rotation(number(v[len(v)-1], 0)))
	}
	if v := list("scale"); len(v) > 0 {
		x := factor(v[0])
		y := x
		if len(v) > 1 {
			y = factor(v[1])
		}
		m = m.mul(matrix{a: x, d: y})
	}
	for i, fn := range list("transform") {
		if fn.Kind != property.Function || i > 64 {
			continue
		}
		var a []property.Item
		for _, it := range fn.Args {
			if it.Kind != property.Comma {
				a = append(a, it)
			}
		}
		at := func(i int) property.Item {
			if i < len(a) {
				return a[i]
			}
			return property.Item{Kind: property.Number}
		}
		t := identity
		switch strings.ToLower(fn.Str) {
		case "translate", "translate3d":
			t = translate(number(at(0), w), number(at(1), h))
		case "translatex":
			t = translate(number(at(0), w), 0)
		case "translatey":
			t = translate(0, number(at(0), h))
		case "scale", "scale3d":
			x := factor(at(0))
			y := x
			if len(a) > 1 {
				y = factor(at(1))
			}
			t = matrix{a: x, d: y}
		case "scalex":
			t = matrix{a: factor(at(0)), d: 1}
		case "scaley":
			t = matrix{a: 1, d: factor(at(0))}
		case "rotate", "rotatez":
			t = rotation(number(at(0), 0))
		case "skew", "skewx", "skewy":
			x, y := math.Tan(number(at(0), 0)*math.Pi/180), math.Tan(number(at(1), 0)*math.Pi/180)
			if strings.EqualFold(fn.Str, "skewx") {
				y = 0
			}
			if strings.EqualFold(fn.Str, "skewy") {
				x, y = 0, x
			}
			t = matrix{1, clamp(y), clamp(x), 1, 0, 0}
		case "matrix":
			t = matrix{factor(at(0)), factor(at(1)), factor(at(2)), factor(at(3)), factor(at(4)), factor(at(5))}
		case "matrix3d":
			t = matrix{factor(at(0)), factor(at(1)), factor(at(4)), factor(at(5)), factor(at(12)), factor(at(13))}
		}
		m = m.mul(t)
	}
	if !any {
		return identity, false
	}
	ox, oy := w/2, h/2
	if v := s.value("transform-origin"); len(v) >= 2 {
		ox, oy = number(v[0], w), number(v[1], h)
	}
	return translate(ox, oy).mul(m).mul(translate(-ox, -oy)), true
}
