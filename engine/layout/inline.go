package layout

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// placed is an item on a line.
type placed struct {
	i    int // index in the items
	x, w float64
}

// span is the vertical extent of a box on a line, around its own baseline.
type span struct {
	// rel is the baseline below the baseline of its group.
	rel float64
	// asc and desc are the content area, up and down the part of the line
	// height (CSS 2 §10.8).
	asc, desc, up, down float64
	// group is 0 for the line's baseline, or a subtree aligned to the top or
	// bottom of the line.
	group int
}

type group struct {
	min, max float64
	bottom   bool
}

// openBox is an inline box that has started and not ended.
type openBox struct {
	b    *box
	span span
}

type lineBuilder struct {
	l        *layouter
	block    *box
	vertical bool
	strut    span
	stack    []openBox
	groups   []group
}

func (lb *lineBuilder) fontSpan(s *sty) span {
	m := lb.l.v.opts.Measurer.Metrics(s.font)
	lh := s.lineHeight
	if lh < 0 {
		lh = m.Ascent + m.Descent + m.LineGap
	}
	half := (lh - m.Ascent - m.Descent) / 2
	return span{asc: m.Ascent, desc: m.Descent, up: m.Ascent + half, down: m.Descent + half}
}

// align places a box on the line against its parent by vertical-align.
func (lb *lineBuilder) align(x span, s *sty, parent openBox) span {
	p := parent.b.s
	x.group, x.rel = parent.span.group, parent.span.rel
	switch s.valign {
	case "sub":
		x.rel += p.font.Size/5 + 1
	case "super":
		x.rel -= p.font.Size/3 + 1
	case "length":
		lh := s.lineHeight
		if lh < 0 {
			lh = x.up + x.down
		}
		x.rel -= s.valignLen.or(lh, 0)
	case "middle":
		xh := lb.l.v.opts.Measurer.Metrics(p.font).XHeight
		x.rel += -xh/2 - (x.down-x.up)/2
	case "text-top":
		x.rel += -parent.span.asc + x.up
	case "text-bottom":
		x.rel += parent.span.desc - x.down
	case "top", "bottom":
		lb.groups = append(lb.groups, group{math.Inf(1), math.Inf(-1), s.valign == "bottom"})
		x.group, x.rel = len(lb.groups)-1, 0
	}
	x.rel = clamp(x.rel)
	return x
}

func (lb *lineBuilder) grow(x span) {
	g := &lb.groups[x.group]
	g.min, g.max = min(g.min, x.rel-x.up), max(g.max, x.rel+x.down)
}

func (lb *lineBuilder) parent() openBox {
	if n := len(lb.stack); n > 0 {
		return lb.stack[n-1]
	}
	return openBox{lb.block, lb.strut}
}

func (lb *lineBuilder) push(b *box) {
	x := lb.align(lb.fontSpan(b.s), b.s, lb.parent())
	lb.stack = append(lb.stack, openBox{b, x})
}

// inlineEdge is the physical side of an inline box's edge in line order.
func inlineEdge(it *item, vertical bool) int {
	s, end := left, right
	if vertical {
		s, end = it.b.s.inlineSides()
	}
	if (it.kind == iClose) != (it.level&1 == 1) {
		s = end
	}
	return s
}

func edgeWidth(it *item, vertical bool) float64 {
	s := inlineEdge(it, vertical)
	return it.b.margin[s] + it.b.border[s] + it.b.padding[s]
}

func inlineAdvance(b *box, vertical bool) float64 {
	if vertical {
		return b.h + b.margin.vertical()
	}
	return b.w + b.margin.horizontal()
}

