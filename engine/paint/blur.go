package paint

import (
	"context"
	"image/color"
	"math"
)

// BlurPath paints a path through a Gaussian alpha mask. The caller may add a
// clip after constructing the path; the shadow is blurred before that clip.
func (s *Surface) BlurPath(ctx context.Context, path *Path, rule FillRule, c color.NRGBA, radius float64) error {
	if radius < 0 || math.IsNaN(radius) || math.IsInf(radius, 0) {
		return ErrCoordinate
	}
	if radius == 0 {
		return s.Fill(ctx, path, c, rule, Identity)
	}
	if radius > 512 {
		return ErrLimit
	}
	if !validRule(rule) {
		return ErrFillRule
	}
	edges, err := s.flatten(ctx, path, Identity)
	if err != nil {
		return err
	}
	sigma := radius / 2
	k := int(math.Ceil(4 * sigma))
	shape := edgeBounds(edges)
	output := rect{shape.x0 - float64(k), shape.y0 - float64(k), shape.x1 + float64(k), shape.y1 + float64(k)}.intersect(s.clipRect())
	if output.empty() {
		return nil
	}
	maskArea := rect{output.x0 - float64(k), output.y0 - float64(k), output.x1 + float64(k), output.y1 + float64(k)}.intersect(rect{0, 0, float64(s.w), float64(s.h)})
	x0, y0, x1, y1 := maskArea.pixelBounds()
	w, h := x1-x0, y1-y0
	n := int64(w) * int64(h)
	if n <= 0 {
		return nil
	}
	if err := s.reserveMask(2 * n); err != nil {
		return err
	}
	defer s.releaseMask(2 * n)
	work := n * int64(4*k+4)
	if work < 0 {
		return ErrLimit
	}
	if err := s.consume(work); err != nil {
		return err
	}
	mask, tmp := make([]uint8, n), make([]uint8, n)
	if err := s.raster(ctx, edges, rule, rect{float64(x0), float64(y0), float64(x1), float64(y1)}, 1, func(i int, a uint8) { x, y := i%s.w, i/s.w; mask[(y-y0)*w+x-x0] = a }, nil); err != nil {
		return err
	}
	weights := make([]float64, 2*k+1)
	for j := -k; j <= k; j++ {
		lo, hi := (float64(j)-.5)/(math.Sqrt2*sigma), (float64(j)+.5)/(math.Sqrt2*sigma)
		weights[j+k] = (math.Erf(hi) - math.Erf(lo)) / 2
	}
	for y := 0; y < h; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := 0; x < w; x++ {
			var v float64
			for j := -k; j <= k; j++ {
				xx := x + j
				if xx >= 0 && xx < w {
					v += float64(mask[y*w+xx]) * weights[j+k]
				}
			}
			tmp[y*w+x] = uint8(math.Round(math.Min(255, v)))
		}
	}
	ox0, oy0, ox1, oy1 := output.pixelBounds()
	for y := oy0; y < oy1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := ox0; x < ox1; x++ {
			var v float64
			for j := -k; j <= k; j++ {
				yy := y + j - y0
				if yy >= 0 && yy < h {
					v += float64(tmp[yy*w+x-x0]) * weights[j+k]
				}
			}
			s.blend(y*s.w+x, uint8(math.Round(math.Min(255, v))), c)
		}
	}
	return nil
}
