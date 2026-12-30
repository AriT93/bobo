package layout

import (
	"math"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
)

// CSS Grid §5.4. Keep a bounded window of the implicit grid.
const gridLimit = 10000

type gridLayout struct {
	ascent, descent map[baselineGroup]float64
	inline          map[baselineGroup]float64
	axis            [2]*gridAxis // columns, then rows
	items           []*gridItem
	absolute        map[*box]*gridItem
}

type gridAxis struct {
	revision           int
	parent             *gridAxis
	span               gridSpan
	explicit, implicit []gridTrack
	names              map[string][]int
	explicitNames      map[int][]string
	first, end         int
	tracks             []gridTrack
	gap, size          float64
	align              string
	safe, rtl          bool
}

type gridTrack struct {
	min, max               length
	fr                     float64
	fit                    length
	fold, collapsed        bool
	sized                  bool
	base, growth, pos, gap float64
}

type gridSpan struct {
	start, end    int
	auto, autoEnd bool
}

func (s gridSpan) automatic() bool { return s.auto && s.autoEnd }

func (s gridSpan) count() int { return s.end - s.start }

type gridItem struct {
	parent                  [2]*gridAxis
	box                     *box
	span                    [2]gridSpan
	width, height, baseline float64
	transferred             float64
	align, justify          string
}

// A baseline on the inline axis uses the item's synthesized edge.
// Items with a margin need a shim to align their border edges.
func (it *gridItem) inlineBaseline() bool {
	return (it.justify == "baseline" || it.justify == "first baseline" || it.justify == "last baseline") &&
		!isAuto(it.box.s.margin[left]) && !isAuto(it.box.s.margin[right])
}

func (it *gridItem) baselineAligned() bool {
	return (it.align == "baseline" || it.align == "first baseline" || it.align == "last baseline") && !isAuto(it.box.s.margin[top]) && !isAuto(it.box.s.margin[bottom])
}

type baselineGroup struct {
	line int
	last bool
}

func (s gridSpan) baselineGroup(how string) baselineGroup {
	if how == "last baseline" {
		return baselineGroup{s.end, true}
	}
	return baselineGroup{s.start, false}
}

func trackSize(v property.Value) gridTrack {
	t := gridTrack{min: lengthOf(v), max: lengthOf(v)}
	if len(v) == 0 {
		return t
	}
	it := v[0]
	if it.Str == "minmax" && len(it.Args) >= 3 {
		t.min = lengthOf(it.Args)
		v = it.Args[2:]
		t.max = lengthOf(v)
	} else if it.Str == "fit-content" {
		t.min, t.max = length{}, length{kind: lMaxContent}
		t.fit = lengthOf(it.Args)
	}
	if v[0].Str == "fr" {
		t.fr = max(0, clamp(v[0].Num))
		t.max = length{kind: lContent}
		if it.Str == "fr" {
			t.min = length{}
		}
	}
	return t
}

func (a *gridAxis) name(name string, line int) {
	if a.names == nil {
		a.names = make(map[string][]int)
	}
	list := a.names[name]
	if len(list) == 0 || list[len(list)-1] != line {
		a.names[name] = append(list, line)
	}
}

// CSS Grid §7.2.3. Count repeats using the definite maximum, or the
// minimum when the maximum is indefinite. Floor each repeated track at 1px.
func (l *layouter) template(a *gridAxis, v property.Value, minimum, maximum float64) {
	if len(v) == 0 || v[0].Str == "subgrid" || v[0].Str == "none" || v[0].Str == "masonry" {
		return
	}
	base := a.size
	if base < 0 {
		base = maximum
	}
	if base < 0 && minimum > 0 {
		base = minimum
	}
	var fixed float64
	var repeated float64
	for _, it := range v {
		list := property.Value{it}
		count := 1
		auto := false
		if it.Str == "repeat" && len(it.Args) > 2 {
			list = it.Args[2:]
			auto = it.Args[0].Kind != property.Number
			count = min(gridLimit, int(clamp(it.Args[0].Num)))
		}
		for _, part := range list {
			if part.Kind == property.Brackets {
				continue
			}
			t := trackSize(property.Value{part})
			lo := t.min.or(base, 0)
			w := max(lo, t.max.or(base, 0))
			if auto {
				repeated += max(w, 1) + a.gap
			} else {
				fixed += float64(count) * (w + a.gap)
			}
		}
	}
	repeats := 1
	if repeated > 0 {
		if a.size >= 0 {
			repeats = max(1, int(math.Floor((a.size+a.gap-fixed)/repeated)))
		} else if maximum >= 0 {
			repeats = max(1, int(math.Floor((maximum+a.gap-fixed)/repeated)))
		} else if minimum > 0 {
			repeats = max(1, int(math.Ceil((minimum+a.gap-fixed)/repeated)))
		}
	}
	add := func(list property.Value, fold bool) {
		l.step(len(list))
		for _, it := range list {
			if it.Kind == property.Brackets {
				l.step(len(it.Args))
				for _, n := range it.Args {
					line := len(a.explicit)
					a.name(n.Str, line)
					if a.explicitNames == nil {
						a.explicitNames = map[int][]string{}
					}
					a.explicitNames[line] = append(a.explicitNames[line], n.Str)
				}
			} else if len(a.explicit) < gridLimit {
				t := trackSize(property.Value{it})
				t.fold = fold
				a.explicit = append(a.explicit, t)
			}
		}
	}
	for _, it := range v {
		if it.Str != "repeat" || len(it.Args) < 3 {
			add(property.Value{it}, false)
			continue
		}
		count := repeats
		if it.Args[0].Kind == property.Number {
			count = int(clamp(it.Args[0].Num))
		}
		for range min(count, gridLimit) {
			if len(a.explicit) >= gridLimit {
				break
			}
			add(it.Args[2:], it.Args[0].Str == "auto-fit")
		}
	}
}

