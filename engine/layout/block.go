package layout

import "math"

type edges [4]float64

func (e edges) horizontal() float64 { return e[left] + e[right] }
func (e edges) vertical() float64   { return e[top] + e[bottom] }

// margins is a set of adjoining margins (CSS 2 §8.3.1).
type margins struct{ pos, neg float64 }

func margin(x float64) margins     { return margins{max(x, 0), min(x, 0)} }
func (m margins) value() float64   { return m.pos + m.neg }
func (m *margins) merge(n margins) { m.pos, m.neg = max(m.pos, n.pos), min(m.neg, n.neg) }

// geometry is what layout finds out about a box.
type geometry struct {
	margin, border, padding edges
	relX, relY              float64
	// baselines from the top of the border box.
	firstBase, lastBase float64
	hasBase             bool
	// static position of a box out of flow.
	staticX, staticY float64
	// bot is the margin set below the box.
	bot margins

	// collapsed holds the border widths of a table or cell with collapsed
	// borders.
	collapsed *edges
	// shift moves the content down, for vertical-align in a cell.
	shift float64

	topSet      margins
	topWidth    float64
	hasTop      bool
	topVertical bool
	// verticalFlow records the layout path actually used by this box, so
	// descendants of an unsupported formatting context use its fallback.
	verticalFlow bool
	vertical     verticalInput

	// results are those of earlier layouts, and done is the one that the boxes
	// inside are placed for.
	results       []result
	done          result
	isDone        bool
	intrinsic     [2]float64
	hasIntr       bool
	intrinsicBase float64
	items         *inlineContent
	grid          *gridLayout
	subgrid       *gridItem

	// extentR and extentB are how far the content of the box reaches.
	extentR, extentB float64
}

// result is what a layout found, and what it depended on.
type result struct {
	subgrid           *gridItem
	in                input
	vertical          verticalInput
	w, h, first, last float64
	hasBase           bool
	bot               margins
	// root is set when the box was a block formatting context. Otherwise reach
	// is how far above the content box a float could have mattered, and
	// floats are those that the content added, from the content box.
	root   bool
	reach  float64
	floats *floats
}

// maxResults is how many layouts are kept of a box.
const maxResults = 6

// input is what the parent gives a box.
type input struct {
	// cbW and cbH are the containing block. cbH is none when it depends on
	// the content.
	cbW, cbH float64
	// w and h are border box sizes set by the parent, or none.
	w, h float64
	// auto asks for the height the content makes, whatever height says.
	auto bool
}

type layouter struct {
	v *View
	work
	depth int
}

// formattingRoot reports whether the box starts a block formatting context,
// so that nothing outside changes how its content is laid out.
func formattingRoot(b *box) bool {
	switch b.kind {
	case kFlex, kGrid, kTable, kCell, kCaption, kReplaced:
		return true
	}
	p := b.parent
	return p == nil || p.kind == kFlex || p.kind == kGrid || b.s.float != noFloat || b.s.outOfFlow() || b.s.inline && b.kind == kBlock ||
		b.s.scrolls() || b.s.display == dFlowRoot || b.s.display == dGrid ||
		(b.s.writingMode == horizontalTB) != (p.s.writingMode == horizontalTB)
}

// edges resolves margins, borders and padding against the containing block
// width.
func (s *sty) edges(cbW float64) (margin, border, padding edges) {
	for i := range 4 {
		margin[i] = s.margin[i].or(max(cbW, 0), 0)
		padding[i] = max(s.padding[i].or(max(cbW, 0), 0), 0)
	}
	return margin, s.border, padding
}

// edges resolves margins, borders and padding against the containing block
// width. Auto margins are zero here.
func (l *layouter) edges(b *box, cbW float64) {
	if b.kind == kText || b.kind == kBreak {
		return
	}
	b.margin, b.border, b.padding = b.s.edges(cbW)
	switch {
	case b.kind == kCell:
		b.margin = edges{}
	case b.kind == kTable && b.collapsed != nil:
		// A collapsed table has no padding.
		b.padding = edges{}
	}
	if b.collapsed != nil {
		b.border = *b.collapsed
	}
	if b.noStart {
		i := left
		if b.s.rtl {
			i = right
		}
		b.margin[i], b.padding[i], b.border[i] = 0, 0, 0
	}
	if b.noEnd {
		i := right
		if b.s.rtl {
			i = left
		}
		b.margin[i], b.padding[i], b.border[i] = 0, 0, 0
	}
}

