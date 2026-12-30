package layout

// The block layout path uses physical rectangles at its boundaries. These
// helpers select the physical edges of a logical axis inside that path.
func (s *sty) blockSides() (start, end int) {
	if s.writingMode == verticalRL || s.writingMode == sidewaysRL {
		return right, left
	}
	return left, right
}

func (s *sty) inlineSides() (start, end int) {
	start, end = top, bottom
	if s.writingMode == sidewaysLR {
		start, end = end, start
	}
	if s.rtl {
		start, end = end, start
	}
	return
}

func verticalInlineMargin(b *box, room float64) float64 {
	start, end := b.s.inlineSides()
	free := room - b.h - b.margin.vertical()
	a, z := isAuto(b.s.margin[start]), isAuto(b.s.margin[end])
	switch {
	case a && z:
		b.margin[start] = max(free/2, 0)
		b.margin[end] = free - b.margin[start]
	case a:
		b.margin[start] = max(free, 0)
	case z:
		b.margin[end] = max(free, 0)
	}
	return b.margin[top]
}

func (l *layouter) verticalEmpty(b *box, cbH float64) bool {
	margin, border, padding := b.s.edges(cbH)
	if b.kind != kBlock || formattingRoot(b) || b.marker ||
		border.horizontal()+padding.horizontal() != 0 ||
		!zeroHeight(b.s.width) || !zeroHeight(b.s.minW) {
		return false
	}
	ch := max(cbH-margin.vertical()-border.vertical()-padding.vertical(), 0)
	if v, ok := b.s.height.resolve(cbH); ok {
		ch = v
	}
	for _, c := range b.kids {
		l.step(1)
		if c.inFlow() && !c.blank() && !l.verticalEmpty(c, ch) {
			return false
		}
	}
	return true
}

func (l *layouter) verticalStartMargin(b *box, cbH float64) margins {
	if b.hasTop && b.topVertical && b.topWidth == cbH {
		return b.topSet
	}
	start, end := b.s.blockSides()
	borderMargin, border, padding := b.s.edges(cbH)
	m := margin(borderMargin[start])
	if b.kind == kBlock && !b.ifc && !formattingRoot(b) && border[start]+padding[start] == 0 {
		ch := max(cbH-borderMargin.vertical()-border.vertical()-padding.vertical(), 0)
		if v, ok := b.s.height.resolve(cbH); ok {
			ch = v
		}
		for _, c := range b.kids {
			l.step(1)
			if !c.inFlow() {
				continue
			}
			m.merge(l.verticalStartMargin(c, ch))
			cm, ce, cp := c.s.edges(ch)
			if ce.horizontal()+cp.horizontal() != 0 || !l.verticalEmpty(c, ch) {
				break
			}
			m.merge(margin(cm[end]))
		}
	}
	b.topSet, b.topWidth, b.hasTop, b.topVertical = m, cbH, true, true
	return m
}

