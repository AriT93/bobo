package layout

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

type flexItem struct {
	b *box
	// Sizes along the main axis, of the border box.
	base, hypo, target, minMain, maxMain float64
	// margins: before and after on the main axis, then on the cross axis.
	mb, ma, cb, ca               float64
	autoB, autoA, autoCB, autoCA bool
	grow, shrink                 float64
	frozen                       bool
	cross, ascent                float64
	align                        string
	violation                    float64
}

func (f *flexItem) outer(size float64) float64 { return size + f.mb + f.ma }

type flexLine struct {
	items      []*flexItem
	cross, pos float64
	ascent     float64
	// lastBelow is the room under the shared last baseline.
	lastBelow float64
}

func lastBaseline(c *box) float64 {
	if c.hasBase {
		return c.lastBase
	}
	return c.h
}

func (b *box) gap(name string, base float64) float64 {
	return max(b.s.length(name).or(base, 0), 0)
}

// orderedItems returns the in-flow children in order-modified document order.
func orderedItems(b *box) []*box { return orderChildren(b, false) }

func orderChildren(b *box, positioned bool) []*box {
	var out []*box
	sorted := true
	last := math.Inf(-1)
	for _, c := range b.kids {
		if !positioned && c.s.outOfFlow() {
			continue
		}
		o := c.s.number("order", 0)
		sorted = sorted && o >= last
		last = o
		out = append(out, c)
	}
	if !sorted {
		slices.SortStableFunc(out, func(a, b *box) int { return cmp.Compare(a.s.number("order", 0), b.s.number("order", 0)) })
	}
	return out
}