func (l *layouter) gridAxes(b *box, cw, ch, cbW, cbH float64) *gridLayout {
	g := &gridLayout{}
	for row := range 2 {
		dim, alignment, size, minimum := "column", "justify-content", cw, b.s.minW
		if row == 1 {
			dim, alignment, size, minimum = "row", "align-content", ch, b.s.minH
		}
		maximum := b.s.maxW
		pb := b.padding.horizontal() + b.border.horizontal()
		if row == 1 {
			maximum = b.s.maxH
			pb = b.padding.vertical() + b.border.vertical()
		}
		base := cbW
		if row == 1 {
			base = cbH
		}
		if row == 0 && size < 0 {
			_, border, padding := b.s.edges(cbW)
			pb = border.horizontal() + padding.horizontal()
		}
		minSize, _ := sized(minimum, base, pb, b.s.borderBox)
		maxSize, ok := sized(maximum, base, pb, b.s.borderBox)
		if !ok {
			maxSize = none
		} else {
			maxSize = max(0, maxSize-pb, minSize-pb)
		}
		a := &gridAxis{size: size, gap: b.gap(dim+"-gap", size), rtl: row == 0 && b.s.rtl}
		a.align = b.s.lastWord(alignment)
		a.safe = strings.HasPrefix(b.s.value(alignment).String(), "safe ")
		v := b.s.value("grid-template-" + dim + "s")
		if b.subgrid != nil && b.subgrid.parent[row] != nil {
			l.inheritTracks(a, b, row, v)
		} else {
			l.template(a, v, max(0, minSize-pb), maxSize)
		}
		implicit := b.s.value("grid-auto-" + dim + "s")
		l.step(len(implicit))
		for _, it := range implicit {
			a.implicit = append(a.implicit, trackSize(property.Value{it}))
		}
		if len(a.implicit) == 0 {
			a.implicit = []gridTrack{{}}
		}
		g.axis[row] = a
	}
	// §7.3. Named areas add explicit tracks and implicit line names.
	areas := b.s.value("grid-template-areas")
	if areas.Keyword() != "none" {
		type bounds struct{ x, y, right, bottom int }
		named := map[string]bounds{}
		width := 0
		for y, row := range areas {
			l.step(len(row.Str))
			fields := strings.Fields(row.Str)
			width = len(fields)
			for x, name := range fields {
				if name == "." {
					continue
				}
				r, ok := named[name]
				if !ok {
					r.x, r.y = x, y
				}
				r.right, r.bottom = x+1, y+1
				named[name] = r
			}
		}
		for name, r := range named {
			g.axis[0].name(name+"-start", r.x)
			g.axis[0].name(name+"-end", r.right)
			g.axis[1].name(name+"-start", r.y)
			g.axis[1].name(name+"-end", r.bottom)
		}
		for row, n := range []int{width, len(areas)} {
			a := g.axis[row]
			start := len(a.explicit)
			for a.parent == nil && len(a.explicit) < min(n, gridLimit) {
				a.explicit = append(a.explicit, a.implicit[(len(a.explicit)-start)%len(a.implicit)])
			}
		}
	}
	for _, a := range g.axis {
		a.end = len(a.explicit)
		for name, list := range a.names {
			slices.Sort(list)
			a.names[name] = slices.Compact(list)
		}
	}
	return g
}

type gridLine struct {
	name       string
	n          int
	span, auto bool
}

func readLine(v property.Value) gridLine {
	line := gridLine{auto: len(v) == 0 || v.Keyword() == "auto"}
	for _, it := range v {
		switch it.Kind {
		case property.Number:
			line.n = max(-gridLimit, min(gridLimit, int(clamp(it.Num))))
		case property.Ident:
			line.name = it.Str
		case property.Keyword:
			line.span = it.Str == "span"
		}
	}
	return line
}

// §8.3. Search away from the opposite edge. Outside the explicit grid
// every implicit line has the requested name.
func (a *gridAxis) line(v gridLine, from, dir int) int {
	n := max(1, int(math.Abs(float64(v.n))))
	if v.name == "" {
		return from + dir*n
	}
	lines := a.names[v.name]
	i, _ := slices.BinarySearch(lines, from)
	if dir > 0 {
		for i < len(lines) && lines[i] <= from {
			i++
		}
		if i+n <= len(lines) {
			return lines[i+n-1]
		}
		return max(from, len(a.explicit)) + n - (len(lines) - i)
	}
	if i >= n {
		return lines[i-n]
	}
	return min(from, 0) - n + i
}

func (a *gridAxis) definite(v gridLine, suffix string) int {
	if v.name != "" && v.n == 0 {
		if names := a.names[v.name+suffix]; len(names) > 0 {
			return names[0]
		}
	}
	if v.n < 0 {
		return a.line(v, len(a.explicit)+1, -1)
	}
	return a.line(v, -1, 1)
}

