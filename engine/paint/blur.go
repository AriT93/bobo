package paint

import (
	"context"
	"image/color"
	"math"
)

// BlurPath fills a path whose coverage is blurred by a Gaussian with half of
// radius as its standard deviation, as CSS shadows are. The clip applies after
// the blur. A wide blur is computed on a coarser grid, so that its cost does
// not grow with the radius.
func (s *Surface) BlurPath(ctx context.Context, path *Path, rule FillRule, c color.NRGBA, radius float64, tr Affine) error {
	if !finiteCoord(radius) || radius < 0 {
		return ErrCoordinate
	}
	if !validRule(rule) {
		return ErrFillRule
	}
	sigma := radius / 2
	if sigma < .2 {
		return s.Fill(ctx, path, c, rule, tr)
	}
	// One cell of the grid is f pixels wide.
	f := math.Max(1, math.Floor(sigma/4))
	spread := sigma / f
	if f > 1 {
		// The mean over a cell, the kernel's own cells and the interpolation
		// below blur too: variances 1/12, 1/12 and 1/6 of a cell.
		spread = math.Sqrt(spread*spread - 1./3)
	}
	k := int(math.Ceil(3.5 * spread))
	edges, err := s.flatten(ctx, path, Affine{tr.A / f, tr.B / f, tr.C / f, tr.D / f, tr.E / f, tr.F / f})
	if err != nil || len(edges) == 0 {
		return err
	}
	shape, reach := edgeBounds(edges), float64(k+1)
	shape = rect{math.Floor(shape.x0) - reach, math.Floor(shape.y0) - reach, math.Ceil(shape.x1) + reach, math.Ceil(shape.y1) + reach}
	out := rect{shape.x0 * f, shape.y0 * f, shape.x1 * f, shape.y1 * f}.intersect(s.clipRect())
	if out.empty() {
		return nil
	}
	ox0, oy0, ox1, oy1 := out.pixelBounds()
	// Cells that reach the output, on the surface or not.
	area := shape.intersect(rect{math.Floor(float64(ox0)/f) - reach, math.Floor(float64(oy0)/f) - reach, math.Ceil(float64(ox1)/f) + reach, math.Ceil(float64(oy1)/f) + reach})
	w, h := int(area.x1-area.x0), int(area.y1-area.y0)
	n := int64(w) * int64(h)
	if err := s.reserveMask(8 * n); err != nil {
		return err
	}
	defer s.releaseMask(8 * n)
	if err := s.consume(n*int64(4*k+4) + 4*int64(ox1-ox0)*int64(oy1-oy0)); err != nil {
		return err
	}
	for i := range edges {
		e := &edges[i]
		e.a.x, e.b.x = e.a.x-area.x0, e.b.x-area.x0
		e.a.y, e.b.y = e.a.y-area.y0, e.b.y-area.y0
	}
	grid, tmp := make([]float32, n), make([]float32, n)
	m := Surface{w: w, h: h, limits: s.limits, remaining: s.remaining}
	err = m.raster(ctx, edges, rule, rect{0, 0, float64(w), float64(h)}, 1, func(i int, a uint8) { grid[i] = float32(a) }, nil)
	s.remaining = m.remaining
	if err != nil {
		return err
	}
	weights := make([]float32, 2*k+1)
	for j := range weights {
		at := func(x float64) float64 { return math.Erf(x / (math.Sqrt2 * spread)) }
		weights[j] = float32((at(float64(j-k)+.5) - at(float64(j-k)-.5)) / 2)
	}
	// The float32 conversions keep amd64 and arm64 equal, as in apply.
	for y := range h {
		if err := ctx.Err(); err != nil {
			return err
		}
		from, to := grid[y*w:(y+1)*w], tmp[y*w:(y+1)*w]
		for x, v := range from {
			if v == 0 {
				continue
			}
			for j := max(-k, -x); j <= min(k, w-1-x); j++ {
				to[x+j] += float32(v * weights[j+k])
			}
		}
	}
	clear(grid)
	for y := range h {
		if err := ctx.Err(); err != nil {
			return err
		}
		from := tmp[y*w : (y+1)*w]
		for j := max(-k, -y); j <= min(k, h-1-y); j++ {
			to, weight := grid[(y+j)*w:(y+j+1)*w], weights[j+k]
			for x, v := range from {
				to[x] += float32(v * weight)
			}
		}
	}
	// at returns the grid cell before a pixel's center, and how far after it.
	at := func(p int, start float64) (int, float32) {
		v := (float64(p)+.5)/f - .5 - start
		i := math.Floor(v)
		return int(i), float32(v - i)
	}
	row := make([]float32, w)
	for y := oy0; y < oy1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		clear(row)
		cell, part := at(y, area.y0)
		for i, weight := range [2]float32{1 - part, part} {
			if yy := cell + i; weight > 0 && yy >= 0 && yy < h {
				for x, v := range grid[yy*w : (yy+1)*w] {
					row[x] += float32(v * weight)
				}
			}
		}
		for x := ox0; x < ox1; x++ {
			cell, part := at(x, area.x0)
			var v float32
			if cell >= 0 && cell < w {
				v = float32(row[cell] * (1 - part))
			}
			if cell+1 >= 0 && cell+1 < w {
				v += float32(row[cell+1] * part)
			}
			if a := uint8(math.Round(math.Min(255, float64(v)))); a != 0 {
				s.blend(y*s.w+x, a, c)
			}
		}
	}
	return nil
}