// sized turns a width or height into a border box size. pb is the padding and
// border on that axis.
func sized(n length, base, pb float64, borderBox bool) (float64, bool) {
	v, ok := n.resolve(base)
	if !ok {
		return 0, false
	}
	v = max(v, 0)
	if !borderBox {
		v += pb
	}
	return max(v, pb), true
}

// borderWidth is the used border box width of a box whose containing block is
// cbW wide, with avail room for its margin box. shrink asks for shrink-to-fit
// when the width is auto (CSS 2 §10.3, CSS Sizing 3 §3).
func (l *layouter) borderWidth(b *box, cbW, cbH, avail float64, shrink bool) float64 {
	if b.kind == kReplaced {
		w, _ := l.replacedSize(b, cbW, cbH)
		return w
	}
	if b.kind == kTable {
		return l.tableWidth(b, cbW, avail)
	}
	s := b.s
	pb := b.padding.horizontal() + b.border.horizontal()
	room := max(avail-b.margin.horizontal(), 0)
	intrinsic := func() (float64, float64) {
		if b.kind == kGrid && (s.minW.percent() || s.maxW.percent() || s.borderBox && (s.padding[left].percent() || s.padding[right].percent())) {
			return l.intrinsicAt(b, cbW)
		}
		return l.intrinsic(b)
	}
	fit := func(n length) float64 {
		lo, hi := intrinsic()
		available := room
		if n.fit != nil {
			if v, ok := sized(*n.fit, cbW, pb, s.borderBox); ok {
				available = v
			}
		}
		return min(max(lo+pb, available), hi+pb)
	}
	conv := func(n length) (float64, bool) {
		if v, ok := sized(n, cbW, pb, s.borderBox); ok {
			return v, true
		}
		switch n.kind {
		case lMinContent:
			lo, _ := intrinsic()
			return lo + pb, true
		case lMaxContent:
			_, hi := intrinsic()
			return hi + pb, true
		case lFitContent:
			return fit(n), true
		case lStretch:
			return max(room, pb), cbW >= 0
		}
		return 0, false
	}
	w, ok := conv(s.width)
	if !ok {
		switch h, definite := l.definiteHeight(b, cbH); {
		case s.ratio > 0 && definite:
			w = l.fromRatio(b, h, true)
		case shrink:
			w = fit(s.width)
		default:
			w = room
		}
	}
	if v, ok := conv(s.maxW); ok {
		w = min(w, v)
	}
	if v, ok := conv(s.minW); ok {
		w = max(w, v)
	} else if s.ratio > 0 && s.width.kind == lAuto && !s.scrolls() {
		lo, _ := intrinsic()
		w = max(w, lo+pb)
	}
	// CSS Sizing 4 §5.2 transfers constraints from the ratio-determining
	// axis to the dependent axis. Only an automatic or intrinsic width can
	// be affected; a definite width determines the ratio instead.
	autoWidth := s.width.kind == lAuto || s.width.kind == lMinContent || s.width.kind == lMaxContent || s.width.kind == lFitContent
	if s.ratio > 0 && autoWidth {
		transferredMin, hasTransferredMin := 0.0, false
		transferredMax, hasTransferredMax := 0.0, false
		if h, ok := sized(s.minH, cbH, b.padding.vertical()+b.border.vertical(), s.borderBox); ok {
			transferredMin, hasTransferredMin = l.fromRatio(b, h, true), true
			if maxW, definite := conv(s.maxW); definite {
				transferredMin = min(transferredMin, maxW)
			}
		}
		if h, ok := sized(s.maxH, cbH, b.padding.vertical()+b.border.vertical(), s.borderBox); ok {
			transferredMax, hasTransferredMax = l.fromRatio(b, h, true), true
			if minW, definite := conv(s.minW); definite {
				transferredMax = max(transferredMax, minW)
			}
		}
		if hasTransferredMax {
			w = min(w, transferredMax)
		}
		if hasTransferredMin {
			w = max(w, transferredMin)
		}
	}
	return max(w, pb)
}

