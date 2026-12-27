package layout

import (
	"cmp"
	"math"
	"slices"
)

// floats holds the floats of one block formatting context, in the coordinates
// of its content box (CSS 2 §9.5).
type floats struct {
	side [2][]floatBox
	// top is the top of the last float: a later one is not higher.
	top float64
	// asked is the highest place that something looked for floats at.
	asked float64
}

func newFloats() *floats { return &floats{top: math.Inf(-1), asked: math.Inf(1)} }

func (f *floats) ask(y float64) { f.asked = min(f.asked, y) }

// limit is the place below which no float so far matters.
func (f *floats) limit() float64 {
	if f.empty() {
		return math.Inf(-1)
	}
	return max(f.top, f.bottom())
}

// since returns the floats after the first n on each side, seen from (x, y), or
// nil.
func (f *floats) since(n [2]int, x, y float64) *floats {
	if len(f.side[0]) == n[0] && len(f.side[1]) == n[1] {
		return nil
	}
	out := &floats{top: f.top - y}
	for s := range f.side {
		for _, b := range f.side[s][n[s]:] {
			out.side[s] = append(out.side[s], floatBox{b.x0 - x, b.x1 - x, b.y0 - y, b.y1 - y, 0})
		}
	}
	return out
}

// replay adds the floats of an earlier layout, which is now at (x, y).
func (f *floats) replay(r *result, x, y float64) {
	f.ask(y - r.reach)
	if r.floats == nil {
		return
	}
	for s := range f.side {
		for _, b := range r.floats.side[s] {
			f.add(s, floatBox{b.x0 + x, b.x1 + x, b.y0 + y, b.y1 + y, 0})
		}
	}
	f.top = r.floats.top + y
}

func (f *floats) add(s int, b floatBox) {
	b.low = b.y1
	if n := len(f.side[s]); n > 0 {
		b.low = max(b.low, f.side[s][n-1].low)
	}
	f.side[s] = append(f.side[s], b)
}

type floatBox struct {
	x0, x1, y0, y1 float64
	// low is the lowest bottom of this float and those before it.
	low float64
}

func (f *floats) empty() bool { return f == nil || len(f.side[0])+len(f.side[1]) == 0 }

// between narrows [l, r] to the room left in the band of height h at y, and
// returns the next float bottom below y.
func (f *floats) between(w *work, y, h, l, r float64) (float64, float64, float64) {
	next := math.Inf(1)
	if f == nil {
		return l, r, next
	}
	f.ask(y)
	for s := range f.side {
		list := f.side[s]
		// Each float starts no higher than the one before it, so those
		// under the band are at the end.
		end, _ := slices.BinarySearchFunc(list, y+max(h, 0.01), func(b floatBox, y float64) int {
			return cmp.Compare(b.y0, y)
		})
		for i := end - 1; i >= 0 && list[i].low > y; i-- {
			w.step(1)
			b := list[i]
			if b.y1 <= y || b.y0 >= y+max(h, 0.01) || b.y1 <= b.y0 {
				continue
			}
			next = min(next, b.y1)
			if s == 0 {
				l = max(l, b.x1)
			} else {
				r = min(r, b.x0)
			}
		}
	}
	return l, r, next
}

// fit moves down from y until a box of size wd by h fits between l and r. It
// returns the place and the room there.
func (f *floats) fit(w *work, y, wd, h, l, r float64) (float64, float64, float64) {
	for {
		a, b, next := f.between(w, y, h, l, r)
		if wd <= b-a+0.01 || a == l && b == r || math.IsInf(next, 1) {
			return y, a, b
		}
		y = next
	}
}

// place adds a float with the given margin box and returns where it went.
func (f *floats) place(w *work, side uint8, y, wd, h, l, r float64) (float64, float64) {
	f.ask(y)
	y, a, b := f.fit(w, max(y, f.top), wd, h, l, r)
	x := a
	s := 0
	if side == floatRight {
		x, s = b-wd, 1
	}
	f.add(s, floatBox{x0: x, x1: x + wd, y0: y, y1: y + h})
	f.top = y
	return x, y
}

// clearance returns the bottom of the floats on the sides to clear.
func (f *floats) clearance(sides uint8) float64 {
	y := math.Inf(-1)
	if f == nil {
		return y
	}
	for s, bit := range []uint8{floatLeft, floatRight} {
		if n := len(f.side[s]); sides&bit != 0 && n > 0 {
			y = max(y, f.side[s][n-1].low)
		}
	}
	return y
}

// bottom is the lowest float edge.
func (f *floats) bottom() float64 { return f.clearance(clearBoth) }