// inline lays out the inline content of a block container in lines (CSS 2
// §9.4.2, CSS Text 3 §5) and returns its height.
func (l *layouter) inline(b *box, cw, ch float64, fc *floats, ox, oy float64, measure, vertical bool) float64 {
	all := l.items(b)
	items := all.items
	shared := true // items are those of the box
	if vertical {
		all = &inlineContent{slices.Clone(items), all.bidi}
		items, shared = all.items, false
		for i := range items {
			if items[i].kind == iText {
				l.measureVerticalText(&items[i])
			}
		}
	}
	x0, y0 := b.border[left]+b.padding[left], b.border[top]+b.padding[top]
	if vertical {
		i, _ := b.s.inlineSides()
		j, _ := b.s.blockSides()
		x0, y0 = b.border[i]+b.padding[i], b.border[j]+b.padding[j]
	}

	// Inline boxes and atomic boxes are sized first.
	for i := range items {
		l.step(1)
		switch it := &items[i]; it.kind {
		case iOpen:
			l.edges(it.b, cw)
			it.b.frags = it.b.frags[:0]
		case iText:
			it.b.frags = it.b.frags[:0]
			it.b.textRuns = it.b.textRuns[:0]
		case iBreak:
			it.b.frags = it.b.frags[:0]
		case iAtomic:
			l.edges(it.b, cw)
			if vertical {
				l.layout(it.b, input{cw, cw, none, none, false}, nil, 0, 0, measure)
			} else {
				w := l.borderWidth(it.b, cw, ch, cw, true)
				l.layout(it.b, input{cw, ch, w, none, false}, nil, 0, 0, measure)
			}
		case iFloat:
			if vertical {
				available := ch
				if available < 0 {
					available = l.v.opts.Width
				}
				l.edges(it.b, available)
				w := l.borderWidth(it.b, available, cw, available, true)
				l.layout(it.b, input{available, cw, w, none, false}, nil, 0, 0, measure)
				it.kind = iAtomic
			}
		}
	}
	// A block's own list marker holds a line.
	needLine := b.marker || b.parent != nil && b.el == nil && b.parent.marker && b.parent.kids[0] == b

	lb := &lineBuilder{l: l, block: b, vertical: vertical}
	lb.strut = lb.fontSpan(b.s)
	quirks := l.v.quirks

	y := 0.0
	var line []placed
	var deferred []*box
	indent := b.s.indent.or(cw, 0)
	lines := 0
	for i := 0; i < len(items) || len(deferred) > 0; {
		for _, f := range deferred {
			fx, fy := l.float(f, cw, ch, fc, ox, oy, y, ox, ox+cw, measure)
			f.x, f.y = x0+fx-ox, y0+fy-oy
		}
		deferred = deferred[:0]
		if i >= len(items) {
			break
		}
		height := lb.strut.up + lb.strut.down
		lo, hi := 0.0, cw
		bounds := func() {
			if fc.ask(oy + y); !fc.empty() {
				a, z, _ := fc.between(&l.work, oy+y, height, ox, ox+cw)
				lo, hi = a-ox, z-ox
			}
		}
		bounds()
		line = line[:0]
		x, trail := 0.0, 0.0
		if lines == 0 {
			x = indent
		}
		used, forced := false, false
		for i < len(items) && !forced {
			it := &items[i]
			if it.kind == iFloat {
				l.edges(it.b, cw)
				w := l.borderWidth(it.b, cw, ch, cw, true) + it.b.margin.horizontal()
				if len(deferred) == 0 && (!used || x-trail+w <= hi-lo+0.01) {
					fx, fy := l.float(it.b, cw, ch, fc, ox, oy, y, ox, ox+cw, measure)
					it.b.x, it.b.y = x0+fx-ox, y0+fy-oy
					bounds()
				} else {
					deferred = append(deferred, it.b)
				}
				i++
				continue
			}
			// Take everything up to the next place to break.
			j := i
			uw, ut := 0.0, trail
			content, anywhere := false, false
			pos := x
			for j < len(items) && items[j].kind != iFloat {
				u := &items[j]
				w := 0.0
				switch u.kind {
				case iText:
					w = u.w
					if u.space > 0 && strings.TrimRight(u.text, " ") == "" {
						ut += u.space
					} else {
						ut = u.space
					}
					content = content || u.text != ""
					anywhere = anywhere || u.b.s.anywhere && !u.b.s.noWrap
				case iAtomic:
					w, ut, content = inlineAdvance(u.b, vertical), 0, true
				case iTab:
					stop := u.b.s.tabSize
					if !u.b.s.tabPx {
						space := l.v.opts.Measurer.Advance(" ", u.b.s.font)
						if vertical {
							space = l.verticalAdvance(" ", u.b.s)
						}
						stop *= space
					}
					if stop > 0 {
						w = stop - math.Mod(pos, stop)
					}
					u.w, ut, content = w, 0, true
				case iOpen, iClose:
					w = edgeWidth(u, vertical)
					if w != 0 {
						ut = 0
					}
				}
				uw += w
				pos += w
				j++
				l.step(1)
				if u.kind == iBreak {
					break
				}
				if u.after {
					for j < len(items) && (items[j].kind == iClose || items[j].kind == iOut) {
						if items[j].kind == iClose {
							w := edgeWidth(&items[j], vertical)
							uw += w
							pos += w
						}
						j++
					}
					break
				}
			}
			isBreak := j > i && items[j-1].kind == iBreak
			if content && x+uw-ut > hi-lo+0.01 {
				if used {
					break
				}
				// Nothing fits beside the floats: go below them.
				if !fc.empty() {
					if _, _, next := fc.between(&l.work, oy+y, height, ox, ox+cw); !math.IsInf(next, 1) && (lo > 0 || hi < cw) {
						y = next - oy
						bounds()
						continue
					}
				}
				if anywhere {
					if shared {
						// Another width may not need the cuts.
						all, shared = &inlineContent{slices.Clone(items), all.bidi}, false
					}
					if l.splitGraphemes(all, i, j, vertical) {
						items = all.items
						continue
					}
				}
			}
			for k := i; k < j; k++ {
				u := &items[k]
				w := 0.0
				switch u.kind {
				case iText, iTab:
					w = u.w
					used = used || u.text != ""
				case iAtomic:
					w, used = inlineAdvance(u.b, vertical), true
				case iOpen, iClose:
					w = edgeWidth(u, vertical)
					used = used || w != 0
				case iBreak:
					used = true
				}
				line = append(line, placed{k, x, w})
				x += w
			}
			trail = ut
			i = j
			forced = isBreak
		}
		last := i >= len(items)
		if h, ok := l.finishLine(lb, items, line, lineInfo{
			x: x0 + lo, y: y0 + y, width: hi - lo, used: x - trail, trail: trail,
			indent: map[bool]float64{true: indent}[lines == 0], last: last || forced,
			phantom: !used && !(needLine && lines == 0), quirks: quirks, rtl: all.bidi,
		}); ok {
			y = min(y+h, limit)
			lines++
		}
	}
	if needLine && lines == 0 {
		y += lb.strut.up + lb.strut.down
	}
	if !vertical {
		l.inlineBounds(b, items)
	}
	return y
}