// flex lays out a flex container (CSS Flexbox §9) with content width cw and
// content height ch, or none, and returns the content height.
func (l *layouter) flex(b *box, cw, ch float64, measure bool) float64 {
	s := b.s
	direction := s.kw("flex-direction")
	row := !strings.HasPrefix(direction, "column")
	reverse := strings.HasSuffix(direction, "-reverse")
	wrap := s.kw("flex-wrap")
	multi := wrap == "wrap" || wrap == "wrap-reverse"
	x0, y0 := b.border[left]+b.padding[left], b.border[top]+b.padding[top]
	for _, c := range b.kids {
		if c.s.outOfFlow() {
			c.staticX, c.staticY = x0, y0
		}
	}
	// Limits of an indefinite height still bound lines and free space.
	minCH, maxCH := 0.0, float64(limit)
	pbh := b.padding.vertical() + b.border.vertical()
	if v, ok := sized(s.minH, none, pbh, s.borderBox); ok {
		minCH = v - pbh
	}
	if v, ok := sized(s.maxH, none, pbh, s.borderBox); ok {
		maxCH = max(v-pbh, minCH)
	}

	mainGap, crossGap := b.gap("column-gap", cw), b.gap("row-gap", ch)
	if !row {
		mainGap, crossGap = b.gap("row-gap", ch), b.gap("column-gap", cw)
	}

	var items []*flexItem
	for _, c := range orderedItems(b) {
		l.step(1)
		// Collapsed borders are resolved by the table's intrinsic sizing.
		// Use them before computing the flex base and minimum sizes.
		if c.kind == kTable {
			l.intrinsic(c)
		}
		l.edges(c, cw)
		items = append(items, l.flexItem(b, c, row, cw, ch))
	}

	// The main size of the container.
	main := cw
	if !row {
		main = ch
		if main < 0 {
			sum := 0.0
			for i, f := range items {
				sum += f.outer(f.hypo)
				if i > 0 {
					sum += mainGap
				}
			}
			main = min(max(sum, minCH), maxCH)
			if multi && maxCH < limit {
				main = maxCH
			}
		}
	}

	// Lines.
	var lines []*flexLine
	line := &flexLine{}
	used := 0.0
	for _, f := range items {
		size := f.outer(f.hypo)
		if multi && len(line.items) > 0 && used+mainGap+size > main+0.01 {
			lines = append(lines, line)
			line, used = &flexLine{}, 0
		}
		if len(line.items) > 0 {
			used += mainGap
		}
		used += size
		line.items = append(line.items, f)
	}
	if len(line.items) > 0 {
		lines = append(lines, line)
	}

	// Main sizes, then the cross size of each item and line.
	for _, line := range lines {
		l.flexLengths(line.items, main-mainGap*float64(len(line.items)-1))
		below := 0.0
		for _, f := range line.items {
			c := f.b
			if row {
				l.layout(c, input{cw, ch, f.target, none, false}, nil, 0, 0, true)
				f.cross = c.h
				if f.align == "last baseline" && !f.autoCB && !f.autoCA {
					line.lastBelow = max(line.lastBelow, f.ca+c.h-lastBaseline(c))
				}
				if f.align == "baseline" && !f.autoCB && !f.autoCA {
					f.ascent = f.cb + c.h
					if c.hasBase {
						f.ascent = f.cb + c.firstBase
					}
					line.ascent = max(line.ascent, f.ascent)
					below = max(below, f.cb+f.cross+f.ca-f.ascent)
					continue
				}
			} else {
				f.cross = l.columnWidth(b, f, cw, ch)
			}
			line.cross = max(line.cross, f.cross+f.cb+f.ca)
		}
		line.cross = max(line.cross, line.ascent+below)
	}

	// The cross size of the container, and the lines in it.
	crossSize := ch
	if !row {
		crossSize = cw
	}
	total := 0.0
	for i, line := range lines {
		total += line.cross
		if i > 0 {
			total += crossGap
		}
	}
	if crossSize < 0 {
		crossSize = min(max(total, minCH), maxCH)
	}
	align := s.lastWord("align-content")
	between, start := crossGap, 0.0
	if !multi {
		if len(lines) == 1 {
			lines[0].cross = crossSize
		}
	} else if len(lines) > 0 {
		free := crossSize - total
		n := float64(len(lines))
		switch align {
		case "", "normal", "stretch":
			if free > 0 {
				for _, line := range lines {
					line.cross += free / n
				}
			}
		default:
			// start and end do not turn round with wrap-reverse.
			if wrap == "wrap-reverse" {
				switch align {
				case "start":
					align = "end"
				case "end":
					align = "start"
				}
			}
			var extra float64
			start, extra = distribute(align, free, len(lines), false)
			between += extra
		}
	}
	pos := start
	for _, line := range lines {
		line.pos = pos
		pos += line.cross + between
	}
	if wrap == "wrap-reverse" {
		for _, line := range lines {
			line.pos = crossSize - line.pos - line.cross
		}
	}

	// Stretch, then place along both axes (§9.4 and §9.5).
	b.hasBase = false
	mainReverse := reverse != (row && s.rtl)
	for li, line := range lines {
		free := main - mainGap*float64(len(line.items)-1)
		autos := 0
		for _, f := range line.items {
			free -= f.outer(f.target)
			if f.autoB {
				autos++
			}
			if f.autoA {
				autos++
			}
		}
		lead, extra := 0.0, 0.0
		if free > 0 && autos > 0 {
			for _, f := range line.items {
				if f.autoB {
					f.mb = free / float64(autos)
				}
				if f.autoA {
					f.ma = free / float64(autos)
				}
			}
		} else {
			j := s.lastWord("justify-content")
			// start and end follow the writing direction, not the flex one.
			switch j {
			case "start", "left":
				if reverse {
					j = "flex-end"
				} else {
					j = "flex-start"
				}
			case "end", "right":
				if reverse {
					j = "flex-start"
				} else {
					j = "flex-end"
				}
			}
			lead, extra = distribute(j, free, len(line.items), true)
		}
		at := lead
		for i, f := range line.items {
			c := f.b
			mainPos := at + f.mb
			at += f.outer(f.target) + mainGap + extra
			if mainReverse {
				mainPos = main - mainPos - f.target
			}
			var w, h, forced float64 = 0, 0, none
			if row {
				w, h = f.target, f.cross
				if f.align == "stretch" && (isAuto(c.s.height) || c.s.height.kind == lStretch || c.s.minH.kind == lStretch || c.s.maxH.kind == lStretch) && !f.autoCB && !f.autoCA {
					pb := c.padding.vertical() + c.border.vertical()
					stretched := max(line.cross-f.cb-f.ca, pb)
					if isAuto(c.s.height) || c.s.height.kind == lStretch {
						h = stretched
					}
					if c.s.minH.kind == lStretch {
						h = max(h, stretched)
					}
					if c.s.maxH.kind == lStretch {
						h = min(h, stretched)
					}
					h = limitHeight(c, h, ch)
					forced = h
				}
			} else {
				w, h = f.cross, f.target
				forced = h
				if multi && f.align == "stretch" && isAuto(c.s.width) && !f.autoCB && !f.autoCA && c.kind != kReplaced {
					w = l.borderWidth(c, cw, ch, line.cross, false)
					f.cross = w
				}
			}
			cross := f.cross
			if row {
				cross = h
			}
			space := line.cross - cross - f.cb - f.ca
			crossPos := f.cb
			switch {
			case f.autoCB && f.autoCA:
				crossPos += max(space/2, 0)
			case f.autoCB:
				crossPos += max(space, 0)
			case f.autoCA:
			default:
				a := f.align
				if wrap == "wrap-reverse" {
					switch a {
					case "flex-start", "stretch", "baseline":
						a = "flex-end"
					case "flex-end":
						a = "flex-start"
					}
				}
				// In a column, right-to-left text starts on the right.
				if !row && s.rtl {
					switch a {
					case "flex-start", "stretch", "baseline":
						a = "flex-end"
					case "flex-end":
						a = "flex-start"
					}
				}
				switch a {
				case "flex-end", "end":
					crossPos += space
				case "last baseline":
					if row {
						crossPos = line.cross - line.lastBelow - lastBaseline(c)
					}
				case "center":
					crossPos += space / 2
				case "baseline":
					if row {
						crossPos += line.ascent - f.ascent
					}
				}
			}
			crossPos += line.pos
			if row {
				c.x, c.y = x0+mainPos, y0+crossPos
			} else {
				c.x, c.y = x0+crossPos, y0+mainPos
			}
			keep := c.margin
			if row {
				keep[left], keep[right], keep[top], keep[bottom] = f.mb, f.ma, f.cb, f.ca
				if mainReverse {
					keep[left], keep[right] = f.ma, f.mb
				}
			} else {
				keep[top], keep[bottom], keep[left], keep[right] = f.mb, f.ma, f.cb, f.ca
			}
			l.layout(c, input{cw, ch, w, forced, false}, nil, 0, 0, measure)
			c.margin = keep
			c.x, c.y = clamp(c.x), clamp(c.y)
			// Synthesizing a baseline from the first item in every flex box
			// regresses flex-align-baseline-flex-001 for nested flex boxes.
			if b.parent != nil && b.parent.kind == kGrid {
				if li == 0 && (i == 0 && !reverse || i == len(line.items)-1 && reverse) {
					base := c.h
					if c.hasBase {
						base = c.firstBase
					}
					b.firstBase, b.hasBase = c.y+base, true
				}
				if !row || i == len(line.items)-1 && !reverse || i == 0 && reverse {
					b.lastBase = c.y + lastBaseline(c)
				}
			} else if li == 0 && c.hasBase && (i == 0 || !b.hasBase) {
				b.firstBase, b.lastBase, b.hasBase = c.y+c.firstBase, c.y+c.lastBase, true
			}
		}
	}
	if row {
		if ch >= 0 {
			return ch
		}
		return max(total, 0)
	}
	return max(main, 0)
}