// §8.3.1. Drop the second of two spans, and discard a name on a span
// without a definite opposite edge.
func (a *gridAxis) resolve(s *sty, dim string) gridSpan {
	start := readLine(s.value("grid-" + dim + "-start"))
	end := readLine(s.value("grid-" + dim + "-end"))
	if start.span && end.span {
		end = gridLine{auto: true}
	}
	if (start.auto || start.span) && (end.auto || end.span) {
		n := max(1, start.n, end.n)
		if start.name != "" || end.name != "" {
			n = 1
		}
		return gridSpan{end: n, auto: true, autoEnd: true}
	}
	var x, y int
	if !start.auto && !start.span {
		x = a.definite(start, "-start")
	}
	if !end.auto && !end.span {
		y = a.definite(end, "-end")
	}
	if start.auto || start.span {
		x = a.line(start, y, -1)
	}
	if end.auto || end.span {
		y = a.line(end, x, 1)
	}
	if x > y {
		x, y = y, x
	}
	x = max(-gridLimit, min(gridLimit-1, x))
	y = min(gridLimit, max(x+1, y))
	return gridSpan{x, y, start.auto, end.auto}
}

func (a *gridAxis) extend(s gridSpan) {
	if a.parent == nil && !s.automatic() {
		a.first = min(a.first, s.start)
		a.end = max(a.end, s.end)
	}
}

func (l *layouter) gridPlace(b *box, cw, ch, cbW, cbH float64) *gridLayout {
	g := l.gridAxes(b, cw, ch, cbW, cbH)
	flow := b.s.value("grid-auto-flow").String()
	major := 1
	if strings.Contains(flow, "column") {
		major = 0
	}
	minor := 1 - major
	dense := strings.Contains(flow, "dense")
	a, z := g.axis[major], g.axis[minor]
	for _, c := range orderedItems(b) {
		l.step(1)
		item := &gridItem{box: c}
		for i, dim := range []string{"column", "row"} {
			axis := g.axis[i]
			item.span[i] = axis.resolve(c.s, dim)
			if c.subgrids(dim) {
				item.parent[i] = axis
				if item.span[i].automatic() && item.span[i].count() == 1 {
					lines := subgridLines(c.s.value("grid-template-" + dim + "s"))
					item.span[i].end = min(gridLimit, max(1, lines-1))
				}
			}
			if axis.parent != nil {
				s := &item.span[i]
				s.start = min(max(0, s.start), axis.end-1)
				s.end = min(max(s.start+1, s.end), axis.end)
			}
			axis.extend(item.span[i])
		}
		g.items = append(g.items, item)
	}
	// §8.5. Place definite items first, then those locked to a row,
	// then advance the cursor for the remaining items.
	occupied := map[int][]gridSpan{}
	mark := func(y, x gridSpan) {
		l.step(y.count())
		for r := y.start; r < y.end; r++ {
			occupied[r] = append(occupied[r], x)
		}
	}
	free := func(y, x, w, h int) int {
		next := x
		for r := y; r < y+h; r++ {
			l.step(len(occupied[r]))
			for _, s := range occupied[r] {
				if s.start < x+w && s.end > x {
					next = max(next, s.end)
				}
			}
		}
		return next
	}
	for _, it := range g.items {
		y, x := it.span[major], it.span[minor]
		if !y.automatic() && !x.automatic() {
			mark(y, x)
		}
	}
	cursor := map[int]int{}
	for _, it := range g.items {
		y, x := it.span[major], it.span[minor]
		if y.automatic() || !x.automatic() {
			continue
		}
		w := x.count()
		col := z.first
		if !dense {
			if last, ok := cursor[y.start]; ok {
				col = max(col, last)
			}
		}
		for col < z.bound()-w {
			next := free(y.start, col, w, y.count())
			if next == col {
				break
			}
			col = next
		}
		col = min(col, z.bound()-w)
		x = gridSpan{start: col, end: col + w}
		it.span[minor] = x
		cursor[y.start] = x.end
		z.extend(x)
		mark(y, x)
	}
	for _, it := range g.items {
		x := it.span[minor]
		if x.automatic() && z.parent == nil {
			z.end = max(z.end, z.first+x.count())
		}
	}
	row, col := a.first, z.first
	for _, it := range g.items {
		y, x := it.span[major], it.span[minor]
		if !y.automatic() {
			continue
		}
		if dense {
			row, col = a.first, z.first
		}
		w, h := x.count(), y.count()
		if !x.automatic() {
			if col > x.start {
				row++
			}
			col = x.start
		}
		for row < a.bound()-h {
			if col+w > z.end {
				row++
				col = z.first
				continue
			}
			next := free(row, col, w, h)
			if next == col {
				break
			}
			if x.automatic() {
				col = next
			} else {
				row++
			}
		}
		row = min(row, a.bound()-h)
		col = min(col, z.end-w)
		y = gridSpan{start: row, end: row + h}
		x = gridSpan{start: col, end: col + w}
		it.span[major], it.span[minor] = y, x
		a.extend(y)
		mark(y, x)
	}
	for i := range 2 {
		axis := g.axis[i]
		l.step(axis.end - axis.first)
		for j := axis.first; j < axis.end; j++ {
			n := len(axis.implicit)
			t := axis.implicit[((j%n)+n)%n]
			if j >= 0 && j < len(axis.explicit) {
				t = axis.explicit[j]
			} else if j >= len(axis.explicit) {
				t = axis.implicit[(j-len(axis.explicit))%n]
			}
			t.collapsed = t.fold
			axis.tracks = append(axis.tracks, t)
		}
		for _, it := range g.items {
			span := it.span[i]
			l.step(span.count())
			for j := span.start; j < span.end; j++ {
				axis.tracks[j-axis.first].collapsed = false
			}
		}
		if axis.parent != nil {
			axis.positionSubgrid(b, i)
		}
	}
	return g
}