// splitGraphemes cuts the text items from i to j into single graphemes, for
// overflow-wrap: anywhere. It reports whether there was anything to cut.
func (l *layouter) splitGraphemes(c *inlineContent, i, j int, vertical bool) bool {
	var out []item
	changed := false
	for _, it := range c.items[i:j] {
		if it.kind != iText || !it.b.s.anywhere || it.b.s.noWrap || utf8.RuneCountInString(it.text) < 2 {
			out = append(out, it)
			continue
		}
		start := len(out)
		for g := graphemes.FromString(it.text); g.Next(); {
			x := it
			x.text, x.after = g.Value(), true
			if vertical {
				l.measureVerticalText(&x)
			} else {
				l.measureText(&x)
			}
			out = append(out, x)
		}
		if len(out) > start {
			out[len(out)-1].after = it.after
			changed = changed || len(out)-start > 1
		}
	}
	if changed {
		l.step(len(c.items) / 64)
		c.items = slices.Replace(c.items, i, j, out...)
	}
	return changed
}

type lineInfo struct {
	x, y, width, used, trail, indent float64
	last, phantom, quirks, rtl       bool
}

// finishLine positions one line. It returns its height, and whether the line
// exists: one with nothing to show takes no room.
func (l *layouter) finishLine(lb *lineBuilder, items []item, line []placed, in lineInfo) (float64, bool) {
	b := lb.block
	vertical := lb.vertical
	lb.groups = append(lb.groups[:0], group{math.Inf(1), math.Inf(-1), false})
	// Boxes still open from the line before take their place again.
	open := lb.stack
	lb.stack = lb.stack[:0:0]
	for _, o := range open {
		lb.push(o.b)
	}

	// Vertical metrics: find the extent of every box on the line.
	spans := make([]span, len(line))
	strut := !in.quirks
	for k := range line {
		it := &items[line[k].i]
		switch it.kind {
		case iText, iTab, iBreak:
			strut = strut || it.kind != iText || strings.Trim(it.text, " ") != ""
		}
	}
	if strut && !in.phantom {
		lb.grow(lb.strut)
	}
	continued := slices.Clone(lb.stack)
	for _, o := range lb.stack {
		if !in.quirks {
			lb.grow(o.span)
		}
	}
	for k := range line {
		it := &items[line[k].i]
		switch it.kind {
		case iOpen:
			lb.push(it.b)
			o := lb.parent()
			spans[k] = o.span
			if !in.quirks || it.b.border != (edges{}) || it.b.padding != (edges{}) {
				lb.grow(o.span)
			}
		case iClose:
			spans[k] = lb.parent().span
			if n := len(lb.stack); n > 0 {
				lb.stack = lb.stack[:n-1]
			}
		case iText, iTab, iBreak:
			o := lb.parent()
			spans[k] = o.span
			lb.grow(o.span)
		case iAtomic:
			a := it.b
			mh := a.h + a.margin.vertical()
			if vertical {
				mh = a.w + a.margin.horizontal()
			}
			base := mh
			if !vertical && a.hasBase && a.kind != kReplaced {
				switch {
				case a.kind == kBlock && a.s.scrolls():
				case a.kind == kBlock:
					base = a.margin[top] + a.lastBase
				default:
					base = a.margin[top] + a.firstBase
				}
			}
			x := span{asc: base, desc: mh - base, up: base, down: mh - base}
			spans[k] = lb.align(x, a.s, lb.parent())
			lb.grow(spans[k])
		}
	}

	height, baseline := 0.0, 0.0
	if g := lb.groups[0]; g.max >= g.min {
		height, baseline = g.max-g.min, -g.min
	}
	root := height
	for _, g := range lb.groups[1:] {
		if g.max >= g.min {
			height = max(height, g.max-g.min)
			if g.bottom && g.max-g.min > root {
				baseline = max(baseline, -lb.groups[0].min+g.max-g.min-root)
			}
		}
	}
	if in.phantom {
		height, baseline = 0, 0
	}

	// Horizontal positions: order, then alignment.
	if in.rtl {
		reorder(items, line)
	}
	free := in.width - in.used
	align := b.s.textAlign
	if in.last {
		switch {
		case b.s.alignLast != "" && b.s.alignLast != "auto":
			align = b.s.alignLast
		case align == "justify":
			align = "start"
		case align == "justify-all":
			align = "justify"
		}
	}
	switch align {
	case "start", "":
		align = "left"
		if b.s.rtl {
			align = "right"
		}
	case "end":
		align = "right"
		if b.s.rtl {
			align = "left"
		}
	}
	shift, gap := 0.0, 0.0
	switch strings.TrimPrefix(align, "-webkit-") {
	case "right":
		shift = free
		if b.s.rtl {
			shift += in.trail
		}
	case "center":
		shift = free / 2
	case "justify", "justify-all":
		n := 0
		for k := range line {
			if it := &items[line[k].i]; it.kind == iText && strings.HasSuffix(it.text, " ") && k < len(line)-1 {
				n++
			}
		}
		if n > 0 && free > 0 {
			gap = free / float64(n)
		}
	}
	if free < 0 && !b.s.rtl {
		shift, gap = 0, 0
	}
	if b.s.rtl && !in.phantom {
		shift -= in.indent
	}

	// Rectangles. The extent of an inline box on the line is that of
	// everything in it, in whatever order.
	type extent struct{ min, max float64 }
	empty := extent{math.Inf(1), math.Inf(-1)}
	var extents []extent
	lb.stack = continued
	for range lb.stack {
		extents = append(extents, empty)
	}
	add := func(a, z float64) {
		if n := len(extents); n > 0 {
			extents[n-1].min, extents[n-1].max = min(extents[n-1].min, a), max(extents[n-1].max, z)
		}
	}
	baselineOf := func(x span) float64 {
		if x.group == 0 {
			return in.y + baseline + x.rel
		}
		g := lb.groups[x.group]
		if g.bottom {
			return in.y + height - g.max + x.rel
		}
		return in.y - g.min + x.rel
	}
	end := func() {
		n := len(lb.stack) - 1
		o, e := lb.stack[n], extents[n]
		lb.stack, extents = lb.stack[:n], extents[:n]
		if e.max < e.min {
			e.min, e.max = in.x+shift, in.x+shift
		}
		add(e.min, e.max)
		blockStart, _ := o.b.s.blockSides()
		pad := o.b.padding.vertical() + o.b.border.vertical()
		if vertical {
			pad = o.b.padding.horizontal() + o.b.border.horizontal()
		}
		if !vertical {
			blockStart = top
		}
		f := Rect{X: e.min, Y: baselineOf(o.span) - o.span.asc - o.b.padding[blockStart] - o.b.border[blockStart], W: e.max - e.min,
			H: o.span.asc + o.span.desc + pad}
		if in.phantom {
			f.Y, f.H = in.y, 0
		}
		o.b.frags = append(o.b.frags, f)
	}
	// Positions were given in visual order. Justification shifts them.
	offsets := make([]float64, len(line))
	if gap > 0 {
		order := make([]int, len(line))
		for k := range order {
			order[k] = k
		}
		slices.SortFunc(order, func(a, b int) int { return int(math.Copysign(1, line[a].x-line[b].x)) })
		add := 0.0
		for n, k := range order {
			offsets[k] = add
			if it := &items[line[k].i]; it.kind == iText && strings.HasSuffix(it.text, " ") && n < len(order)-1 {
				line[k].w += gap
				add += gap
			}
		}
	}
	inlineStart, inlineEnd, blockStart := left, right, top
	for k := range line {
		it := &items[line[k].i]
		x := in.x + shift + line[k].x + offsets[k]
		w := line[k].w
		if vertical {
			inlineStart, inlineEnd = it.b.s.inlineSides()
			blockStart, _ = it.b.s.blockSides()
		}
		switch it.kind {
		case iOpen:
			lb.stack = append(lb.stack, openBox{it.b, spans[k]})
			extents = append(extents, empty)
			m := it.b.margin[inlineStart]
			if it.level&1 == 1 {
				add(x, x+w-it.b.margin[inlineEnd])
			} else {
				add(x+m, x+w)
			}
		case iClose:
			if len(lb.stack) == 0 {
				continue
			}
			if it.level&1 == 1 {
				add(x+it.b.margin[inlineStart], x+w)
			} else {
				add(x, x+w-it.b.margin[inlineEnd])
			}
			end()
		case iText, iTab, iBreak:
			if k == len(line)-1 || k == lastText(items, line) {
				if !it.b.s.breakSpaces {
					w -= min(it.space, w)
				}
			}
			t := it.b
			if it.kind != iText && t.kind == kText {
				w = line[k].w
			}
			f := Rect{X: x, Y: baselineOf(spans[k]) - spans[k].asc, W: w, H: spans[k].asc + spans[k].desc}
			if in.phantom {
				f.Y, f.H = in.y, 0
			}
			add(x, x+w)
			if l.v.keepText && it.kind == iText && it.text != "" && !in.phantom {
				t.textRuns = append(t.textRuns, textRun{rect: f, text: it.text, level: it.level, baseline: baselineOf(spans[k])})
			}
			// Pieces of one text node on one line make one rectangle.
			if n := len(t.frags); n > 0 && t.frags[n-1].Y == f.Y && math.Abs(t.frags[n-1].X+t.frags[n-1].W-f.X) < 0.01 {
				t.frags[n-1].W += f.W
			} else if it.text != "" || it.kind == iBreak {
				t.frags = append(t.frags, f)
			}
		case iAtomic:
			a := it.b
			a.x = x + a.margin[inlineStart]
			a.y = baselineOf(spans[k]) - spans[k].up + a.margin[blockStart]
			add(x, x+w)
		case iOut:
			it.b.staticX, it.b.staticY = x, in.y
		}
	}
	// What is still open continues on the next line.
	var rest []openBox
	rest = append(rest, lb.stack...)
	for len(lb.stack) > 0 {
		end()
	}
	lb.stack = rest

	if in.phantom {
		return 0, false
	}
	if !b.hasBase {
		b.firstBase, b.hasBase = in.y+baseline, true
	}
	b.lastBase = in.y + baseline
	return clamp(height), true
}