// layoutVerticalBlock sizes a vertical block. Width is its block size; height
// is its inline size, including when its parent has a horizontal writing mode.
func (l *layouter) layoutVerticalBlock(b *box, in input, measure bool) {
	root := formattingRoot(b)
	b.vertical = l.verticalInput(b, in)
	edgeBase := in.cbH
	if b.vertical.orthogonal {
		edgeBase = in.cbW
	}
	if r := b.result(in, root, measure); r != nil {
		b.w, b.h, b.firstBase, b.lastBase, b.hasBase, b.bot = r.w, r.h, r.first, r.last, r.hasBase, r.bot
		l.edges(b, edgeBase)
		l.relative(b, in.cbW, in.cbH)
		return
	}
	l.step(1)
	l.depth++
	defer func() { l.depth-- }()
	if l.depth > 2*MaxDepth {
		return
	}
	l.edges(b, edgeBase)
	b.isDone, b.hasBase = false, false
	_, end := b.s.blockSides()
	b.bot = margin(b.margin[end])
	pbh := b.border.vertical() + b.padding.vertical()
	pbw := b.border.horizontal() + b.padding.horizontal()
	h := in.h
	if h < 0 {
		if in.auto {
			// Flex and table ask for a content-height measurement here.
			// Match the horizontal path: this probe deliberately ignores
			// the CSS height, while the final layout uses it.
			h = l.verticalMaxInline(b) + pbh
		} else if v, ok := sized(b.s.height, in.cbH, pbh, b.s.borderBox); ok {
			h = v
		} else if b.vertical.fit {
			h = b.vertical.limit
			if b.vertical.margins {
				h -= b.margin.vertical()
			}
			h = l.verticalFit(b, h)
		} else {
			h = max(in.cbH-b.margin.vertical(), pbh)
		}
	}
	if !in.auto {
		h = limitHeight(b, h, in.cbH)
	}
	b.h = clamp(max(h, pbh))
	w := in.w
	if (b.s.float != noFloat || b.s.inline) && isAuto(b.s.width) && b.parent != nil && b.parent.kind != kFlex && b.parent.kind != kGrid {
		// The caller shrank the width to horizontal lines. It is the block
		// size here, which the contents make.
		w = none
	}
	if w < 0 {
		if v, ok := sized(b.s.width, in.cbW, pbw, b.s.borderBox); ok {
			w = v
		} else if b.s.width.kind == lMinContent || b.s.width.kind == lMaxContent {
			lo, hi := l.intrinsic(b)
			w = lo + pbw
			if b.s.width.kind == lMaxContent {
				w = hi + pbw
			}
		} else if b.s.width.kind == lStretch && in.cbW >= 0 {
			w = max(in.cbW-b.margin.horizontal(), pbw)
		}
	}
	cw := float64(none)
	if w >= 0 {
		cw = max(w-pbw, 0)
	}
	content := 0.0
	if b.ifc {
		content = l.inline(b, max(b.h-pbh, 0), cw, newFloats(), 0, 0, measure, true)
	} else {
		content = l.verticalBlockFlow(b, cw, max(b.h-pbh, 0), measure)
	}
	if b.s.sizeContained {
		content = l.containedSize(b, "contain-intrinsic-width")
	}
	if w < 0 {
		w = content + pbw
	}
	bound := func(n length) (float64, bool) {
		if v, ok := sized(n, in.cbW, pbw, b.s.borderBox); ok {
			return v, true
		}
		if contentKeyword(n) {
			return content + pbw, true
		}
		if n.kind == lStretch && in.cbW >= 0 {
			return max(in.cbW-b.margin.horizontal(), pbw), true
		}
		return 0, false
	}
	if v, ok := bound(b.s.maxW); ok {
		w = min(w, v)
	}
	if v, ok := bound(b.s.minW); ok {
		w = max(w, v)
	}
	b.w = clamp(max(w, pbw))
	if b.ifc {
		l.verticalInlineFinish(b)
	} else {
		l.placeVerticalChildren(b)
	}
	l.relative(b, in.cbW, in.cbH)
	r := result{subgrid: b.subgrid, in: in, vertical: b.vertical, w: b.w, h: b.h, first: b.firstBase, last: b.lastBase, hasBase: b.hasBase, bot: b.bot, root: root}
	if measure {
		if len(b.results) >= maxResults {
			b.results = b.results[:0]
		}
		b.results = append(b.results, r)
	} else {
		b.done, b.isDone = r, true
	}
}

// Child x temporarily holds the distance from block-start. Once the width is
// known, that distance is converted to an X coordinate.
func (l *layouter) verticalBlockFlow(b *box, cw, ch float64, measure bool) float64 {
	start, end := b.s.blockSides()
	pos := 0.0
	var pending margins
	fc := newFloats()
	atStart := b.border[start]+b.padding[start] == 0 && !formattingRoot(b)
	for _, c := range b.kids {
		l.step(1)
		if c.s.outOfFlow() {
			l.edges(c, ch)
			c.staticX = pos
			c.staticY = b.border[top] + b.padding[top]
			continue
		}
		l.edges(c, ch)
		above := l.verticalStartMargin(c, ch)
		x := pos
		if !atStart {
			both := pending
			both.merge(above)
			x += both.value()
		}
		childIn := input{cw, ch, none, none, false}
		if c.s.writingMode == horizontalTB && c.kind != kReplaced {
			// A definite parent width is the child's containing block width.
			// Otherwise the orthogonal width is indefinite; use a bounded
			// shrink-to-fit measurement for the horizontal child.
			l.edges(c, ch)
			available := cw
			if available < 0 {
				available = l.v.opts.Width
			}
			w := l.borderWidth(c, available, ch, available, cw < 0)
			childIn = input{available, ch, w, none, false}
		} else if cw < 0 && c.kind != kBlock && c.s.float != noFloat {
			// A floated formatting root still needs its intrinsic physical
			// width when its vertical parent's block size is content-sized.
			available := l.v.opts.Width
			childIn = input{available, ch, l.borderWidth(c, available, ch, available, true), none, false}
		} else if c.kind != kBlock || c.s.float != noFloat || c.s.writingMode != b.s.writingMode {
			// Until these paths use logical axes, give the horizontal code a
			// definite physical width so it can preserve the child's rectangle.
			childIn = input{cw, ch, none, none, false}
		}
		l.layout(c, childIn, fc, 0, 0, measure)
		c.bot = margin(c.margin[end])
		verticalInlineMargin(c, ch)
		c.x = x
		c.y = b.border[top] + b.padding[top] + c.margin[top]
		if c.w == 0 && l.verticalEmpty(c, ch) {
			pending.merge(above)
			pending.merge(c.bot)
			continue
		}
		pos = x + c.w
		pending, atStart = c.bot, false
	}
	if !atStart {
		if b.kind == kBlock && !formattingRoot(b) && b.border[end]+b.padding[end] == 0 && zeroHeight(b.s.width) && zeroHeight(b.s.minW) {
			b.bot.merge(pending)
		} else {
			pos += pending.value()
		}
	}
	return clamp(max(pos, 0))
}