// fromRatio gives one border box axis from the other through aspect-ratio
// (CSS Sizing 4 §5).
func (l *layouter) fromRatio(b *box, other float64, toWidth bool) float64 {
	hp := b.padding.horizontal() + b.border.horizontal()
	vp := b.padding.vertical() + b.border.vertical()
	if !b.s.borderBox || b.s.ratioAuto {
		if toWidth {
			return clamp(max(other-vp, 0)*b.s.ratio + hp)
		}
		return clamp(max(other-hp, 0)/b.s.ratio + vp)
	}
	if toWidth {
		return clamp(max(other*b.s.ratio, hp))
	}
	return clamp(max(other/b.s.ratio, vp))
}

// limitHeight applies min-height and max-height to a border box height.
func limitHeight(b *box, h, cbH float64) float64 {
	pb := b.padding.vertical() + b.border.vertical()
	bound := func(n length) (float64, bool) {
		if v, ok := sized(n, cbH, pb, b.s.borderBox); ok {
			return v, true
		}
		if n.kind == lStretch && cbH >= 0 {
			return max(cbH-b.margin.vertical(), pb), true
		}
		return 0, false
	}
	if v, ok := bound(b.s.maxH); ok {
		h = min(h, v)
	}
	if v, ok := bound(b.s.minH); ok {
		h = max(h, v)
	}
	return max(h, pb)
}

// definiteHeight is the border box height that does not depend on the content.
func (l *layouter) definiteHeight(b *box, cbH float64) (float64, bool) {
	pb := b.padding.vertical() + b.border.vertical()
	h, ok := sized(b.s.height, cbH, pb, b.s.borderBox)
	if !ok && b.s.height.kind == lStretch && cbH >= 0 {
		h, ok = max(cbH-b.margin.vertical(), pb), true
	}
	if !ok {
		return 0, false
	}
	h = limitHeight(b, h, cbH)
	if b.kind == kReplaced {
		_, naturalH := l.natural(b)
		if contentKeyword(b.s.minH) {
			h = max(h, naturalH+pb)
		}
		if contentKeyword(b.s.maxH) {
			h = min(h, naturalH+pb)
		}
	}
	return h, true
}