// distribute returns the space before the first of n things and the space to
// add between them (CSS Box Alignment 3 §4 and §5).
func distribute(how string, free float64, n int, flex bool) (lead, between float64) {
	count := float64(n)
	switch how {
	case "flex-end", "end", "right":
		return free, 0
	case "center":
		return free / 2, 0
	case "space-between":
		if free > 0 && n > 1 {
			return 0, free / (count - 1)
		}
	case "space-around":
		if free > 0 {
			return free / count / 2, free / count
		}
	case "space-evenly":
		if free > 0 {
			return free / (count + 1), free / (count + 1)
		}
	}
	return 0, 0
}

// flexItem finds the flex base size, the hypothetical size and the limits of
// an item (§9.2 and §4.5).
func (l *layouter) flexItem(b, c *box, row bool, cw, ch float64) *flexItem {
	s := c.s
	f := &flexItem{b: c, grow: max(s.number("flex-grow", 0), 0), shrink: max(s.number("flex-shrink", 1), 0)}
	before, after, crossBefore, crossAfter := left, right, top, bottom
	if !row {
		before, after, crossBefore, crossAfter = top, bottom, left, right
	}
	// Reversed directions swap which side is first.
	reversed := strings.HasSuffix(b.s.kw("flex-direction"), "-reverse") != (row && b.s.rtl)
	if reversed {
		before, after = after, before
	}
	f.mb, f.ma, f.cb, f.ca = c.margin[before], c.margin[after], c.margin[crossBefore], c.margin[crossAfter]
	f.autoB, f.autoA = isAuto(s.margin[before]), isAuto(s.margin[after])
	f.autoCB, f.autoCA = isAuto(s.margin[crossBefore]), isAuto(s.margin[crossAfter])

	f.align = selfAlignment(b, c)

	pb := c.padding.horizontal() + c.border.horizontal()
	base, prop, minProp, maxProp := cw, s.width, s.minW, s.maxW
	if !row {
		pb = c.padding.vertical() + c.border.vertical()
		base, prop, minProp, maxProp = ch, s.height, s.minH, s.maxH
	}
	itemSize := func(n length) (float64, bool) {
		if n.kind == lStretch && base >= 0 {
			return max(base-f.mb-f.ma, pb), true
		}
		return sized(n, base, pb, s.borderBox)
	}
	basis := s.length("flex-basis")
	if basis.kind == lAuto {
		basis = prop
	}
	// The height of an item as its content makes it.
	contentHeight := func() float64 {
		if c.kind == kReplaced {
			w := l.columnWidth(b, f, cw, ch)
			return l.replacedHeight(c, w, cw, ch)
		}
		w := l.columnWidth(b, f, cw, ch)
		l.layout(c, input{cw, none, w, none, true}, nil, 0, 0, true)
		return c.h
	}
	// The content width, on the main axis.
	contentWidth := func(lo bool) float64 {
		if c.kind == kReplaced {
			w, _ := l.replacedSize(c, cw, ch)
			return w
		}
		a, z := l.intrinsic(c)
		if lo {
			return a + pb
		}
		return z + pb
	}

	v, ok := itemSize(basis)
	switch {
	case ok:
		f.base = v
	case row:
		h, definite := l.definiteHeight(c, ch)
		if !definite && f.align == "stretch" && ch >= 0 && isAuto(s.height) && !strings.HasPrefix(b.s.kw("flex-wrap"), "wrap") {
			h, definite = limitHeight(c, ch-f.cb-f.ca, ch), true
		}
		ratio := s.ratio
		if c.kind == kReplaced && ratio == 0 && definite {
			_, _, ratio = l.naturalRatio(c)
		}
		switch {
		case basis.kind == lMinContent:
			f.base = contentWidth(true)
		case c.kind == kReplaced && s.ratio == 0 && ratio > 0 && definite && isAuto(s.width):
			f.base = clamp(max(h-c.padding.vertical()-c.border.vertical(), 0)*ratio + pb)
		case s.ratio > 0 && definite:
			f.base = l.fromRatio(c, h, true)
		default:
			f.base = contentWidth(false)
		}
	case s.ratio > 0:
		f.base = l.fromRatio(c, l.columnWidth(b, f, cw, ch), false)
	default:
		f.base = contentHeight()
	}

	f.maxMain = limit
	if v, ok := itemSize(maxProp); ok {
		f.maxMain = v
	} else if maxProp.kind == lMinContent || maxProp.kind == lMaxContent {
		if row {
			f.maxMain = contentWidth(maxProp.kind == lMinContent)
		} else {
			f.maxMain = contentHeight()
		}
	}
	f.minMain = pb
	switch v, ok := itemSize(minProp); {
	case ok:
		f.minMain = v
	case minProp.kind == lMinContent || minProp.kind == lMaxContent || minProp.kind == lAuto && !s.scrolls():
		// The automatic minimum size is the content size, no larger than a
		// specified size (§4.5).
		var content float64
		switch {
		case c.kind == kReplaced && prop.percent() && !isButton(c):
			// A replaced item with a percentage size may shrink to nothing
			// (CSS Sizing 3 §5.2.2).
			content = pb + max(prop.or(0, 0), 0)
		case row:
			content = contentWidth(minProp.kind != lMaxContent)
		default:
			content = contentHeight()
		}
		if v, ok := itemSize(prop); ok && minProp.kind == lAuto {
			content = min(content, v)
		}
		f.minMain = min(content, f.maxMain)
	}
	f.maxMain = max(f.maxMain, f.minMain)
	f.hypo = max(min(max(f.base, f.minMain), f.maxMain), pb)
	return f
}

