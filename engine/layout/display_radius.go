package layout

import (
	"github.com/AriT93/bobo/engine/paint"
	"math"
	"slices"
)

const (
	topLeft = iota
	topRight
	bottomRight
	bottomLeft
)

var radiusNames = [4]string{"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius"}

// clipShape is one clip command.
type clipShape struct {
	r         Rect
	radii     [4][2]float64
	transform *paint.Affine
}

// clipShapes returns the parts of a clip from the outside in. Square ones
// next to each other become one.
func clipShapes(c clip) (out []clipShape) {
	var chain []clip
	for ; c.on; c = *c.parent {
		chain = append(chain, c)
	}
	for _, c := range slices.Backward(chain) {
		s := clipShape{r: c.owner.port.displayRect(c.owner.paddingBox()), transform: c.owner.port.displayMap()}
		if r := c.owner.rects(nil); len(r) > 0 {
			s.radii = insetRadii(resolvedRadii(c.owner.s, r[0]), c.owner.border)
		}
		if n := len(out); n > 0 && s.transform == nil && out[n-1].transform == nil && s.radii == ([4][2]float64{}) && out[n-1].radii == s.radii {
			out[n-1].r = out[n-1].r.Intersect(s.r)
			continue
		}
		out = append(out, s)
	}
	return out
}

// resolvedRadii applies CSS Backgrounds 3 §5.5 to the physical border box.
func resolvedRadii(s *sty, r Rect) (out [4][2]float64) {
	for i, name := range radiusNames {
		v := paintValue(s, name)
		if len(v) == 0 {
			continue
		}
		x, _ := lengthOf(v[:1]).resolve(r.W)
		y, _ := lengthOf(v[len(v)-1:]).resolve(r.H)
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