func (a *gridAxis) rangeOf(s gridSpan) []gridTrack {
	return a.tracks[s.start-a.first : s.end-a.first]
}

func (a *gridAxis) area(s gridSpan) (float64, float64) {
	tracks := a.rangeOf(s)
	first, last := tracks[0], tracks[len(tracks)-1]
	size := max(0, last.pos+last.base-first.pos)
	if a.rtl {
		return a.size - first.pos - size, size
	}
	return first.pos, size
}

func (a *gridAxis) used() string {
	if len(a.tracks) == 0 {
		return "none"
	}
	var out []string
	if a.parent != nil {
		out = append(out, "subgrid")
	}
	for i := a.first; i <= a.end; i++ {
		if n := a.explicitNames[i]; len(n) > 0 {
			out = append(out, "["+strings.Join(n, " ")+"]")
		} else if a.parent != nil {
			out = append(out, "[]")
		}
		if i < a.end && a.parent == nil {
			out = append(out, px(a.tracks[i-a.first].base))
		}
	}
	return strings.Join(out, " ")
}

// §11.2. The automatic minimum applies on an auto minimum track, except
// for scroll containers and spans across flexible tracks.
func (a *gridAxis) automatic(it *gridItem, axis int) bool {
	if it.box.s.scrolls() {
		return false
	}
	tracks := a.rangeOf(it.span[axis])
	auto := false
	for _, t := range tracks {
		if len(tracks) > 1 && t.fr > 0 {
			return false
		}
		auto = auto || t.min.kind == lAuto || a.size < 0 && t.min.percent()
	}
	return auto
}

// §6.6. An automatic minimum cannot force an item past a definite
// maximum on every track it spans.
func (a *gridAxis) fixedMax(s gridSpan) float64 {
	total := a.gap * float64(s.count()-1)
	for _, t := range a.rangeOf(s) {
		w, ok := t.max.resolve(a.size)
		if !ok {
			return limit
		}
		total += max(w, t.min.or(a.size, 0))
	}
	return total
}

type gridContribution struct {
	span        gridSpan
	min, lo, hi float64
	flexible    bool
	edge        bool
}

func (l *layouter) columnSizes(g *gridLayout, minimum bool) float64 {
	a := g.axis[0]
	if a.parent != nil {
		return a.size
	}
	return l.sizeTracks(a, l.columnContributions(g), minimum)
}

func (l *layouter) columnContributions(g *gridLayout) []gridContribution {
	a := g.axis[0]
	var sizes []gridContribution
	for _, it := range g.items {
		c := it.box
		if it.parent[0] != nil {
			l.edges(c, 0)
			sizes = append(sizes, l.subgridContributions(it, 0)...)
			continue
		}
		lo, hi := l.contribution(c)
		if a.parent != nil && g.axis[1].parent != nil && c.s.ratio > 0 && isAuto(c.s.width) {
			_, h := g.axis[1].area(it.span[1])
			l.edges(c, 0)
			if definite, ok := l.definiteHeight(c, h); ok {
				h = definite
			} else if gridAlign(c.parent, c, "align") == "stretch" {
				h = max(0, h-c.margin.vertical())
			} else {
				h = 0
			}
			it.transferred = l.fromRatio(c, h, true) + c.margin.horizontal()
		}
		lo, hi = max(lo, it.transferred), max(hi, it.transferred)
		m := lo
		if c.s.minW.kind != lAuto && !c.s.minW.percent() || !a.automatic(it, 0) {
			margin, border, padding := c.s.edges(0)
			pb := border.horizontal() + padding.horizontal()
			mn, _ := sized(c.s.minW, none, pb, c.s.borderBox)
			m = max(pb, mn) + margin.horizontal()
			if c.s.minW.kind == lMinContent || c.s.minW.kind == lMaxContent {
				m = lo
			}
			if _, ok := c.s.width.resolve(none); ok && c.s.minW.kind == lAuto {
				m = lo
			}
		}
		if c.s.minW.kind == lAuto && (isAuto(c.s.width) || c.s.width.percent()) {
			cap := a.fixedMax(it.span[0])
			margin, border, padding := c.s.edges(0)
			m = max(min(m, cap), margin.horizontal()+border.horizontal()+padding.horizontal())
		}
		sizes = append(sizes, gridContribution{span: it.span[0], min: m, lo: lo, hi: hi})
	}
	return sizes
}

func (l *layouter) gridIntrinsic(b *box, cbW float64) (float64, float64) {
	g := l.gridPlace(b, none, none, cbW, none)
	lo := l.columnSizes(g, true)
	g.axis[0].size = none
	hi := l.columnSizes(g, false)
	return lo, hi
}