// layout sizes a box and places what is in it. fc, ox and oy are the floats of
// the enclosing formatting context and the position of the box's content box
// in it; a formatting root makes its own. With measure set only the size of
// the box is wanted.
func (l *layouter) layout(b *box, in input, fc *floats, ox, oy float64, measure bool) {
	vertical := b.kind == kBlock && b.s.writingMode != horizontalTB &&
		(b.parent == nil || b.parent.kind == kBlock || b.parent.s.writingMode == horizontalTB)
	if b.verticalFlow != vertical && (b.isDone || len(b.results) != 0) {
		b.reset()
	}
	b.vertical = verticalInput{}
	b.verticalFlow = vertical
	if vertical {
		l.layoutVerticalBlock(b, in, measure)
		return
	}
	root := formattingRoot(b)
	if root {
		fc, ox, oy = newFloats(), 0, 0
	}
	above := fc.limit()
	if r := b.result(in, root, measure); r != nil && above <= oy-r.reach {
		b.w, b.h, b.firstBase, b.lastBase, b.hasBase, b.bot = r.w, r.h, r.first, r.last, r.hasBase, r.bot
		l.edges(b, in.cbW)
		l.relative(b, in.cbW, in.cbH)
		fc.replay(r, ox, oy)
		return
	}
	l.step(1)
	l.depth++
	defer func() { l.depth-- }()
	if l.depth > 2*MaxDepth {
		return
	}
	asked := fc.asked
	fc.asked = math.Inf(1)
	before := [2]int{len(fc.side[0]), len(fc.side[1])}
	l.edges(b, in.cbW)
	b.isDone, b.hasBase = false, false
	b.bot = margin(b.margin[bottom])
	pbw := b.padding.horizontal() + b.border.horizontal()
	pbh := b.padding.vertical() + b.border.vertical()

	b.w = in.w
	if in.w < 0 {
		b.w = l.borderWidth(b, in.cbW, in.cbH, max(in.cbW, 0), false)
	}
	h, definite := in.h, in.h >= 0
	if !definite && !in.auto {
		h, definite = l.definiteHeight(b, in.cbH)
		if !definite && b.s.ratio > 0 && b.kind != kReplaced {
			h, definite = l.fromRatio(b, b.w, false), true
			// Content that does not fit makes the box taller.
			if s := b.s; s.minH.kind == lAuto && !s.scrolls() && (b.kind == kBlock || b.parent != nil && b.parent.kind == kGrid) {
				inner := l.content(b, max(b.w-pbw, 0), none, newFloats(), 0, 0, true)
				h = max(h, inner+pbh)
			}
			h = limitHeight(b, h, in.cbH)
		}
	}
	inner := float64(none)
	if definite {
		inner = max(h-pbh, 0)
	}
	cw := max(b.w-pbw, 0)
	var content float64
	switch b.kind {
	case kReplaced:
		if !definite {
			if in.w >= 0 {
				h = l.replacedHeight(b, b.w, in.cbW, in.cbH)
			} else {
				_, h = l.replacedSize(b, in.cbW, in.cbH)
			}
			definite = true
		}
		b.w = max(b.w, pbw)
	case kGrid:
		content = l.gridLayout(b, cw, inner, in.cbH, measure)
	case kTable:
		content = l.table(b, in, measure)
		h, definite = content, true
	default:
		content = l.content(b, cw, inner, fc, ox, oy, measure)
	}
	if !definite {
		if root {
			content = max(content, fc.bottom())
		}
		h = content + pbh
		if b.s.sizeContained {
			h = l.containedSize(b, "contain-intrinsic-height") + pbh
		}
		if !in.auto {
			h = limitHeight(b, h, in.cbH)
		}
	}
	// min-content and the like on the block axis are the content's height.
	if definite && in.h < 0 && !in.auto && b.kind == kBlock {
		if contentKeyword(b.s.minH) {
			h = max(h, content+pbh)
		}
		if contentKeyword(b.s.maxH) {
			h = min(h, content+pbh)
		}
	}
	b.h = clamp(max(h, 0))
	l.relative(b, in.cbW, in.cbH)
	if root || above <= fc.asked {
		r := result{subgrid: b.subgrid, in: in, w: b.w, h: b.h, first: b.firstBase, last: b.lastBase, hasBase: b.hasBase, bot: b.bot, root: root}
		if !root {
			r.reach, r.floats = oy-fc.asked, fc.since(before, ox, oy)
		}
		if measure {
			if len(b.results) >= maxResults {
				b.results = b.results[:0]
			}
			b.results = append(b.results, r)
		} else {
			b.done, b.isDone = r, true
		}
	}
	fc.asked = min(fc.asked, asked)
}

// result finds an earlier layout with the same input.
func (b *box) result(in input, root, measure bool) *result {
	if b.isDone && b.done.in == in && b.done.vertical == b.vertical && b.done.root == root && b.done.subgrid == b.subgrid {
		return &b.done
	}
	if measure {
		for i := range b.results {
			if r := &b.results[i]; r.in == in && r.vertical == b.vertical && r.root == root && sameSubgrid(r.subgrid, b.subgrid) {
				return r
			}
		}
	}
	return nil
}

// content lays out what a block container or flex container holds, in a
// content box cw wide, and returns the content height.
func (l *layouter) content(b *box, cw, ch float64, fc *floats, ox, oy float64, measure bool) float64 {
	switch {
	case b.kind == kGrid:
		return l.gridLayout(b, cw, ch, none, measure)
	case b.kind == kFlex:
		return l.flex(b, cw, ch, measure)
	case b.ifc:
		return l.inline(b, cw, ch, fc, ox, oy, measure, false)
	}
	return l.blockFlow(b, cw, ch, fc, ox, oy, measure)
}

// relative finds the offset of a relatively positioned box (CSS 2 §9.4.3).
func (l *layouter) relative(b *box, cbW, cbH float64) {
	b.relX, b.relY = 0, 0
	if b.s.position != posRelative {
		return
	}
	o := &b.s.offset
	lv, lok := o[left].resolve(cbW)
	rv, rok := o[right].resolve(cbW)
	switch {
	case lok && (!rok || b.parent == nil || !b.parent.s.rtl):
		b.relX = lv
	case rok:
		b.relX = -rv
	}
	if v, ok := o[top].resolve(cbH); ok {
		b.relY = v
	} else if v, ok := o[bottom].resolve(cbH); ok {
		b.relY = -v
	}
}