// selfAlignment is align-self of an item, after align-items.
func selfAlignment(b, c *box) string {
	w := words(c.s.value("align-self"))
	if len(w) == 0 || w[len(w)-1] == "auto" {
		w = words(b.s.value("align-items"))
	}
	if len(w) == 0 {
		return "stretch"
	}
	switch a := w[len(w)-1]; a {
	case "normal":
		return "stretch"
	case "self-start", "left":
		return "start"
	case "self-end", "right":
		return "end"
	case "baseline":
		if w[0] == "last" {
			return "last baseline"
		}
		return a
	default:
		return a
	}
}

// staticOffset places a box out of flow in a flex container as if it were the
// only item (§4.1). w and h are the size of its margin box.
func staticOffset(b, c *box, w, h float64) (x, y float64) {
	direction := b.s.kw("flex-direction")
	row := !strings.HasPrefix(direction, "column")
	reverse := strings.HasSuffix(direction, "-reverse")
	wrapReverse := b.s.kw("flex-wrap") == "wrap-reverse"
	freeX := b.w - b.border.horizontal() - b.padding.horizontal() - w
	freeY := b.h - b.border.vertical() - b.padding.vertical() - h
	along, across := freeX, freeY
	if !row {
		along, across = freeY, freeX
	}
	main := 0.0
	switch j := b.s.lastWord("justify-content"); j {
	case "center", "space-around", "space-evenly":
		main = along / 2
	case "flex-end":
		main = along
	case "end", "right":
		if !reverse {
			main = along
		}
	case "start", "left":
		if reverse {
			main = along
		}
	}
	if reverse != (row && b.s.rtl) {
		main = along - main
	}
	cross := 0.0
	switch a := selfAlignment(b, c); a {
	case "center":
		cross = across / 2
	case "flex-end", "last baseline":
		cross = across
	}
	if wrapReverse != (!row && b.s.rtl) {
		cross = across - cross
	}
	switch selfAlignment(b, c) {
	case "start":
		cross = 0
	case "end":
		cross = across
	}
	if row {
		return main, cross
	}
	return cross, main
}

