package paint

import (
	"context"
	"image"
	"math"
)

// Sampling selects the image reconstruction filter.
type Sampling uint8

const (
	SamplingGood Sampling = iota
	SamplingNearest
)

// ImageRect is a floating-point image or destination rectangle.
type ImageRect struct{ X, Y, W, H float64 }

// DrawImage draws a premultiplied RGBA image with transformed coverage.
func (s *Surface) DrawImage(ctx context.Context, img *image.RGBA, src, dst ImageRect, tr Affine, sampling Sampling) error {
	if s == nil || img == nil || sampling > SamplingNearest {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, v := range [...]float64{src.X, src.Y, src.W, src.H, dst.X, dst.Y, dst.W, dst.H, tr.A, tr.B, tr.C, tr.D, tr.E, tr.F, src.X + src.W, src.Y + src.H, dst.X + dst.W, dst.Y + dst.H} {
		if !finiteCoord(v) {
			return ErrCoordinate
		}
	}
	if src.W <= 0 || src.H <= 0 || dst.W <= 0 || dst.H <= 0 {
		return nil
	}
	b := img.Bounds()
	if b.Empty() || src.X < float64(b.Min.X) || src.Y < float64(b.Min.Y) || src.X+src.W > float64(b.Max.X) || src.Y+src.H > float64(b.Max.Y) {
		return ErrPath
	}
	det := tr.A*tr.D - tr.B*tr.C
	if det == 0 {
		return nil
	}
	if !finiteCoord(det) {
		return ErrCoordinate
	}
	inv := Affine{A: tr.D / det, B: -tr.B / det, C: -tr.C / det, D: tr.A / det, E: (tr.C*tr.F - tr.D*tr.E) / det, F: (tr.B*tr.E - tr.A*tr.F) / det}
	for _, v := range [...]float64{inv.A, inv.B, inv.C, inv.D, inv.E, inv.F} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return ErrCoordinate
		}
	}
	p := NewPath(4)
	if err := p.MoveTo(dst.X, dst.Y); err != nil {
		return err
	}
	if err := p.LineTo(dst.X+dst.W, dst.Y); err != nil {
		return err
	}
	if err := p.LineTo(dst.X+dst.W, dst.Y+dst.H); err != nil {
		return err
	}
	if err := p.LineTo(dst.X, dst.Y+dst.H); err != nil {
		return err
	}
	if err := p.Close(); err != nil {
		return err
	}
	edges, err := s.flatten(ctx, p, tr)
	if err != nil {
		return err
	}
	clip := s.imageClipRect()
	area := edgeBounds(edges).intersect(clip)
	if area.empty() {
		return nil
	}
	x0, y0, x1, y1 := area.pixelBounds()
	// Reserve an upper bound for source reads before changing any destination pixel.
	rx := src.W / dst.W * (math.Abs(inv.A) + math.Abs(inv.C))
	ry := src.H / dst.H * (math.Abs(inv.B) + math.Abs(inv.D))
	reads := int64(1)
	if sampling == SamplingGood {
		reads = 4
		if rx > 1 || ry > 1 {
			reads = int64(math.Min(src.W+2, math.Ceil(rx)+2)) * int64(math.Min(src.H+2, math.Ceil(ry)+2))
		}
	}
	pixels := int64(x1-x0) * int64(y1-y0)
	if reads < 1 || pixels > 0 && reads > s.remaining/pixels {
		return ErrLimit
	}
	if err := s.consume(pixels * reads); err != nil {
		return err
	}
	visit := func(i int, coverage uint8) {
		x, y := i%s.w, i/s.w
		u, v := float64(x)+.5, float64(y)+.5
		dx, dy := inv.A*u+inv.C*v+inv.E, inv.B*u+inv.D*v+inv.F
		fx := src.X + (dx-dst.X)*src.W/dst.W - .5
		fy := src.Y + (dy-dst.Y)*src.H/dst.H - .5
		var c [4]float64
		if sampling == SamplingNearest {
			readRGBA(img, src, int(math.Floor(fx+.5)), int(math.Floor(fy+.5)), &c)
		} else if rx <= 1 && ry <= 1 {
			xa, ya := math.Floor(fx), math.Floor(fy)
			wx, wy := fx-xa, fy-ya
			for j := 0; j < 2; j++ {
				for k := 0; k < 2; k++ {
					var q [4]float64
					readRGBA(img, src, int(xa)+k, int(ya)+j, &q)
					w := (1 - math.Abs(float64(k)-wx)) * (1 - math.Abs(float64(j)-wy))
					for n := range c {
						c[n] += q[n] * w
					}
				}
			}
		} else {
			c = boxRGBA(img, src, fx+.5, fy+.5, rx, ry)
		}
		s.blendImage(i, coverage, c)
	}
	return s.raster(ctx, edges, NonZero, clip, int64(s.pathMaskCount()+1), visit, nil)
}