func (l *layouter) topOpen(b *box) bool { return topOpen(b, b.border[top]+b.padding[top]) }

func topOpen(b *box, edge float64) bool {
	return b.kind == kBlock && !b.ifc && !formattingRoot(b) && edge == 0
}

func zeroHeight(n length) bool {
	v, ok := n.resolve(none)
	return n.kind == lAuto || ok && v == 0
}

func (l *layouter) bottomOpen(b *box) bool {
	return b.kind == kBlock && !b.ifc && !formattingRoot(b) && b.border[bottom] == 0 && b.padding[bottom] == 0 &&
		b.s.height.kind == lAuto && zeroHeight(b.s.minH)
}

// empty reports whether a block's margins adjoin, so that others collapse
// through it.
func (l *layouter) empty(b *box) bool {
	return l.emptyWith(b, b.border.vertical()+b.padding.vertical())
}

func (l *layouter) emptyWith(b *box, edge float64) bool {
	if b.kind != kBlock || formattingRoot(b) || b.marker || edge != 0 ||
		!zeroHeight(b.s.height) || !zeroHeight(b.s.minH) {
		return false
	}
	for _, k := range b.kids {
		l.step(1)
		switch {
		case !k.inFlow() || k.blank():
		case b.ifc:
			return false
		default:
			_, border, padding := k.s.edges(0)
			if !l.emptyWith(k, border.vertical()+padding.vertical()) {
				return false
			}
		}
	}
	return true
}

// topMargin is the set of margins above a box: its own and those of the first
// children that adjoin it. It is found before the box is laid out, so that
// floats inside start at the right height.
//
// It leaves the boxes as they are, since those inside can be in place already.
func (l *layouter) topMargin(b *box, cbW float64) margins {
	if b.hasTop && !b.topVertical && b.topWidth == cbW {
		return b.topSet
	}
	own, border, padding := b.s.edges(cbW)
	m := margin(own[top])
	if topOpen(b, border[top]+padding[top]) {
		cw := cbW - own.horizontal() - padding.horizontal() - border.horizontal()
		if v, ok := b.s.width.resolve(cbW); ok {
			cw = v
		}
		cw = max(cw, 0)
		for _, k := range b.kids {
			l.step(1)
			if !k.inFlow() {
				continue
			}
			if k.s.clear != 0 {
				break
			}
			m.merge(l.topMargin(k, cw))
			km, border, padding := k.s.edges(cw)
			if !l.emptyWith(k, border.vertical()+padding.vertical()) {
				break
			}
			m.merge(margin(km[bottom]))
		}
	}
	b.topSet, b.topWidth, b.hasTop, b.topVertical = m, cbW, true, false
	return m
}

// horizontalMargin finds the left margin of a block in flow that is w wide in
// room for its margin box (CSS 2 §10.3.3).
func horizontalMargin(b *box, w, room float64) float64 {
	free := room - w - b.margin.horizontal()
	autoL, autoR := isAuto(b.s.margin[left]), isAuto(b.s.margin[right])
	switch {
	case autoL && autoR:
		b.margin[left] = max(free/2, 0)
		b.margin[right] = free - b.margin[left]
	case autoL:
		b.margin[left] = max(free, 0)
	case autoR:
		b.margin[right] = max(free, 0)
	case b.parent != nil && b.parent.s.textAlign == "-webkit-center":
		b.margin[left] += max(free/2, 0)
	case b.parent != nil && (b.parent.s.textAlign == "-webkit-right" || b.parent.s.rtl && b.parent.s.textAlign != "-webkit-left"):
		b.margin[left] += free
	}
	return b.margin[left]
}

func isAuto(n length) bool { return n.kind == lAuto }