// §11.5. Distribute an item's extra space among the tracks it crosses,
// freezing tracks that reach their growth limits.
func (l *layouter) grow(tracks []gridTrack, extra float64) {
	for extra > 0.000001 {
		l.step(len(tracks))
		count := 0
		for _, t := range tracks {
			if t.base < t.growth {
				count++
			}
		}
		if count == 0 {
			break
		}
		share := extra / float64(count)
		for i := range tracks {
			t := &tracks[i]
			d := min(share, t.growth-t.base)
			t.base += d
			extra -= d
		}
	}
}

// §11.7. Find the size of one fr, treating tracks with larger bases as
// inflexible. A sum of factors below one leaves some space unfilled.
func (l *layouter) fraction(tracks []gridTrack, room float64) float64 {
	factors := 0.0
	for _, t := range tracks {
		if t.fr == 0 {
			room -= t.base
		}
		factors += t.fr
	}
	fraction := max(0, room) / max(1, factors)
	for {
		l.step(len(tracks))
		fixed := 0.0
		remaining := room
		for _, t := range tracks {
			if t.fr == 0 {
				continue
			}
			if t.base > fraction*t.fr {
				remaining -= t.base
			} else {
				fixed += t.fr
			}
		}
		next := max(0, remaining) / max(1, fixed)
		if next >= fraction {
			return fraction
		}
		fraction = next
	}
}

// §11.5. Items of the same span see the same track sizes. Keep the
// largest increase requested for each track until the group is complete.
func (l *layouter) resolveTracks(a *gridAxis, items []gridContribution, minimum bool) {
	planned := make([]float64, len(a.tracks))
	for len(items) > 0 {
		n := 1
		for n < len(items) && items[n].flexible == items[0].flexible && (items[0].flexible || items[n].span.count() == items[0].span.count()) {
			n++
		}
		group := items[:n]
		items = items[n:]
		for phase := range 5 {
			if phase >= 3 && group[0].flexible {
				break
			}
			if phase == 4 && minimum {
				break
			}
			var changed []int
			for _, it := range group {
				span := a.rangeOf(it.span)
				l.step(len(span))
				need := it.min
				switch phase {
				case 0:
					if minimum {
						need = it.lo
					}
				case 1, 3:
					need = it.lo
				case 2, 4:
					need = it.hi
				}
				extra, weight, open := need, 0.0, 0.0
				for i, t := range span {
					if i > 0 {
						extra -= t.gap
					}
					extra -= t.base
					if phase >= 3 {
						extra += t.base - t.growth
					}
					weight += t.weight(a.size, phase, it.flexible)
					if !t.sized {
						open += t.weight(a.size, phase, it.flexible)
					}
				}
				if extra <= 0 || weight <= 0 {
					continue
				}
				// A shorter span can already have set a finite growth
				// limit, including zero. Grow the unbounded tracks first.
				if open > 0 {
					weight = open
				}
				for i, t := range span {
					if open > 0 && t.sized {
						continue
					}
					share := extra * t.weight(a.size, phase, it.flexible) / weight
					if phase >= 3 {
						share = min(share, max(0, t.fit.or(a.size, limit)-t.growth))
					}
					if share <= 0 {
						continue
					}
					idx := it.span.start - a.first + i
					if planned[idx] == 0 {
						changed = append(changed, idx)
					}
					planned[idx] = max(planned[idx], share)
				}
			}
			for _, idx := range changed {
				t := &a.tracks[idx]
				if phase >= 3 {
					t.growth += planned[idx]
				} else {
					t.base += planned[idx]
					t.growth = max(t.base, t.growth)
				}
				planned[idx] = 0
			}
		}
		for _, it := range group {
			if it.edge {
				continue
			}
			span := a.rangeOf(it.span)
			l.step(len(span))
			for i := range span {
				span[i].sized = true
			}
		}
	}
}

func (t gridTrack) weight(size float64, phase int, flexible bool) float64 {
	if phase >= 3 {
		if _, fixed := t.max.resolve(size); fixed || phase == 4 && t.max.kind == lMinContent {
			return 0
		}
		return 1
	}
	if _, fixed := t.min.resolve(size); fixed {
		return 0
	}
	if phase == 1 && t.min.kind != lMinContent && t.min.kind != lMaxContent || phase == 2 && t.min.kind != lMaxContent {
		return 0
	}
	if flexible {
		return t.fr
	}
	return 1
}