// columnWidth is the width of an item of a column flex container.
func (l *layouter) columnWidth(b *box, f *flexItem, cw, ch float64) float64 {
	c := f.b
	stretch := f.align == "stretch" && !f.autoCB && !f.autoCA && !strings.HasPrefix(b.s.kw("flex-wrap"), "wrap")
	if stretch && c.kind == kReplaced && isAuto(c.s.width) {
		pb := c.padding.horizontal() + c.border.horizontal()
		w := max(cw-c.margin.horizontal(), pb)
		if v, ok := sized(c.s.maxW, cw, pb, c.s.borderBox); ok {
			w = min(w, v)
		}
		if v, ok := sized(c.s.minW, cw, pb, c.s.borderBox); ok {
			w = max(w, v)
		}
		return w
	}
	return l.borderWidth(c, cw, ch, cw, !stretch)
}

// flexLengths gives the items of a line their main sizes (§9.7).
func (l *layouter) flexLengths(items []*flexItem, room float64) {
	sum := 0.0
	for _, f := range items {
		sum += f.outer(f.hypo)
	}
	grow := sum < room
	factor := func(f *flexItem) float64 {
		if grow {
			return f.grow
		}
		return f.shrink
	}
	for _, f := range items {
		f.target, f.frozen = f.hypo, factor(f) == 0 || grow && f.base > f.hypo || !grow && f.base < f.hypo
	}
	initial := math.NaN()
	for range len(items) + 1 {
		l.step(len(items))
		free, factors, scaled := room, 0.0, 0.0
		open := 0
		for _, f := range items {
			if f.frozen {
				free -= f.outer(f.target)
				continue
			}
			open++
			free -= f.outer(f.base)
			factors += factor(f)
			scaled += f.shrink * f.base
		}
		if open == 0 {
			return
		}
		if initial != initial {
			initial = free
		}
		if factors < 1 && math.Abs(initial*factors) < math.Abs(free) {
			free = initial * factors
		}
		total := 0.0
		for _, f := range items {
			if f.frozen {
				continue
			}
			t := f.base
			switch {
			case grow && factors > 0:
				t += free * f.grow / factors
			case !grow && scaled > 0:
				t -= math.Abs(free) * f.shrink * f.base / scaled
			}
			t = clamp(t)
			f.target = max(min(max(t, f.minMain), f.maxMain), 0)
			f.violation = f.target - t
			total += f.violation
		}
		for _, f := range items {
			if !f.frozen {
				f.frozen = math.Abs(total) < 0.001 || total > 0 && f.violation > 0 || total < 0 && f.violation < 0
			}
		}
	}
}

// flexIntrinsic returns the intrinsic widths of a flex container (§9.9).
func (l *layouter) flexIntrinsic(b *box) (lo, hi float64) {
	row := !strings.HasPrefix(b.s.kw("flex-direction"), "column")
	multi := strings.HasPrefix(b.s.kw("flex-wrap"), "wrap")
	gap := b.gap("column-gap", 0)
	for i, c := range orderedItems(b) {
		a, z := l.contribution(c)
		if !row {
			lo, hi = max(lo, a), max(hi, z)
			continue
		}
		if v, ok := c.s.length("flex-basis").resolve(none); ok && isAuto(c.s.width) && c.s.number("flex-grow", 0) == 0 {
			extra := c.s.margin[left].or(0, 0) + c.s.margin[right].or(0, 0)
			if !c.s.borderBox {
				extra += c.s.padding[left].or(0, 0) + c.s.padding[right].or(0, 0) + c.s.border[left] + c.s.border[right]
			}
			z = max(v+extra, a)
		}
		g := 0.0
		if i > 0 {
			g = gap
		}
		hi += z + g
		if multi {
			lo = max(lo, a)
		} else {
			lo += a + g
		}
	}
	return lo, hi
}
