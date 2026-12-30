package layout

// intrinsic returns the min-content and max-content widths of a box's content
// box (CSS Sizing 3 §4).
func (l *layouter) intrinsic(b *box) (float64, float64) {
	return l.intrinsicAt(b, none)
}

// A grid's auto-repeat count can depend on a percentage min or max size.
func (l *layouter) intrinsicAt(b *box, base float64) (float64, float64) {
	if b.hasIntr && b.intrinsicBase == base {
		return b.intrinsic[0], b.intrinsic[1]
	}
	l.step(1)
	var lo, hi float64
	switch {
	case b.s.sizeContained:
		lo = l.containedSize(b, "contain-intrinsic-width")
		hi = lo
	case b.kind == kReplaced:
		w, _ := l.natural(b)
		if w < 0 {
			w = 300
		}
		lo, hi = w, w
	case b.kind == kTable:
		lo, hi = l.tableIntrinsic(b)
	case b.kind == kGrid:
		lo, hi = l.gridIntrinsic(b, base)
	case b.kind == kFlex:
		lo, hi = l.flexIntrinsic(b)
	case b.ifc:
		lo, hi = l.inlineIntrinsic(b)
	default:
		run := 0.0 // floats in a row
		for _, c := range b.kids {
			if c.s.outOfFlow() {
				continue
			}
			a, z := l.contribution(c)
			lo = max(lo, a)
			if c.s.float != noFloat {
				if c.s.clear != 0 {
					run = 0
				}
				run += z
				hi = max(hi, run)
			} else {
				// A block beside floats needs room for both.
				if formattingRoot(c) {
					hi = max(hi, run+z)
				}
				run = 0
				hi = max(hi, z)
			}
		}
	}
	lo, hi = clamp(max(lo, 0)), clamp(max(hi, lo, 0))
	b.intrinsic, b.hasIntr = [2]float64{lo, hi}, true
	b.intrinsicBase = base
	return lo, hi
}

// contribution returns what a box adds to the intrinsic widths of its
// container: its margin box (CSS Sizing 3 §5). Percentages count as auto, and
// percentage margins and padding as zero.
func (l *layouter) contribution(b *box) (float64, float64) {
	if b.kind == kTable {
		l.intrinsic(b) // finds collapsed borders
	}
	margin, border, padding := b.margin, b.border, b.padding
	defer func() { b.margin, b.border, b.padding = margin, border, padding }()
	l.edges(b, 0)
	s := b.s
	pb := b.padding.horizontal() + b.border.horizontal()
	fixed := func(n length) (float64, bool) {
		if n.percent() {
			return 0, false
		}
		return sized(n, none, pb, s.borderBox)
	}
	var lo, hi float64
	content := func() (float64, float64) {
		a, z := l.intrinsic(b)
		return a + pb, z + pb
	}
	w, ok := fixed(s.width)
	switch {
	case ok:
		lo, hi = w, w
		if b.kind == kTable {
			a, _ := content()
			lo, hi = max(w, a), max(w, a)
		}
	case b.kind == kReplaced:
		w, _ := l.replacedSize(b, none, none)
		lo, hi = w, w
		if s.width.percent() || s.maxW.percent() {
			lo = 0
		}
	default:
		lo, hi = content()
		switch h, definite := l.definiteHeight(b, none); {
		case s.width.kind == lMinContent:
			hi = lo
		case s.width.kind == lMaxContent:
			lo = hi
		case s.ratio > 0 && definite:
			r := l.fromRatio(b, h, true)
			lo, hi = r, r
		}
	}
	bound := func(n length, def float64) float64 {
		if v, ok := fixed(n); ok {
			return v
		}
		if n.kind == lMinContent || n.kind == lMaxContent {
			a, z := content()
			if n.kind == lMinContent {
				return a
			}
			return z
		}
		return def
	}
	mx := bound(s.maxW, limit)
	mn := bound(s.minW, 0)
	lo, hi = max(min(lo, mx), mn, pb), max(min(hi, mx), mn, pb)
	m := b.margin.horizontal()
	return lo + m, hi + m
}

