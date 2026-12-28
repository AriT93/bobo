package layout

import (
	"slices"

	"github.com/AriT93/bobo/engine/css/property"
)

// CSS Grid 2 §9. An independent formatting context uses an ordinary grid.
func (b *box) subgrids(dim string) bool {
	return b.kind == kGrid && !b.s.outOfFlow() && !b.s.scrolls() && !b.s.sizeContained &&
		!slices.ContainsFunc(words(b.s.value("contain")), func(w string) bool {
			return w == "layout" || w == "paint" || w == "content"
		}) && slices.Contains(words(b.s.value("grid-template-"+dim+"s")), "subgrid")
}

func (a *gridAxis) bound() int {
	if a.parent != nil {
		return a.end
	}
	return gridLimit
}

func subgridLines(v property.Value) int {
	n := 0
	for _, part := range v {
		switch {
		case part.Kind == property.Brackets:
			n++
		case part.Str == "repeat" && len(part.Args) > 2:
			count := max(1, int(clamp(part.Args[0].Num)))
			n += min(count, gridLimit) * min(len(part.Args)-2, gridLimit)
		}
	}
	return n
}

func (l *layouter) inheritTracks(a *gridAxis, b *box, axis int, v property.Value) {
	p, s := b.subgrid.parent[axis], b.subgrid.span[axis]
	a.parent, a.span, a.revision = p, s, p.revision
	n := s.count()
	l.step(n)
	a.explicit = make([]gridTrack, n)
	dim := "column"
	if axis == 1 {
		dim = "row"
	}
	if b.s.value(dim+"-gap").Keyword() == "normal" {
		a.gap = p.gap
	}
	line := 0
	for _, part := range v {
		list := property.Value{part}
		count := 1
		if part.Str == "repeat" && len(part.Args) > 2 {
			list = part.Args[2:]
			count = int(clamp(part.Args[0].Num))
			if part.Args[0].Str == "auto-fill" {
				count = max(0, n+1-subgridLines(v)+len(list)) / len(list)
			}
		}
		for range min(count, n+1) {
			if line > n {
				break
			}
			for _, bracket := range list {
				if bracket.Kind != property.Brackets || line > n {
					continue
				}
				l.step(1 + len(bracket.Args))
				for _, name := range bracket.Args {
					a.name(name.Str, line)
					if a.explicitNames == nil {
						a.explicitNames = map[int][]string{}
					}
					a.explicitNames[line] = append(a.explicitNames[line], name.Str)
				}
				line++
			}
		}
	}
	for name, lines := range p.names {
		l.step(len(lines))
		for _, i := range lines {
			if i >= s.start && i <= s.end {
				j := i - s.start
				if a.rtl != p.rtl {
					j = n - j
				}
				a.name(name, j)
			}
		}
	}
}

func (a *gridAxis) edges(b *box, axis int) (float64, float64) {
	start, end := left, right
	if axis == 1 {
		start, end = top, bottom
	} else if a.rtl {
		start, end = right, left
	}
	return b.margin[start] + b.border[start] + b.padding[start], b.margin[end] + b.border[end] + b.padding[end]
}

// §9.4. Keep the parent's line centers, allowing the subgrid to change
// the gap. The outer tracks also absorb the subgrid's box edges.
func (a *gridAxis) positionSubgrid(b *box, axis int) {
	p := a.parent
	tracks := p.rangeOf(a.span)
	first, last := tracks[0], tracks[len(tracks)-1]
	start, end := a.edges(b, axis)
	size := last.pos + last.base - first.pos
	a.size = max(0, size-start-end)
	delta := (a.gap - p.gap) / 2
	for i := range a.tracks {
		j := i
		if a.rtl != p.rtl {
			j = len(tracks) - 1 - i
		}
		t := tracks[j]
		t.pos -= first.pos
		if a.rtl != p.rtl {
			t.pos = size - t.pos - t.base
		}
		before, after := delta, delta
		if i == 0 {
			before = start
		}
		if i == len(tracks)-1 {
			after = end
		}
		t.pos += before - start
		// Keep the line positions even when the gap and edges consume
		// more than the track. area clamps the final span, not each track.
		t.base -= before + after
		a.tracks[i] = t
	}
}

func (l *layouter) gridItemLayout(it *gridItem, in input, measure bool) {
	c := it.box
	if it.parent[0] != nil || it.parent[1] != nil {
		c.subgrid = it
		defer func() { c.subgrid = nil }()
	}
	l.layout(c, in, nil, 0, 0, measure)
}

// A new measurement can rebuild the inherited axes between the same
// parent tracks and the item. Compare the path to those tracks so that
// measuring nested column subgrids does not double the work at each level.
func sameSubgrid(a, b *gridItem) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.parent[1] != nil || b.parent[1] != nil || a.span[0] != b.span[0] {
		return false
	}
	x, y := a.parent[0], b.parent[0]
	for x != y {
		if x == nil || y == nil || x.parent == nil || y.parent == nil ||
			x.span != y.span || x.size != y.size || x.gap != y.gap || x.rtl != y.rtl || x.revision != y.revision {
			return false
		}
		x, y = x.parent, y.parent
	}
	return true
}

// §9.3. A subgridded axis contributes its descendants directly to the
// parent's tracks. Measure the other axis first when sizing rows.
func (l *layouter) subgridContributions(it *gridItem, axis int) []gridContribution {
	c := it.box
	c.subgrid = it
	defer func() { c.subgrid = nil }()
	w := float64(none)
	if axis == 1 {
		w = max(0, it.width-c.padding.horizontal()-c.border.horizontal())
	}
	g := l.gridPlace(c, w, none, none, none)
	a := g.axis[axis]
	var items []gridContribution
	if axis == 0 {
		items = l.columnContributions(g)
	} else {
		l.columnSizes(g, false)
		items = l.rowContributions(c, g, true)
	}
	start, end := a.edges(c, axis)
	delta := (a.gap - a.parent.gap) / 2
	// An edge needs room even when the nearest item spans several tracks
	// or leaves that track empty. Account for it on the outer track alone.
	if a.end > 1 {
		for i, edge := range []float64{start, end} {
			if edge > 0 {
				line := i * (a.end - 1)
				items = append(items, gridContribution{span: gridSpan{start: line, end: line + 1}, edge: true})
			}
		}
	}
	for i := range items {
		item := &items[i]
		s := item.span
		extra := 0.0
		if s.start == 0 {
			extra += start
		} else if !item.edge {
			extra += delta
		}
		if s.end == a.end {
			extra += end
		} else if !item.edge {
			extra += delta
		}
		if a.rtl != a.parent.rtl {
			s.start, s.end = a.end-s.end, a.end-s.start
		}
		s.start += a.span.start
		s.end += a.span.start
		item.span = s
		item.min += extra
		item.lo += extra
		item.hi += extra
	}
	if len(items) == 0 && start+end > 0 {
		items = append(items, gridContribution{span: a.span, min: start + end, lo: start + end, hi: start + end})
	}
	return items
}