// §11.4–11.8. Initialize, resolve intrinsic sizes, maximize, expand
// flexible tracks and finally stretch auto maxima.
func (l *layouter) sizeTracks(a *gridAxis, items []gridContribution, minimum bool) float64 {
	tracks := a.tracks
	l.step(len(tracks))
	n := 0
	for i := range tracks {
		t := &tracks[i]
		t.base, t.growth, t.gap = 0, 0, 0
		t.sized = false
		if t.collapsed {
			t.fr = 0
			continue
		}
		if n > 0 {
			t.gap = a.gap
		}
		n++
		t.base = max(0, t.min.or(a.size, 0))
		t.growth = max(t.base, t.max.or(a.size, 0))
	}
	for i := range items {
		it := &items[i]
		for _, t := range a.rangeOf(it.span) {
			it.flexible = it.flexible || t.fr > 0
		}
	}
	slices.SortStableFunc(items, func(x, y gridContribution) int {
		if x.flexible != y.flexible {
			if x.flexible {
				return 1
			}
			return -1
		}
		return x.span.count() - y.span.count()
	})
	l.resolveTracks(a, items, minimum)
	room := a.size
	for _, t := range tracks {
		room -= t.gap + t.base
	}
	if a.size < 0 && !minimum {
		for i := range tracks {
			tracks[i].base = tracks[i].growth
		}
	} else if room > 0 {
		l.grow(tracks, room)
	}
	fraction := 0.0
	if a.size >= 0 {
		fraction = l.fraction(tracks, a.size-a.gap*float64(max(0, n-1)))
	} else if !minimum {
		for _, t := range tracks {
			if t.fr > 0 {
				fraction = max(fraction, t.base/max(1, t.fr))
			}
		}
		for _, it := range items {
			if it.flexible {
				fraction = max(fraction, l.fraction(a.rangeOf(it.span), it.hi-a.gap*float64(it.span.count()-1)))
			}
		}
	}
	total := 0.0
	stretch := 0
	for i := range tracks {
		t := &tracks[i]
		t.base = max(t.base, t.fr*fraction)
		total += t.base + t.gap
		if !t.collapsed && t.max.kind == lAuto {
			stretch++
		}
	}
	free := a.size - total
	if free > 0 && stretch > 0 && (a.align == "normal" || a.align == "stretch" || a.align == "") {
		for i := range tracks {
			t := &tracks[i]
			if !t.collapsed && t.max.kind == lAuto {
				t.base += free / float64(stretch)
			}
		}
		total = a.size
		free = 0
	}
	if a.size < 0 {
		a.size = total
		free = 0
	}
	how := a.align
	if a.rtl {
		if how == "left" {
			how = "end"
		} else if how == "right" {
			how = "start"
		}
	}
	if a.safe && free < 0 {
		how = "start"
	}
	lead, between := distribute(how, free, n, false)
	seen := false
	for i := range tracks {
		t := &tracks[i]
		if !t.collapsed && seen {
			lead += between
		}
		seen = seen || !t.collapsed
		lead += t.gap
		t.pos = lead
		lead += t.base
	}
	return total
}

func gridSelf(b, c *box, axis string) string {
	v := c.s.value(axis + "-self")
	if v.Keyword() == "auto" {
		v = b.s.value(axis + "-items")
	}
	return v.String()
}

func gridAlign(b, c *box, axis string) string {
	how := gridSelf(b, c, axis)
	if how == "normal" || how == "legacy" || how == "" {
		if c.kind == kReplaced || c.s.ratio > 0 && c.kind != kTable && (axis == "align" || !isAuto(c.s.height) && !c.s.height.percent()) {
			return "start"
		}
		return "stretch"
	}
	if how == "self-start" || how == "self-end" {
		start := how == "self-start"
		if axis == "justify" && b.s.rtl != c.s.rtl {
			start = !start
		}
		if start {
			return "start"
		}
		return "end"
	}
	return how
}

// §10. Auto margins absorb positive free space before self-alignment.
func gridOffset(c *box, how string, free float64, side, other int, rtl bool) float64 {
	before, after := isAuto(c.s.margin[side]), isAuto(c.s.margin[other])
	if !c.s.outOfFlow() && (before || after) {
		if free < 0 && rtl {
			return c.margin[side] + free
		}
		if free > 0 {
			if before && after {
				c.margin[side], c.margin[other] = free/2, free/2
			} else if before {
				c.margin[side] = free
			} else {
				c.margin[other] = free
			}
		}
		return c.margin[side]
	}
	if free < 0 && strings.HasPrefix(how, "safe ") {
		how = "start"
	}
	how = strings.TrimPrefix(strings.TrimPrefix(how, "safe "), "unsafe ")
	switch how {
	case "center":
		return c.margin[side] + free/2
	case "right":
		return c.margin[side] + free
	case "left":
		return c.margin[side]
	case "end", "flex-end", "last baseline":
		rtl = !rtl
	}
	if rtl {
		return c.margin[side] + free
	}
	return c.margin[side]
}