func (s *Surface) imageClipRect() rect {
	r := rect{0, 0, float64(s.w), float64(s.h)}
	if len(s.groups) > 0 {
		g := s.groups[len(s.groups)-1]
		r = r.intersect(rect{float64(g.x0), float64(g.y0), float64(g.x0 + g.w), float64(g.y0 + g.h)})
	}
	for _, clip := range s.clips {
		if clip.mask == nil {
			r = r.intersect(clip.area)
		}
	}
	return r
}

func (s *Surface) blendImage(i int, coverage uint8, c [4]float64) {
	for _, clip := range s.clips {
		if clip.mask != nil {
			coverage = uint8(mul255(int(coverage), int(clip.mask.at(i%s.w, i/s.w))))
		}
	}
	a := float64(coverage) / 255
	p, j := s.pixel(i/s.w, i%s.w)
	inv := 1 - c[3]*a/255
	for k := 0; k < 4; k++ {
		p[j+k] = byte(math.Min(255, math.Round(c[k]*a+float64(p[j+k])*inv)))
	}
}

// boxRGBA averages the source pixels around x, y in a box of w by h pixels, and
// of one pixel at least.
func boxRGBA(img *image.RGBA, src ImageRect, x, y, w, h float64) (c [4]float64) {
	w, h = math.Max(w, 1)/2, math.Max(h, 1)/2
	ax, ay := math.Max(x-w, src.X), math.Max(y-h, src.Y)
	bx, by := math.Min(x+w, src.X+src.W), math.Min(y+h, src.Y+src.H)
	total := 0.0
	for yy := math.Floor(ay); yy < by; yy++ {
		wy := math.Min(by, yy+1) - math.Max(ay, yy)
		for xx := math.Floor(ax); xx < bx; xx++ {
			weight := wy * (math.Min(bx, xx+1) - math.Max(ax, xx))
			if weight <= 0 {
				continue
			}
			var q [4]float64
			readRGBA(img, src, int(xx), int(yy), &q)
			for n := range c {
				c[n] += q[n] * weight
			}
			total += weight
		}
	}
	if total > 0 {
		for n := range c {
			c[n] /= total
		}
	}
	return c
}

// shrink gives the image that a tile of w by h pixels repeats, with one source
// pixel for each of its pixels on an axis that gets smaller. All tiles share
// it, so the cost does not depend on their number.
func (s *Surface) shrink(ctx context.Context, img *image.RGBA, src ImageRect, w, h float64) (*image.RGBA, ImageRect, error) {
	nw, nh := math.Ceil(math.Min(w, src.W)), math.Ceil(math.Min(h, src.H))
	rx, ry := src.W/nw, src.H/nh
	if err := s.consume(int64(nw) * int64(nh) * int64(math.Ceil(rx)+1) * int64(math.Ceil(ry)+1)); err != nil {
		return nil, src, err
	}
	out := image.NewRGBA(image.Rect(0, 0, int(nw), int(nh)))
	for y := range int(nh) {
		if err := ctx.Err(); err != nil {
			return nil, src, err
		}
		for x := range int(nw) {
			c := boxRGBA(img, src, src.X+(float64(x)+.5)*rx, src.Y+(float64(y)+.5)*ry, rx, ry)
			for k := range c {
				out.Pix[out.PixOffset(x, y)+k] = byte(math.Round(c[k]))
			}
		}
	}
	return out, ImageRect{W: nw, H: nh}, nil
}

func readRGBA(img *image.RGBA, src ImageRect, x, y int, out *[4]float64) {
	b := img.Bounds()
	x = min(max(x, int(math.Floor(src.X))), int(math.Ceil(src.X+src.W))-1)
	y = min(max(y, int(math.Floor(src.Y))), int(math.Ceil(src.Y+src.H))-1)
	x = min(max(x, b.Min.X), b.Max.X-1)
	y = min(max(y, b.Min.Y), b.Max.Y-1)
	i := img.PixOffset(x, y)
	for k := range out {
		out[k] = float64(img.Pix[i+k])
	}
}

