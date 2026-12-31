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

// DrawImage draws a premultiplied RGBA image. src is in image coordinates;
// dst is transformed from user to surface coordinates.
func (s *Surface) DrawImage(ctx context.Context, img *image.RGBA, src, dst ImageRect, tr Affine, sampling Sampling) error {
	if s == nil || img == nil || src.W <= 0 || src.H <= 0 || dst.W <= 0 || dst.H <= 0 || sampling > SamplingNearest {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b := img.Bounds()
	if src.X < float64(b.Min.X) || src.Y < float64(b.Min.Y) || src.X+src.W > float64(b.Max.X) || src.Y+src.H > float64(b.Max.Y) {
		return ErrPath
	}
	vals := [...]float64{tr.A, tr.B, tr.C, tr.D, tr.E, tr.F}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return ErrPath
		}
	}
	det := tr.A*tr.D - tr.B*tr.C
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return nil
	}
	x0, y0, x1, y1 := dst.X, dst.Y, dst.X+dst.W, dst.Y+dst.H
	px := [4]float64{tr.A*x0 + tr.C*y0 + tr.E, tr.A*x1 + tr.C*y0 + tr.E, tr.A*x0 + tr.C*y1 + tr.E, tr.A*x1 + tr.C*y1 + tr.E}
	py := [4]float64{tr.B*x0 + tr.D*y0 + tr.F, tr.B*x1 + tr.D*y0 + tr.F, tr.B*x0 + tr.D*y1 + tr.F, tr.B*x1 + tr.D*y1 + tr.F}
	minx, maxx, miny, maxy := px[0], px[0], py[0], py[0]
	for i := 1; i < 4; i++ {
		minx = math.Min(minx, px[i])
		maxx = math.Max(maxx, px[i])
		miny = math.Min(miny, py[i])
		maxy = math.Max(maxy, py[i])
	}
	area := rect{minx, miny, maxx, maxy}.intersect(s.clipRect()).intersect(rect{0, 0, float64(s.w), float64(s.h)})
	ix0, iy0, ix1, iy1 := area.pixelBounds()
	if ix1 <= ix0 || iy1 <= iy0 {
		return nil
	}
	if int64(ix1-ix0)*int64(iy1-iy0) > s.remaining {
		return ErrLimit
	}
	for y := iy0; y < iy1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := ix0; x < ix1; x++ {
			if err := s.consume(1); err != nil {
				return err
			}
			if len(s.clips) > 0 && s.clips[len(s.clips)-1].mask != nil && s.clips[len(s.clips)-1].mask.at(x, y) == 0 {
				continue
			}
			u := float64(x) + .5 - tr.E
			v := float64(y) + .5 - tr.F
			dx := (tr.D*u - tr.C*v) / det
			dy := (-tr.B*u + tr.A*v) / det
			if dx < dst.X || dx >= dst.X+dst.W || dy < dst.Y || dy >= dst.Y+dst.H {
				continue
			}
			fx := src.X + (dx-dst.X)*src.W/dst.W - .5
			fy := src.Y + (dy-dst.Y)*src.H/dst.H - .5
			var c [4]float64
			if sampling == SamplingNearest {
				readRGBA(img, int(math.Floor(fx+.5)), int(math.Floor(fy+.5)), c[:])
				if err := s.consume(1); err != nil {
					return err
				}
			} else if src.W <= dst.W && src.H <= dst.H {
				xa, ya := math.Floor(fx), math.Floor(fy)
				wx, wy := fx-xa, fy-ya
				for j := 0; j < 2; j++ {
					for i := 0; i < 2; i++ {
						var q [4]float64
						readRGBA(img, int(xa)+i, int(ya)+j, q[:])
						if err := s.consume(1); err != nil {
							return err
						}
						w := (1 - wx) * (1 - wy)
						if i == 1 {
							w = wx * (1 - wy)
						}
						if j == 1 {
							if i == 1 {
								w = wx * wy
							} else {
								w = (1 - wx) * wy
							}
						}
						for k := range c {
							c[k] += q[k] * w
						}
					}
				}
			} else {
				// Integrate the mapped source footprint, which acts as a box prefilter
				// before bilinear reconstruction and suppresses minification aliasing.
				rx := src.W / dst.W
				ry := src.H / dst.H
				if rx < 1 {
					rx = 1
				}
				if ry < 1 {
					ry = 1
				}
				ax, ay := fx-rx/2+.5, fy-ry/2+.5
				bx, by := fx+rx/2+.5, fy+ry/2+.5
				ws := 0.0
				for sy := int(math.Floor(ay)); float64(sy) < by; sy++ {
					wy := math.Min(by, float64(sy+1)) - math.Max(ay, float64(sy))
					if wy <= 0 {
						continue
					}
					for sx := int(math.Floor(ax)); float64(sx) < bx; sx++ {
						wx := math.Min(bx, float64(sx+1)) - math.Max(ax, float64(sx))
						w := wx * wy
						if w <= 0 {
							continue
						}
						var q [4]float64
						readRGBA(img, sx, sy, q[:])
						if err := s.consume(1); err != nil {
							return err
						}
						for k := range c {
							c[k] += q[k] * w
						}
						ws += w
					}
				}
				if ws > 0 {
					for k := range c {
						c[k] /= ws
					}
				}
			}
			i := (y*s.w + x) * 4
			inv := 1 - c[3]/255
			for k := 0; k < 3; k++ {
				s.pix[i+k] = byte(min(255, math.Round(c[k]+float64(s.pix[i+k])*inv)))
			}
			s.pix[i+3] = byte(min(255, math.Round(c[3]+float64(s.pix[i+3])*inv)))
		}
	}
	return nil
}

func readRGBA(img *image.RGBA, x, y int, out []float64) {
	b := img.Bounds()
	x = min(max(x, b.Min.X), b.Max.X-1)
	y = min(max(y, b.Min.Y), b.Max.Y-1)
	i := img.PixOffset(x, y)
	for k := 0; k < 4; k++ {
		out[k] = float64(img.Pix[i+k])
	}
}