// During placement, inherited rows already have their sizes. When sizing
// an ancestor, collect contributions through every level of subgrid.
func (l *layouter) rowContributions(b *box, g *gridLayout, collect bool) []gridContribution {
	cols, rows := g.axis[0], g.axis[1]
	var sizes []gridContribution
	g.ascent, g.descent = map[baselineGroup]float64{}, map[baselineGroup]float64{}
	g.inline = map[baselineGroup]float64{}
	for _, it := range g.items {
		c := it.box
		_, w := cols.area(it.span[0])
		l.edges(c, w)
		it.align = gridAlign(b, c, "align")
		it.justify = gridAlign(b, c, "justify")
		if it.parent[0] != nil {
			it.justify = "stretch"
		}
		if it.parent[1] != nil {
			it.align = "stretch"
		}
		shrink := it.justify != "stretch" || isAuto(c.s.margin[left]) || isAuto(c.s.margin[right])
		it.width = l.borderWidth(c, w, none, w, shrink)
		if it.parent[0] != nil {
			it.width = max(w-c.margin.horizontal(), c.padding.horizontal()+c.border.horizontal())
		}
		if it.parent[0] == nil && isAuto(c.s.width) && !shrink && (c.s.ratio > 0 || c.kind == kReplaced) {
			pb := c.padding.horizontal() + c.border.horizontal()
			it.width = max(w-c.margin.horizontal(), pb)
			if mx, ok := sized(c.s.maxW, w, pb, c.s.borderBox); ok {
				it.width = min(it.width, mx)
			}
			if mn, ok := sized(c.s.minW, w, pb, c.s.borderBox); ok {
				it.width = max(it.width, mn)
			}
		}
		if it.inlineBaseline() {
			side := left
			if b.s.rtl {
				side = right
			}
			line := it.span[0].baselineGroup(it.justify)
			dist := c.margin[side]
			if b.s.rtl != line.last {
				dist += it.width
			}
			g.inline[line] = max(g.inline[line], dist)
		}
		if it.parent[1] != nil {
			if collect {
				sizes = append(sizes, l.subgridContributions(it, 1)...)
			}
			continue
		}
		l.gridItemLayout(it, input{w, none, it.width, none, false}, true)
		h := c.h + c.margin.vertical()
		if it.baselineAligned() {
			base := c.h
			if it.align == "last baseline" {
				base = lastBaseline(c)
			} else if c.hasBase {
				base = c.firstBase
			}
			it.baseline = base + c.margin[top]
			r := it.span[1].baselineGroup(it.align)
			g.ascent[r] = max(g.ascent[r], it.baseline)
			g.descent[r] = max(g.descent[r], h-it.baseline)
		}
		it.height = h
	}
	for _, it := range g.items {
		if it.parent[1] != nil {
			continue
		}
		h := it.height
		r := it.span[1].baselineGroup(it.align)
		if it.baselineAligned() {
			if r.last {
				h = it.baseline + g.descent[r]
			} else {
				h += g.ascent[r] - it.baseline
			}
		}
		m := h
		c := it.box
		if isAuto(c.s.height) || c.s.height.percent() {
			if !rows.automatic(it, 1) || !isAuto(c.s.minH) && !c.s.minH.percent() {
				pb := c.border.vertical() + c.padding.vertical()
				minH, _ := sized(c.s.minH, none, pb, c.s.borderBox)
				m = max(pb, minH) + c.margin.vertical()
			} else {
				shim := h - it.height
				m = max(min(h, rows.fixedMax(it.span[1])), c.margin.vertical()+c.border.vertical()+c.padding.vertical()+shim)
				if c.kind == kBlock && c.s.writingMode != horizontalTB && c.ifc {
					// An orthogonal item's automatic row minimum is its
					// min-content inline size, not its max-content height.
					lo, _ := l.verticalIntrinsicInline(c)
					pb := c.border.vertical() + c.padding.vertical()
					m = min(m, lo+pb+c.margin.vertical())
				}
			}
		}
		sizes = append(sizes, gridContribution{span: it.span[1], min: m, lo: h, hi: h})
	}
	return sizes
}