// verticalMaxInline is the unconstrained inline size of a vertical block
// container. It is needed when its containing block has no definite height.
func (l *layouter) verticalMaxInline(b *box) float64 {
	_, hi := l.verticalIntrinsicInline(b)
	return hi
}

func (l *layouter) verticalIntrinsicInline(b *box) (lo, hi float64) {
	if b.s.sizeContained {
		v := l.containedSize(b, "contain-intrinsic-height")
		return v, v
	}
	// Measuring lays out boxes in b. What they had from the last layout of b
	// is gone, so that layout cannot be used again.
	b.isDone = false
	if b.ifc {
		return l.inlineIntrinsicAxis(b, true)
	}
	for _, c := range b.kids {
		if !c.inFlow() && !(formattingRoot(b) && c.s.float != noFloat) {
			continue
		}
		l.edges(c, 0)
		pb := c.border.vertical() + c.padding.vertical()
		childLo, childHi := 0.0, 0.0
		if h, ok := sized(c.s.height, none, pb, c.s.borderBox); ok {
			childLo, childHi = h, h
		} else if c.kind == kBlock && c.s.writingMode != horizontalTB {
			childLo, childHi = l.verticalIntrinsicInline(c)
			childLo, childHi = childLo+pb, childHi+pb
		} else {
			// The vertical extent of a horizontal child or formatting root
			// is its laid out height, not its inline content width.
			childLo = l.laidOutHeight(c)
			childHi = childLo
		}
		l.edges(c, 0) // a layout may resolve them against something else
		childLo = limitHeight(c, childLo, none) + c.margin.vertical()
		childHi = limitHeight(c, childHi, none) + c.margin.vertical()
		lo, hi = max(lo, childLo), max(hi, childHi)
	}
	return lo, hi
}

// verticalInput is what the layout of a vertical block needs to know of its
// ancestors. Kept results have it, so that none is used after they changed.
type verticalInput struct {
	orthogonal bool // the parent is horizontal
	fit        bool // an automatic height fits the contents in limit
	limit      float64
	margins    bool // limit has room for the margins, too
}

func (l *layouter) verticalInput(b *box, in input) verticalInput {
	v := verticalInput{orthogonal: b.parent != nil && b.parent.s.writingMode == horizontalTB}
	switch {
	case in.h >= 0 || in.auto:
	case in.cbH >= 0 && (b.s.float != noFloat || b.s.outOfFlow() || b.s.inline):
		v.fit, v.limit, v.margins = true, in.cbH, true
	case v.orthogonal && (in.cbH < 0 || b.parent.s.height.kind == lAuto):
		// An indefinite containing block height supplies only a limit on the
		// inline size, not a stretch size.
		v.fit, v.limit = true, l.orthogonalConstraint(b)
	}
	return v
}

// verticalFit is the fit-content height of a vertical block, with borders and
// padding, when so much height is available.
func (l *layouter) verticalFit(b *box, available float64) float64 {
	pb := b.border.vertical() + b.padding.vertical()
	lo, hi := l.verticalIntrinsicInline(b)
	return min(hi+pb, max(lo+pb, available))
}

func (l *layouter) orthogonalConstraint(b *box) float64 {
	constraint := l.v.opts.Height
	for a := b.parent; a != nil; a = a.parent {
		_, border, padding := a.s.edges(0)
		pb := border.vertical() + padding.vertical()
		floor, _ := sized(a.s.minH, none, pb, a.s.borderBox)
		if h, ok := sized(a.s.height, none, pb, a.s.borderBox); ok {
			constraint = min(constraint, max(h, floor)-pb)
		}
		if h, ok := sized(a.s.maxH, none, pb, a.s.borderBox); ok {
			constraint = min(constraint, max(h, floor)-pb)
		}
	}
	return max(constraint, 0)
}

func (l *layouter) placeVerticalChildren(b *box) {
	start, _ := b.s.blockSides()
	inlineStart, _ := b.s.inlineSides()
	for _, c := range b.kids {
		if c.s.outOfFlow() {
			if start == left {
				c.staticX += b.border[left] + b.padding[left]
			} else {
				l.edges(c, b.h-b.border.vertical()-b.padding.vertical())
				w := l.borderWidth(c, b.h, b.h, b.h, true)
				c.staticX = b.w - b.border[right] - b.padding[right] - c.staticX - w
			}
			if inlineStart == bottom {
				c.staticY = b.h - b.border[bottom] - b.padding[bottom]
			}
			continue
		}
		if c.kind == kText {
			continue
		}
		if start == left {
			c.x += b.border[left] + b.padding[left]
		} else {
			c.x = b.w - b.border[right] - b.padding[right] - c.x - c.w
		}
		if inlineStart == bottom {
			c.y = b.h - b.border[bottom] - b.padding[bottom] - c.margin[bottom] - c.h
		}
	}
}