// lastText returns the index in line of the last text before the end of the
// line, whose trailing space is not shown.
func lastText(items []item, line []placed) int {
	for k := len(line) - 1; k >= 0; k-- {
		switch items[line[k].i].kind {
		case iText:
			return k
		case iAtomic, iTab:
			return -1
		}
	}
	return -1
}

// reorder puts the items of a line in visual order (UAX 9 rule L2).
func reorder(items []item, line []placed) {
	if len(line) == 0 {
		return
	}
	order := make([]int, len(line))
	high := uint8(0)
	for k := range line {
		order[k] = k
		high = max(high, items[line[k].i].level)
	}
	for level := high; level > 0; level-- {
		for i := 0; i < len(order); {
			if items[line[order[i]].i].level < level {
				i++
				continue
			}
			j := i
			for j < len(order) && items[line[order[j]].i].level >= level {
				j++
			}
			slices.Reverse(order[i:j])
			i = j
		}
	}
	x := line[0].x
	for _, k := range order {
		line[k].x = x
		x += line[k].w
	}
}

// inlineBounds gives inline and text boxes the rectangle around their pieces,
// and moves them by their relative offsets.
func (l *layouter) inlineBounds(b *box, items []item) {
	type offset struct{ x, y float64 }
	var stack []offset
	var at offset
	var last *box
	for i := range items {
		it := &items[i]
		switch it.kind {
		case iOpen:
			l.relative(it.b, b.w, none)
			stack = append(stack, at)
			at = offset{at.x + it.b.relX, at.y + it.b.relY}
			shiftBounds(it.b, at.x, at.y)
		case iClose:
			if n := len(stack); n > 0 {
				at, stack = stack[n-1], stack[:n-1]
			}
		case iText, iBreak:
			if it.b != last {
				last = it.b
				shiftBounds(it.b, at.x, at.y)
			}
		case iAtomic:
			it.b.x += at.x
			it.b.y += at.y
		}
	}
}

func shiftBounds(b *box, dx, dy float64) {
	var u Rect
	for i := range b.frags {
		b.frags[i].X += dx
		b.frags[i].Y += dy
		if i == 0 {
			u = b.frags[0]
		} else {
			u = u.Union(b.frags[i])
		}
	}
	b.x, b.y, b.w, b.h = u.X, u.Y, u.W, u.H
}