func (l *layouter) gridLayout(b *box, cw, ch, cbH float64, measure bool) float64 {
	g := l.gridPlace(b, cw, ch, none, cbH)
	cols, rows := g.axis[0], g.axis[1]
	l.columnSizes(g, false)
	x0, y0 := b.border[left]+b.padding[left], b.border[top]+b.padding[top]
	sizes := l.rowContributions(b, g, rows.parent == nil)
	height := rows.size
	if rows.parent == nil {
		height = l.sizeTracks(rows, sizes, false)
	}
	if ch < 0 && rows.parent == nil {
		height = limitHeight(b, height+b.padding.vertical()+b.border.vertical(), cbH) - b.padding.vertical() - b.border.vertical()
		rows.size = max(0, height)
		if gap := b.gap("row-gap", height); gap != rows.gap {
			rows.gap = gap
			for _, it := range g.items {
				if it.parent[1] != nil {
					sizes = l.rowContributions(b, g, true)
					break
				}
			}
		}
		l.sizeTracks(rows, sizes, false)
	}
	ascent, descent, inline := g.ascent, g.descent, g.inline
	// §11.1. A size transferred from the rows can change the columns.
	retry := false
	for _, it := range g.items {
		c := it.box
		if it.parent[0] != nil && it.parent[1] != nil {
			retry = true
		}
		if c.s.ratio <= 0 || !isAuto(c.s.width) || it.justify == "stretch" || !isAuto(c.s.height) || it.align != "stretch" && gridSelf(b, c, "align") != "normal" {
			continue
		}
		_, h := rows.area(it.span[1])
		_, w := cols.area(it.span[0])
		l.edges(c, w)
		want := l.fromRatio(c, max(0, h-c.margin.vertical()), true)
		if want <= it.width {
			continue
		}
		it.transferred = want + c.margin.horizontal()
		retry = true
	}
	if retry {
		cols.revision++
		l.columnSizes(g, false)
		// The inherited lines can move even if the box keeps its width.
		for _, it := range g.items {
			if it.parent[0] != nil {
				it.box.results = nil
			}
		}
	}
	if !measure {
		b.grid = g
	}
	firstRow, firstCol := gridLimit, gridLimit
	firstAligned := false
	lastRow, lastCol := -gridLimit, -gridLimit
	for _, it := range g.items {
		c := it.box
		x, w := cols.area(it.span[0])
		y, h := rows.area(it.span[1])
		l.edges(c, w)
		if retry && it.parent[0] != nil {
			it.width = max(w-c.margin.horizontal(), c.padding.horizontal()+c.border.horizontal())
		} else if retry {
			shrink := it.justify != "stretch" || isAuto(c.s.margin[left]) || isAuto(c.s.margin[right])
			it.width = l.borderWidth(c, w, h, w, shrink)
		}
		if c.s.ratio > 0 && isAuto(c.s.width) {
			if it.justify != "stretch" && isAuto(c.s.height) && (it.align == "stretch" || gridSelf(b, c, "align") == "normal") {
				it.width = max(l.fromRatio(c, max(0, h-c.margin.vertical()), true), it.width)
			} else if it.justify != "stretch" && (c.kind == kTable || c.s.height.percent()) {
				if definite, ok := l.definiteHeight(c, h); ok {
					it.width = l.fromRatio(c, definite, true)
				}
			}
		}
		target := float64(none)
		if (c.kind == kTable || c.s.height.percent()) && c.s.ratio > 0 && it.justify == "stretch" && isAuto(c.s.width) {
			target = l.fromRatio(c, it.width, false)
		}
		if it.align == "stretch" && isAuto(c.s.height) && !isAuto(c.s.margin[top]) && !isAuto(c.s.margin[bottom]) && c.kind != kTable {
			target = limitHeight(c, max(h-c.margin.vertical(), 0), h)
		}
		if it.parent[1] != nil {
			target = max(h-c.margin.vertical(), c.padding.vertical()+c.border.vertical())
		}
		l.gridItemLayout(it, input{w, h, it.width, target, false}, measure)
		c.x = x0 + x + gridOffset(c, it.justify, w-c.w-c.margin.horizontal(), left, right, b.s.rtl)
		if it.inlineBaseline() {
			line := it.span[0].baselineGroup(it.justify)
			if b.s.rtl != line.last {
				c.x -= inline[line] - c.margin[right] - c.w
			} else {
				c.x += inline[line] - c.margin[left]
			}
		}
		c.y = y0 + y + gridOffset(c, it.align, h-c.h-c.margin.vertical(), top, bottom, false)
		if it.baselineAligned() {
			group := it.span[1].baselineGroup(it.align)
			if group.last {
				c.y += it.height - it.baseline - descent[group]
			} else {
				c.y += ascent[group] - it.baseline
			}
		}
		if !b.hasBase || it.span[1].start < firstRow || it.span[1].start == firstRow && (it.align == "baseline" || it.align == "first baseline" || !firstAligned && it.span[0].start < firstCol) {
			firstCol = it.span[0].start
			firstAligned = it.align == "baseline" || it.align == "first baseline"
			firstRow = it.span[1].start
			base := c.h
			if c.hasBase {
				base = c.firstBase
			}
			b.firstBase, b.hasBase = c.y+base, true
		}
		if it.span[1].end > lastRow || it.span[1].end == lastRow && it.span[0].end >= lastCol {
			lastRow, lastCol = it.span[1].end, it.span[0].end
			b.lastBase = c.y + lastBaseline(c)
		}
	}
	for _, c := range b.kids {
		if !c.s.outOfFlow() {
			continue
		}
		c.staticX, c.staticY = x0, y0
		if b.s.rtl {
			c.staticX += cw
		}
		if g.absolute == nil {
			g.absolute = map[*box]*gridItem{}
		}
		g.absolute[c] = &gridItem{span: [2]gridSpan{cols.resolve(c.s, "column"), rows.resolve(c.s, "row")}}
	}
	return height
}

// §9. An auto or out-of-range line uses the corresponding padding edge.
func (g *gridLayout) containing(c *box, cb Rect) Rect {
	it := g.absolute[c]
	if it == nil {
		return cb
	}
	for i := range 2 {
		a, s := g.axis[i], it.span[i]
		start, end, offset := cb.X, cb.Right(), c.parent.padding[left]
		if i == 1 {
			start, end, offset = cb.Y, cb.Bottom(), c.parent.padding[top]
		}
		origin := start + offset
		if a.rtl {
			origin = end - c.parent.padding[right]
		}
		if !s.auto && s.start >= a.first && s.start <= a.end {
			pos := 0.0
			if s.start < a.end {
				pos = a.tracks[s.start-a.first].pos
			} else if len(a.tracks) > 0 {
				t := a.tracks[len(a.tracks)-1]
				pos = t.pos + t.base
			}
			if a.rtl {
				end = origin - pos
			} else {
				start = origin + pos
			}
		}
		if !s.autoEnd && s.end >= a.first && s.end <= a.end {
			if s.end == a.first && len(a.tracks) > 0 {
				if a.rtl {
					start = origin - a.tracks[0].pos
				} else {
					end = origin + a.tracks[0].pos
				}
			} else if s.end > a.first {
				t := a.tracks[s.end-a.first-1]
				if a.rtl {
					start = origin - t.pos - t.base
				} else {
					end = origin + t.pos + t.base
				}
			}
		}
		if i == 0 {
			cb.X, cb.W = start, max(0, end-start)
		} else {
			cb.Y, cb.H = start, max(0, end-start)
		}
	}
	return cb
}