// blockFlow stacks block boxes (CSS 2 §9.4.1).
func (l *layouter) blockFlow(b *box, cw, ch float64, fc *floats, ox, oy float64, measure bool) float64 {
	x0, y0 := b.border[left]+b.padding[left], b.border[top]+b.padding[top]
	y := 0.0
	var m margins
	atTop := l.topOpen(b)
	for _, c := range b.kids {
		l.step(1)
		at := y
		if !atTop {
			at += m.value()
		}
		if c.s.outOfFlow() {
			c.staticX, c.staticY = x0, y0+at
			if b.s.rtl {
				c.staticX = x0 + cw
			}
			continue
		}
		if c.s.float != noFloat {
			l.edges(c, cw)
			fx, fy := l.float(c, cw, ch, fc, ox, oy, at, ox, ox+cw, measure)
			c.x, c.y = x0+fx-ox, y0+fy-oy
			continue
		}
		l.edges(c, cw)
		above := l.topMargin(c, cw)
		pos := y
		if !atTop {
			sum := m
			sum.merge(above)
			pos += sum.value()
		}
		cleared := false
		if c.s.clear != 0 {
			fc.ask(oy + pos)
			if v := fc.clearance(c.s.clear) - oy; v > pos {
				pos, atTop, cleared = v, false, true
			}
		}
		lo, hi := 0.0, cw
		root := formattingRoot(c)
		if root {
			fc.ask(oy + pos)
		}
		if root && !fc.empty() {
			// A formatting root goes beside floats or below them.
			need := 0.0
			if isAuto(c.s.width) && c.kind != kReplaced {
				lw, hw := l.intrinsic(c)
				need = lw + c.padding.horizontal() + c.border.horizontal()
				if c.kind == kTable {
					need = min(need, hw)
				}
			} else {
				need = l.borderWidth(c, cw, ch, cw, false)
			}
			var a, z float64
			pos, a, z = fc.fit(&l.work, oy+pos, need+max(c.margin[left], 0)+max(c.margin[right], 0), 1, ox, ox+cw)
			pos = pos - oy
			if a != ox || z != ox+cw {
				lo, hi = a-ox, z-ox
			}
		}
		room := max(hi-lo, 0)
		orthogonal := c.kind == kBlock && c.s.writingMode != horizontalTB
		w := float64(none)
		if !orthogonal {
			w = l.borderWidth(c, cw, ch, room, false)
		}
		mx := 0.0
		if orthogonal {
			l.layout(c, input{cw, ch, w, none, false}, fc, ox+lo+c.border[left]+c.padding[left], oy+pos+c.border[top]+c.padding[top], measure)
			w = c.w
			mx = horizontalMargin(c, w, room)
		} else {
			mx = horizontalMargin(c, w, room)
			keep := c.margin
			l.layout(c, input{cw, ch, w, none, false}, fc, ox+lo+mx+c.border[left]+c.padding[left], oy+pos+c.border[top]+c.padding[top], measure)
			c.margin = keep
		}
		c.x, c.y = x0+lo+mx, y0+pos
		if !cleared && c.h == 0 && l.empty(c) {
			m.merge(above)
			m.merge(c.bot)
			if atTop {
				c.y = y0 + y
			}
			continue
		}
		if c.hasBase {
			if !b.hasBase {
				b.firstBase, b.hasBase = c.y+c.firstBase, true
			}
			b.lastBase = c.y + c.lastBase
		}
		y = pos + c.h
		m, atTop = c.bot, false
	}
	switch {
	case atTop:
	case l.bottomOpen(b):
		b.bot.merge(m)
	default:
		y += m.value()
	}
	return clamp(max(y, 0))
}

// float lays out a floating box and adds it to the floats, at or below at. lo
// and hi bound its containing block in the formatting context. It returns the
// position of the border box there.
func (l *layouter) float(c *box, cw, ch float64, fc *floats, ox, oy, at, lo, hi float64, measure bool) (float64, float64) {
	w := l.borderWidth(c, cw, ch, cw, true)
	l.layout(c, input{cw, ch, w, none, false}, nil, 0, 0, measure)
	if c.s.clear != 0 {
		fc.ask(oy + at)
		at = max(at, fc.clearance(c.s.clear)-oy)
	}
	mw, mh := c.w+c.margin.horizontal(), c.h+c.margin.vertical()
	x, y := fc.place(&l.work, c.s.float, oy+at, mw, mh, lo, hi)
	if math.IsInf(x, 0) || math.IsNaN(x) {
		x = lo
	}
	return x + c.margin[left], y + c.margin[top]
}