func (l *layouter) inlineIntrinsic(b *box) (lo, hi float64) {
	return l.inlineIntrinsicAxis(b, false)
}

// inlineIntrinsicAxis measures advances on the selected physical inline axis.
// Atomic and floated boxes contribute their physical height in vertical text.
func (l *layouter) inlineIntrinsicAxis(b *box, vertical bool) (lo, hi float64) {
	items := l.items(b).items
	indent := b.s.indent.or(0, 0)
	unit, line := indent, indent
	unitTrail, lineTrail := 0.0, 0.0
	wrap := func() { lo, unit, unitTrail = max(lo, unit-unitTrail), 0, 0 }
	end := func() {
		wrap()
		hi, line, lineTrail = max(hi, line-lineTrail), 0, 0
	}
	add := func(a, z float64) { unit, line = unit+a, line+z }
	for i := range items {
		l.step(1)
		switch it := &items[i]; it.kind {
		case iText:
			add(it.w, it.w)
			if it.space > 0 {
				unitTrail, lineTrail = it.space, it.space
			} else if it.text != "" {
				unitTrail, lineTrail = 0, 0
			}
		case iTab:
			w := it.b.s.tabSize
			if !it.b.s.tabPx {
				w *= l.v.opts.Measurer.Advance(" ", it.b.s.font)
			}
			add(w, w)
		case iAtomic:
			var a, z float64
			if vertical {
				a, z = l.verticalAtomicContribution(it.b)
			} else {
				a, z = l.contribution(it.b)
			}
			add(a, z)
			unitTrail, lineTrail = 0, 0
		case iFloat:
			var a, z float64
			if vertical {
				// Vertical lines take floats as atomic boxes.
				a, z = l.verticalAtomicContribution(it.b)
				add(a, z)
				unitTrail, lineTrail = 0, 0
				break
			}
			a, z = l.contribution(it.b)
			lo = max(lo, a)
			line += z
		case iOpen, iClose:
			s, side := it.b.s, left
			if (it.kind == iClose) != (it.level&1 == 1) {
				side = right
			}
			if vertical {
				side = top
				if (it.kind == iClose) != (it.level&1 == 1) {
					side = bottom
				}
			}
			w := s.margin[side].or(0, 0) + s.padding[side].or(0, 0) + s.border[side]
			if it.kind == iOpen && it.b.noStart || it.kind == iClose && it.b.noEnd {
				w = 0
			}
			add(w, w)
		case iBreak:
			end()
		}
		if items[i].after {
			wrap()
		}
	}
	end()
	return lo, hi
}

func (l *layouter) verticalAtomicContribution(b *box) (float64, float64) {
	l.edges(b, 0)
	pb := b.border.vertical() + b.padding.vertical()
	if h, ok := sized(b.s.height, none, pb, b.s.borderBox); ok {
		h = limitHeight(b, h, none) + b.margin.vertical()
		return h, h
	}
	h := l.laidOutHeight(b) + b.margin.vertical()
	return h, h
}

// laidOutHeight measures the height of a box whose width fits its contents.
func (l *layouter) laidOutHeight(b *box) float64 {
	if b.kind == kTable {
		l.intrinsic(b) // finds collapsed borders
	}
	l.edges(b, 0)
	available := l.v.opts.Width
	w := l.borderWidth(b, available, none, available, true)
	l.layout(b, input{available, none, w, none, false}, newFloats(), 0, 0, true)
	return b.h
}

func contentKeyword(n length) bool {
	return n.kind == lMinContent || n.kind == lMaxContent || n.kind == lFitContent
}

// containedSize is the size of the content of a box with size containment:
// contain-intrinsic-width or height, or nothing (CSS Sizing 4 §4).
func (l *layouter) containedSize(b *box, name string) float64 {
	v := b.s.value(name)
	if n := len(v); n > 0 {
		if x, ok := v[n-1:].Pixels(); ok {
			return clamp(max(x, 0))
		}
	}
	return 0
}