// DrawImageTiled repeats a source within area in one bounded raster operation.
// A zero step leaves that axis unrepeated.
func (s *Surface) DrawImageTiled(ctx context.Context, img *image.RGBA, src, dst ImageRect, stepX, stepY float64, area ImageRect, sampling Sampling) error {
	if s == nil || img == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, v := range [...]float64{src.X, src.Y, src.W, src.H, dst.X, dst.Y, dst.W, dst.H, stepX, stepY, area.X, area.Y, area.W, area.H, src.X + src.W, src.Y + src.H, dst.X + dst.W, dst.Y + dst.H, area.X + area.W, area.Y + area.H} {
		if !finiteCoord(v) {
			return ErrCoordinate
		}
	}
	if src.W <= 0 || src.H <= 0 || dst.W <= 0 || dst.H <= 0 || area.W <= 0 || area.H <= 0 {
		return nil
	}
	b := img.Bounds()
	if b.Empty() || src.X < float64(b.Min.X) || src.Y < float64(b.Min.Y) || src.X+src.W > float64(b.Max.X) || src.Y+src.H > float64(b.Max.Y) {
		return ErrPath
	}
	if stepX < 0 || stepY < 0 {
		return ErrPath
	}
	r := rect{area.X, area.Y, area.X + area.W, area.Y + area.H}.intersect(s.imageClipRect())
	if stepX == 0 {
		r = r.intersect(rect{dst.X, r.y0, dst.X + dst.W, r.y1})
	}
	if stepY == 0 {
		r = r.intersect(rect{r.x0, dst.Y, r.x1, dst.Y + dst.H})
	}
	if r.empty() {
		return nil
	}
	x0, y0, x1, y1 := r.pixelBounds()
	pixels := int64(x1-x0) * int64(y1-y0)
	tiny := (stepX > 0 && stepX < 1) || (stepY > 0 && stepY < 1)
	reads := int64(1)
	if sampling == SamplingGood && !tiny {
		reads = 4
		if dst.W < src.W || dst.H < src.H {
			var err error
			if img, src, err = s.shrink(ctx, img, src, dst.W, dst.H); err != nil {
				return err
			}
		}
	}
	sourceReads := int64(0)
	if tiny {
		sourceReads = int64(math.Ceil(src.W)) * int64(math.Ceil(src.H))
	}
	if pixels > 0 && reads > (s.remaining-sourceReads)/pixels || sourceReads > s.remaining {
		return ErrLimit
	}
	if err := s.consume(sourceReads + pixels*reads); err != nil {
		return err
	}
	var average [4]float64
	if tiny {
		count := 0.0
		for y := int(math.Floor(src.Y)); float64(y) < src.Y+src.H; y++ {
			for x := int(math.Floor(src.X)); float64(x) < src.X+src.W; x++ {
				var q [4]float64
				readRGBA(img, src, x, y, &q)
				for k := range average {
					average[k] += q[k]
				}
				count++
			}
		}
		if count > 0 {
			for k := range average {
				average[k] /= count
			}
		}
	}
	for y := y0; y < y1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := x0; x < x1; x++ {
			cx := tileCoverage(float64(x), dst.X, dst.W, stepX)
			cy := tileCoverage(float64(y), dst.Y, dst.H, stepY)
			clipX := math.Min(float64(x+1), r.x1) - math.Max(float64(x), r.x0)
			clipY := math.Min(float64(y+1), r.y1) - math.Max(float64(y), r.y0)
			coverage := uint8(math.Round(255 * cx * cy * clipX * clipY))
			if coverage == 0 {
				continue
			}
			c := average
			if !tiny {
				u, v := float64(x)+.5, float64(y)+.5
				if stepX > 0 {
					u = dst.X + math.Mod(math.Mod(u-dst.X, stepX)+stepX, stepX)
				}
				if stepY > 0 {
					v = dst.Y + math.Mod(math.Mod(v-dst.Y, stepY)+stepY, stepY)
				}
				fx := src.X + (u-dst.X)*src.W/dst.W - .5
				fy := src.Y + (v-dst.Y)*src.H/dst.H - .5
				if sampling == SamplingNearest {
					readRGBA(img, src, int(math.Floor(fx+.5)), int(math.Floor(fy+.5)), &c)
				} else {
					xa, ya := math.Floor(fx), math.Floor(fy)
					wx, wy := fx-xa, fy-ya
					for j := 0; j < 2; j++ {
						for k := 0; k < 2; k++ {
							var q [4]float64
							readRGBA(img, src, int(xa)+k, int(ya)+j, &q)
							w := (1 - math.Abs(float64(k)-wx)) * (1 - math.Abs(float64(j)-wy))
							for n := range c {
								c[n] += q[n] * w
							}
						}
					}
				}
			}
			s.blendImage(y*s.w+x, coverage, c)
		}
	}
	return nil
}

func tileCoverage(x, start, width, step float64) float64 {
	if step == 0 {
		return math.Max(0, math.Min(x+1, start+width)-math.Max(x, start))
	}
	width = math.Min(width, step)
	integral := func(z float64) float64 {
		n := math.Floor((z - start) / step)
		return n*width + math.Min(z-start-n*step, width)
	}
	return math.Max(0, math.Min(1, integral(x+1)-integral(x)))
}
