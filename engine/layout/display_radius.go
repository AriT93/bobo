package layout

import "math"

// resolvedRadii applies CSS Backgrounds 3 §5.5 to the physical border box.
func resolvedRadii(s *sty, r Rect) (out [4][2]float64) {
	names := [4]string{"top-left", "top-right", "bottom-right", "bottom-left"}
	for i, name := range names {
		v := paintValue(s, "border-"+name+"-radius")
		if len(v) == 0 {
			continue
		}
		x, _ := lengthOf(v[:1]).resolve(r.W)
		y := x
		if len(v) > 1 {
			y, _ = lengthOf(v[1:2]).resolve(r.H)
		} else {
			y, _ = lengthOf(v[:1]).resolve(r.H)
		}
		if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
			continue
		}
		out[i] = [2]float64{max(0, x), max(0, y)}
	}
	f := 1.0
	for _, side := range [4]struct{ size, sum float64 }{
		{r.W, out[0][0] + out[1][0]}, {r.H, out[1][1] + out[2][1]},
		{r.W, out[2][0] + out[3][0]}, {r.H, out[3][1] + out[0][1]},
	} {
		if side.sum > 0 {
			f = min(f, max(0, side.size)/side.sum)
		}
	}
	for i := range out {
		out[i][0] *= f
		out[i][1] *= f
	}
	return out
}

// cuts are top, right, bottom, left in physical coordinates.
func insetRadii(r [4][2]float64, cuts [4]float64) [4][2]float64 {
	for i, edges := range [4][2]int{{3, 0}, {1, 0}, {1, 2}, {3, 2}} {
		r[i][0] = max(0, r[i][0]-cuts[edges[0]])
		r[i][1] = max(0, r[i][1]-cuts[edges[1]])
	}
	return r
}
