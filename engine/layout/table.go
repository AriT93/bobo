package layout

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// The most columns a table has, and the largest spans (HTML §4.9).
const (
	maxColumns = 1000
	maxRowSpan = 65534
)

type tableCell struct {
	b                    *box
	row, col, rows, cols int
	// height the content makes and baseline from the top of the cell.
	content, ascent float64
	// wanted is the height the cell asks of its rows.
	wanted   float64
	baseline bool
}

type column struct {
	lo, hi float64
	// fixed is a specified width, pct a percentage between 0 and 1.
	fixed, pct float64
	collapsed  bool
	merged     bool
}

type grid struct {
	captions []*box
	groups   []*box
	rows     []*box
	cells    []tableCell
	cols     []column
	colBoxes []colBox
	// spacing between columns and rows.
	sx, sy float64
	fixed  bool
}

type colBox struct {
	b            *box
	first, count int
}

func spanAttr(b *box, name string, limit int) int {
	if b.el == nil {
		return 1
	}
	a, ok := b.el.GetAttribute(name)
	if !ok {
		return 1
	}
	a = strings.TrimSpace(a)
	end := 0
	for end < len(a) && end < 9 && a[end] >= '0' && a[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(a[:end])
	if err != nil {
		return 1
	}
	return min(n, limit)
}

// grid places the cells of a table in slots (HTML §4.9.12).
func (l *layouter) grid(t *box) *grid {
	g := &grid{}
	if collapse := t.s.kw("border-collapse") == "collapse"; !collapse {
		v := t.s.value("border-spacing")
		if len(v) > 0 {
			g.sx = max(lengthOf(v[:1]).or(0, 0), 0)
			g.sy = g.sx
			if len(v) > 1 {
				g.sy = max(lengthOf(v[1:2]).or(0, 0), 0)
			}
		}
	}
	col := func(c *box, at int) int {
		n := min(max(spanAttr(c, "span", maxColumns), 1), maxColumns-at)
		for range n {
			x := column{fixed: none, collapsed: c.s.collapse}
			if c.s.width.percent() {
				x.pct = min(max(c.s.width.pct/100, 0), 1)
			} else if v, ok := c.s.width.resolve(none); ok {
				x.fixed = max(v, 0)
			}
			g.cols = append(g.cols, x)
		}
		g.colBoxes = append(g.colBoxes, colBox{c, at, n})
		return at + n
	}
	at := 0
	for _, k := range t.kids {
		switch {
		case k.kind == kCaption:
			g.captions = append(g.captions, k)
		case k.kind == kCol && at < maxColumns:
			at = col(k, at)
		case k.kind == kColGroup && at < maxColumns:
			start, n := at, 0
			for _, c := range k.kids {
				if c.kind == kCol && at < maxColumns {
					at = col(c, at)
					n++
				}
			}
			if n == 0 {
				at = col(k, at)
			} else {
				g.colBoxes = append(g.colBoxes, colBox{k, start, at - start})
			}
		}
	}
	width := len(g.cols)
	var taken []int // the row where each column is free again
	// The first header group goes first and the first footer group last.
	var head, foot *box
	var body []*box
	for _, k := range t.kids {
		switch {
		case k.kind != kRowGroup:
		case k.s.display == dHeaderGroup && head == nil:
			head = k
		case k.s.display == dFooterGroup && foot == nil:
			foot = k
		default:
			body = append(body, k)
		}
	}
	if head != nil {
		body = append([]*box{head}, body...)
	}
	if foot != nil {
		body = append(body, foot)
	}
	for _, group := range body {
		g.groups = append(g.groups, group)
		var rows []*box
		for _, r := range group.kids {
			if r.kind == kRow {
				rows = append(rows, r)
			}
		}
		first := len(g.rows)
		clear(taken)
		for i, r := range rows {
			ri := first + i
			g.rows = append(g.rows, r)
			at := 0
			for _, c := range r.kids {
				if c.kind != kCell {
					continue
				}
				l.step(1)
				for at < len(taken) && taken[at] > ri {
					at++
				}
				at = min(at, maxColumns-1)
				cs := min(max(spanAttr(c, "colspan", maxColumns), 1), maxColumns-at)
				rs := spanAttr(c, "rowspan", maxRowSpan)
				if rs == 0 || rs > len(rows)-i {
					rs = len(rows) - i
				}
				l.step(cs / 8)
				for len(taken) < at+cs {
					taken = append(taken, 0)
				}
				for k := at; k < at+cs; k++ {
					taken[k] = ri + rs
				}
				g.cells = append(g.cells, tableCell{b: c, row: ri, col: at, rows: rs, cols: cs})
				at += cs
				width = max(width, at)
			}
		}
	}
	for len(g.cols) < width {
		g.cols = append(g.cols, column{fixed: none, merged: true})
	}
	// A column that no cell starts in, and that no col element asked for,
	// takes no room.
	for i := range g.cells {
		g.cols[g.cells[i].col].merged = false
	}
	g.fixed = t.s.kw("table-layout") == "fixed" && !isAuto(t.s.width)
	if t.s.kw("border-collapse") == "collapse" {
		l.collapseBorders(t, g)
	} else {
		// A cell can come from a table where they do.
		for i := range g.cells {
			if b := g.cells[i].b; b.collapsed != nil {
				b.collapsed = nil
				b.reset()
			}
		}
	}
	return g
}

// collapseBorders gives each cell half of the widest border on each of its
// sides (CSS 2 §17.6.2). Styles and colors do not matter to geometry.
func (l *layouter) collapseBorders(t *box, g *grid) {
	rows, cols := len(g.rows), len(g.cols)
	// The widest border that wants each horizontal and vertical grid edge.
	type edge struct{ line, at int }
	h, v := map[edge]float64{}, map[edge]float64{}
	put := func(m map[edge]float64, line, at int, w float64) { m[edge{line, at}] = max(m[edge{line, at}], w) }
	for i := range g.cells {
		c := &g.cells[i]
		for x := c.col; x < c.col+c.cols; x++ {
			l.step(1)
			put(h, c.row, x, max(c.b.s.border[top], g.rows[c.row].s.border[top]))
			put(h, c.row+c.rows, x, max(c.b.s.border[bottom], g.rows[c.row+c.rows-1].s.border[bottom]))
		}
		for y := c.row; y < c.row+c.rows; y++ {
			l.step(1)
			put(v, c.col, y, c.b.s.border[left])
			put(v, c.col+c.cols, y, c.b.s.border[right])
		}
	}
	var outer edges
	for i := range g.cells {
		c := &g.cells[i]
		var half edges
		side := func(s int, m map[edge]float64, line, from, n int, atEdge bool) {
			w := 0.0
			for k := from; k < from+n; k++ {
				w = max(w, m[edge{line, k}])
			}
			if atEdge {
				w = max(w, t.s.border[s])
				outer[s] = max(outer[s], w/2)
			}
			half[s] = w / 2
		}
		side(top, h, c.row, c.col, c.cols, c.row == 0)
		side(bottom, h, c.row+c.rows, c.col, c.cols, c.row+c.rows >= rows)
		side(left, v, c.col, c.row, c.rows, c.col == 0)
		side(right, v, c.col+c.cols, c.row, c.rows, c.col+c.cols >= cols)
		if c.b.collapsed == nil || *c.b.collapsed != half {
			c.b.reset()
		}
		c.b.collapsed = &half
	}
	t.collapsed = &outer
}

// cellEdges returns the widths of a cell that are not content.
func (l *layouter) cellEdges(c *box, base float64) float64 {
	l.edges(c, base)
	return c.padding.horizontal() + c.border.horizontal()
}

// columns finds the intrinsic widths of the columns (CSS Tables 3 §3.8).
func (l *layouter) columns(g *grid) []column {
	cols := slices.Clone(g.cols)
	var spanning []*tableCell
	for i := range g.cells {
		c := &g.cells[i]
		if g.fixed && c.row > 0 {
			continue
		}
		if c.cols > 1 {
			spanning = append(spanning, c)
			continue
		}
		lo, hi, fixed, pct := l.cellWidths(c.b, g.fixed)
		x := &cols[c.col]
		x.lo, x.hi = max(x.lo, lo), max(x.hi, hi)
		if fixed >= 0 && (!g.fixed || x.fixed < 0) {
			x.fixed = max(x.fixed, fixed)
		}
		x.pct = max(x.pct, pct)
	}
	slices.SortStableFunc(spanning, func(a, b *tableCell) int { return cmp.Compare(a.cols, b.cols) })
	// A spanning cell's widths are shared among its columns the way a table
	// of its width would share them (§3.8.3).
	for _, c := range spanning {
		lo, hi, fixed, pct := l.cellWidths(c.b, g.fixed)
		if fixed >= 0 {
			hi = max(hi, fixed)
		}
		part := cols[c.col : c.col+c.cols]
		l.step(len(part))
		have, weight := 0.0, 0.0
		rest := 0
		for _, x := range part {
			have += x.pct
			if x.pct == 0 {
				weight += x.hi
				rest++
			}
		}
		if extra := pct - have; extra > 0 {
			for i := range part {
				if x := &part[i]; x.pct == 0 {
					if weight > 0 {
						x.pct = extra * x.hi / weight
					} else {
						x.pct = extra / float64(rest)
					}
				}
			}
		}
		gaps := g.sx * float64(c.cols-1)
		low := distributeColumns(part, max(lo-gaps, 0))
		high := distributeColumns(part, max(hi-gaps, 0))
		for i := range part {
			part[i].lo, part[i].hi = max(part[i].lo, low[i]), max(part[i].hi, high[i], low[i])
		}
	}
	total := 0.0
	for i := range cols {
		x := &cols[i]
		if x.fixed >= 0 {
			x.hi = max(x.fixed, x.lo)
		}
		if g.fixed {
			x.lo = max(x.fixed, 0)
			x.hi = x.lo
		}
		x.hi = max(x.hi, x.lo)
		// The percentages add up to 100% at most.
		x.pct = max(min(x.pct, 1-total), 0)
		total += x.pct
		if x.collapsed || x.merged {
			*x = column{fixed: none, collapsed: x.collapsed, merged: x.merged}
		}
	}
	return cols
}

// cellWidths returns the intrinsic border box widths of a cell, and its
// specified width or percentage.
func (l *layouter) cellWidths(c *box, fixedLayout bool) (lo, hi, fixed, pct float64) {
	keep, border, padding := c.margin, c.border, c.padding
	defer func() { c.margin, c.border, c.padding = keep, border, padding }()
	pb := l.cellEdges(c, 0)
	fixed = none
	if !fixedLayout {
		a, z := l.intrinsic(c)
		lo, hi = a+pb, z+pb
		if c.s.noWrap {
			lo = hi
		}
	}
	s := c.s
	fitContent := func(n length) (float64, bool) {
		if n.kind != lFitContent || n.fit == nil {
			return 0, false
		}
		arg, ok := sized(*n.fit, none, pb, s.borderBox)
		if !ok {
			return 0, false
		}
		return min(hi, max(lo, arg)), true
	}
	if s.width.percent() {
		pct = min(max(s.width.pct/100, 0), 1)
	} else if v, ok := sized(s.width, none, pb, s.borderBox); ok {
		// A cell is at least as wide as its content.
		fixed = max(v, lo)
		hi = fixed
	}
	if v, ok := sized(s.minW, none, pb, s.borderBox); ok && !s.minW.percent() {
		lo, hi = max(lo, v), max(hi, v)
	} else if v, ok := fitContent(s.minW); ok {
		lo, hi = max(lo, v), max(hi, v)
	}
	if v, ok := sized(s.maxW, none, pb, s.borderBox); ok && !s.maxW.percent() {
		hi = max(lo, min(hi, v))
	} else if v, ok := fitContent(s.maxW); ok {
		hi = max(lo, min(hi, v))
	}
	return
}

// outerWidth is what the table's own borders, padding and spacing take.
func (l *layouter) outerWidth(t *box, g *grid, base float64) float64 {
	l.edges(t, base)
	pb := t.padding.horizontal() + t.border.horizontal()
	n := 0
	for _, x := range g.cols {
		if !x.collapsed && !x.merged {
			n++
		}
	}
	if len(g.cols) > 0 {
		pb += g.sx * float64(n+1)
	}
	return pb
}

// tableIntrinsic returns the intrinsic widths of a table's content box.
func (l *layouter) tableIntrinsic(t *box) (lo, hi float64) {
	margin, border, padding := t.margin, t.border, t.padding
	defer func() { t.margin, t.border, t.padding = margin, border, padding }()
	g := l.grid(t)
	cols := l.columns(g)
	extra := l.outerWidth(t, g, 0) - t.padding.horizontal() - t.border.horizontal()
	rest, pct := 0.0, 0.0
	for _, x := range cols {
		lo += x.lo
		hi += x.hi
		if x.pct > 0 {
			pct += x.pct
		} else {
			rest += x.hi
		}
	}
	// Percentage columns ask for a table wide enough to give them their
	// content.
	for _, x := range cols {
		if x.pct > 0 {
			hi = max(hi, x.hi/x.pct)
		}
	}
	switch {
	case pct > 0 && pct < 1:
		hi = max(hi, rest/(1-pct))
	case pct >= 1 && rest > 0:
		hi = limit
	}
	lo, hi = lo+extra, min(hi+extra, limit)
	for _, c := range g.captions {
		a, _ := l.contribution(c)
		lo, hi = max(lo, a), max(hi, a)
	}
	return lo, hi
}

// tableWidth is the used border box width of a table (CSS Tables 3 §3.9).
func (l *layouter) tableWidth(t *box, cbW, avail float64) float64 {
	s := t.s
	lo, hi := l.intrinsic(t)
	// Collapsed borders are known once the grid is.
	l.edges(t, cbW)
	pb := t.padding.horizontal() + t.border.horizontal()
	lo, hi = lo+pb, hi+pb
	w, ok := sized(s.width, cbW, pb, s.borderBox)
	if !ok {
		switch s.width.kind {
		case lMinContent:
			w = lo
		case lMaxContent:
			w = hi
		case lStretch:
			w = avail - t.margin.horizontal()
		default:
			w = min(avail-t.margin.horizontal(), hi)
		}
	}
	if v, ok := sized(s.maxW, cbW, pb, s.borderBox); ok {
		w = min(w, v)
	}
	if v, ok := sized(s.minW, cbW, pb, s.borderBox); ok {
		w = max(w, v)
	}
	return clamp(max(w, lo))
}

// distributeColumns gives the columns widths that add up to width.
func distributeColumns(cols []column, width float64) []float64 {
	// Four guesses, from the narrowest to the widest: minimum widths, then
	// percentages, then specified widths, then maximum widths.
	var guess [4][]float64
	var sums [4]float64
	for k := range guess {
		guess[k] = make([]float64, len(cols))
		for i, x := range cols {
			w := x.lo
			switch {
			case k > 0 && x.pct > 0:
				w = max(x.lo, x.pct*width)
			case k == 2 && x.fixed >= 0, k == 3:
				w = x.hi
			}
			guess[k][i] = w
			sums[k] += w
		}
	}
	if width <= sums[0] {
		return guess[0]
	}
	for k := range 3 {
		if width <= sums[k+1] {
			f := 0.0
			if d := sums[k+1] - sums[k]; d > 0 {
				f = (width - sums[k]) / d
			}
			for i := range cols {
				guess[k][i] += (guess[k+1][i] - guess[k][i]) * f
			}
			return guess[k]
		}
	}
	// There is room to spare: it goes to the auto columns by their content,
	// else to the specified ones, else to the percentages.
	out := guess[3]
	extra := width - sums[3]
	weights := []func(column) float64{
		func(x column) float64 {
			if x.pct == 0 && x.fixed < 0 {
				return x.hi
			}
			return 0
		},
		func(x column) float64 {
			if x.pct == 0 && x.fixed < 0 {
				return 1
			}
			return 0
		},
		func(x column) float64 {
			if x.pct == 0 {
				return max(x.fixed, 0)
			}
			return 0
		},
		func(x column) float64 { return x.pct },
		func(x column) float64 {
			if x.collapsed || x.merged {
				return 0
			}
			return 1
		},
	}
	for _, weight := range weights {
		total := 0.0
		for _, x := range cols {
			total += weight(x)
		}
		if total > 0 {
			for i, x := range cols {
				out[i] += extra * weight(x) / total
			}
			break
		}
	}
	return out
}

// table lays out a table box of width t.w and returns its border box height
// (CSS 2 §17.5).
func (l *layouter) table(t *box, in input, measure bool) float64 {
	g := l.grid(t)
	cols := l.columns(g)
	extra := l.outerWidth(t, g, in.cbW)
	widths := distributeColumns(cols, max(t.w-extra, 0))

	// Columns, from the left, or from the right.
	xs := make([]float64, len(cols)+1)
	x := t.border[left] + t.padding[left] + g.sx
	for i, w := range widths {
		xs[i] = x
		if !cols[i].collapsed && !cols[i].merged {
			x += w + g.sx
		}
	}
	xs[len(cols)] = x
	spanWidth := func(c *tableCell) float64 {
		w := 0.0
		for i := c.col; i < c.col+c.cols; i++ {
			w += widths[i]
			if i > c.col && !cols[i].collapsed && !cols[i].merged {
				w += g.sx
			}
		}
		return w
	}
	placeX := func(first int, w float64) float64 {
		if t.s.rtl {
			start := t.border[left] + t.padding[left]
			return start + xs[len(cols)] - xs[first] - w
		}
		return xs[first]
	}
	gridW := max(t.w-t.border.horizontal()-t.padding.horizontal(), 0)

	y := 0.0
	caption := func(c *box) {
		l.edges(c, t.w)
		w := l.borderWidth(c, t.w, none, t.w, false)
		keep := c.margin
		l.layout(c, input{t.w, none, w, none, false}, nil, 0, 0, measure)
		c.margin = keep
		c.x, c.y = c.margin[left], y+c.margin[top]
		y = c.y + c.h + c.margin[bottom]
	}
	for _, c := range g.captions {
		if c.s.kw("caption-side") != "bottom" {
			caption(c)
		}
	}

	// Row heights.
	heights := make([]float64, len(g.rows))
	ascents := make([]float64, len(g.rows))
	descents := make([]float64, len(g.rows))
	for i := range g.cells {
		c := &g.cells[i]
		l.step(1)
		w := spanWidth(c)
		l.edges(c.b, gridW)
		l.layout(c.b, input{gridW, none, w, none, true}, nil, 0, 0, true)
		pb := c.b.padding.vertical() + c.b.border.vertical()
		c.content = c.b.h
		h := c.content
		if v, ok := sized(c.b.s.height, none, pb, c.b.s.borderBox); ok {
			h = max(h, v)
		}
		c.ascent = c.content - c.b.padding[bottom] - c.b.border[bottom]
		if c.b.hasBase {
			c.ascent = c.b.firstBase
		}
		switch c.b.s.valign {
		case "top", "middle", "bottom":
		default:
			c.baseline = true
		}
		if c.rows == 1 {
			if c.baseline {
				ascents[c.row] = max(ascents[c.row], c.ascent)
				descents[c.row] = max(descents[c.row], h-c.ascent)
			}
			heights[c.row] = max(heights[c.row], h)
		}
		c.wanted = h
	}
	tableH, hasHeight := in.h, in.h >= 0
	pbv := t.padding.vertical() + t.border.vertical()
	if !hasHeight {
		tableH, hasHeight = sized(t.s.height, in.cbH, pbv, t.s.borderBox)
	}
	for i, r := range g.rows {
		heights[i] = max(heights[i], ascents[i]+descents[i])
		base := float64(none)
		if hasHeight {
			base = tableH
		}
		if v, ok := r.s.height.resolve(base); ok {
			heights[i] = max(heights[i], v)
		}
	}
	for i := range g.cells {
		c := &g.cells[i]
		if c.rows == 1 {
			continue
		}
		have := g.sy * float64(c.rows-1)
		for r := c.row; r < c.row+c.rows; r++ {
			have += heights[r]
		}
		l.step(c.rows)
		if c.wanted > have {
			grow(heights[c.row:c.row+c.rows], c.wanted-have)
		}
	}
	// A row group taller than its rows shares the rest among them.
	at := 0
	for _, grp := range g.groups {
		n := 0
		for _, r := range grp.kids {
			if r.kind == kRow {
				n++
			}
		}
		if v, ok := grp.s.height.resolve(none); ok && n > 0 {
			have := g.sy * float64(n-1)
			for _, h := range heights[at : at+n] {
				have += h
			}
			if v > have {
				grow(heights[at:at+n], v-have)
			}
		}
		at += n
	}
	for i, r := range g.rows {
		if r.s.collapse {
			heights[i] = 0
		}
	}
	// A taller table shares the rest among its rows.
	if hasHeight && len(heights) > 0 {
		used := y + pbv + g.sy*float64(len(heights)+1)
		for _, h := range heights {
			used += h
		}
		for _, c := range g.captions {
			if c.s.kw("caption-side") == "bottom" {
				l.edges(c, t.w)
				l.layout(c, input{t.w, none, l.borderWidth(c, t.w, none, t.w, false), none, false}, nil, 0, 0, true)
				used += c.h + c.margin.vertical()
			}
		}
		if tableH > used {
			grow(heights, tableH-used)
		}
	}

	gridTop := y
	y += t.border[top] + t.padding[top]
	ys := make([]float64, len(g.rows)+1)
	if len(g.rows) > 0 {
		y += g.sy
	}
	for i := range g.rows {
		ys[i] = y
		if !g.rows[i].s.collapse {
			y += heights[i] + g.sy
		}
	}
	ys[len(g.rows)] = y
	t.hasBase = false
	for i := range g.cells {
		c := &g.cells[i]
		h := g.sy * float64(c.rows-1)
		for r := c.row; r < c.row+c.rows; r++ {
			h += heights[r]
		}
		if g.rows[c.row].s.collapse && c.rows == 1 {
			h = 0
		}
		w := spanWidth(c)
		auto := c.content
		l.layout(c.b, input{gridW, h, w, h, false}, nil, 0, 0, measure)
		c.b.margin = edges{}
		shift := 0.0
		switch {
		case c.baseline && c.rows == 1:
			shift = ascents[c.row] - c.ascent
		case c.b.s.valign == "middle":
			shift = (h - auto) / 2
		case c.b.s.valign == "bottom":
			shift = h - auto
		}
		c.b.shift = max(shift, 0)
		c.b.x, c.b.y = placeX(c.col, w), ys[c.row]
		if c.row == 0 && !t.hasBase && c.baseline {
			t.firstBase, t.lastBase, t.hasBase = ys[0]+ascents[0], ys[0]+ascents[0], true
		}
	}

	// Rows, row groups and columns have rectangles too.
	rowW := max(xs[len(cols)]-g.sx-xs[0], 0)
	if len(cols) == 0 {
		rowW = gridW
		xs[0] = t.border[left] + t.padding[left]
	}
	for i, r := range g.rows {
		l.edges(r, gridW)
		r.margin, r.border, r.padding = edges{}, edges{}, edges{}
		r.x, r.y, r.w, r.h = xs[0], ys[i], rowW, heights[i]
		l.relative(r, gridW, none)
	}
	for _, grp := range g.groups {
		grp.margin, grp.border, grp.padding = edges{}, edges{}, edges{}
		grp.x, grp.y, grp.w, grp.h = xs[0], gridTop+t.border[top]+t.padding[top]+g.sy, rowW, 0
		var first, last *box
		for _, r := range grp.kids {
			if r.kind == kRow {
				if first == nil {
					first = r
				}
				last = r
			}
		}
		switch {
		case first != nil:
			grp.y, grp.h = first.y, last.y+last.h-first.y
		case len(g.rows) == 0:
			// Without rows, a group takes the height of the table.
			grp.h = grp.s.height.or(none, 0)
			if hasHeight {
				grp.h, hasHeight = max(grp.h, tableH-pbv), false
				y = max(y, grp.y+grp.h)
			}
		}
	}
	for _, c := range g.colBoxes {
		b := c.b
		b.margin, b.border, b.padding = edges{}, edges{}, edges{}
		w := xs[c.first+c.count] - xs[c.first] - g.sx
		b.x, b.y, b.w, b.h = placeX(c.first, max(w, 0)), ys[0], max(w, 0), max(ys[len(g.rows)]-g.sy-ys[0], 0)
	}

	bottomY := y + t.padding[bottom] + t.border[bottom]
	if len(g.rows) == 0 && hasHeight {
		bottomY = max(bottomY, gridTop+tableH)
	}
	y = bottomY
	for _, c := range g.captions {
		if c.s.kw("caption-side") == "bottom" {
			caption(c)
		}
	}
	var static func(kids []*box)
	static = func(kids []*box) {
		for _, k := range kids {
			switch {
			case k.kind == kText:
			case k.s.outOfFlow():
				k.staticX, k.staticY = t.border[left]+t.padding[left], gridTop+t.border[top]+t.padding[top]
			case k.kind == kRowGroup || k.kind == kRow:
				static(k.kids)
			}
		}
	}
	static(t.kids)
	return clamp(max(y, 0))
}

// grow adds extra to the sizes in proportion, or equally if all are zero.
func grow(sizes []float64, extra float64) {
	total := 0.0
	for _, s := range sizes {
		total += s
	}
	for i := range sizes {
		if total > 0 {
			sizes[i] += extra * sizes[i] / total
		} else {
			sizes[i] += extra / float64(len(sizes))
		}
	}
}
