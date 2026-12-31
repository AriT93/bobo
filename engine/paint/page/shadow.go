package page

import (
	"context"
	"math"

	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
)

// shadowRadii changes corner radii by the spread (CSS Backgrounds 3 §6.2):
// a radius smaller than the spread grows by less, and a square stays square.
func shadowRadii(a radii, spread float64) radii {
	for i := range a {
		for j, r := range a[i] {
			change := spread
			if spread > 0 && r < spread {
				change *= 1 + math.Pow(r/spread-1, 3)
			}
			a[i][j] = max(0, r+change)
		}
	}
	return a
}

func grow(r layout.Rect, by float64) layout.Rect {
	return layout.Rect{X: r.X - by, Y: r.Y - by, W: r.W + 2*by, H: r.H + 2*by}
}

func drawShadow(ctx context.Context, s *paint.Surface, item layout.DisplayItem) error {
	sh := item.Shadow
	if sh.Text {
		return drawTextShadow(ctx, s, item)
	}
	border := item.Rect
	tr := paint.Identity
	if item.Transform == nil {
		border = snap(border, 0)
	} else {
		tr = *item.Transform
	}
	if border.W <= 0 || border.H <= 0 {
		return nil
	}
	const visible = 2 // the blur ends within this many blur radii
	var shape, clip *paint.Path
	rule, clipRule := paint.NonZero, paint.NonZero
	if sh.Inset {
		widths := item.BorderWidths
		if item.Transform == nil {
			widths = snappedWidths(widths)
		}
		padding, pr := innerShape(border, radii(item.Radii), widths)
		if padding.W <= 0 || padding.H <= 0 {
			return nil
		}
		clip = roundedPath(padding, pr)
		// The shadow is everything around the hole. Its outer edge is out of
		// sight, and outside the hole.
		hole := grow(padding, -sh.Spread)
		hole.X += sh.X
		hole.Y += sh.Y
		far := grow(padding, visible*sh.Blur+1)
		if hole.W > 0 && hole.H > 0 {
			x, y := min(far.X, hole.X-1), min(far.Y, hole.Y-1)
			far.W, far.H = max(far.Right(), hole.Right()+1)-x, max(far.Bottom(), hole.Bottom()+1)-y
			far.X, far.Y = x, y
		}
		shape, rule = roundedPath(far, radii{}), paint.EvenOdd
		if hole.W > 0 && hole.H > 0 && (shape == nil || !appendRounded(shape, hole, shadowRadii(pr, -sh.Spread))) {
			return paint.ErrCoordinate
		}
	} else {
		r := grow(border, sh.Spread)
		r.X += sh.X
		r.Y += sh.Y
		if r.W <= 0 || r.H <= 0 {
			return nil
		}
		shape = roundedPath(r, shadowRadii(radii(item.Radii), sh.Spread))
		// Nothing is painted under the box itself.
		clip, clipRule = roundedPath(grow(r, visible*sh.Blur+2), radii{}), paint.EvenOdd
		if clip == nil || !appendRounded(clip, border, radii(item.Radii)) {
			return paint.ErrCoordinate
		}
	}
	if shape == nil || clip == nil {
		return paint.ErrCoordinate
	}
	if err := s.PushClipPath(ctx, clip, clipRule, tr); err != nil {
		return err
	}
	blur := sh.Blur
	if item.Transform != nil {
		blur *= math.Sqrt(math.Abs(tr.A*tr.D - tr.B*tr.C))
	}
	err := s.BlurPath(ctx, shape, rule, sh.Color, blur, tr)
	_ = s.PopClip()
	return err
}

func drawTextShadow(ctx context.Context, s *paint.Surface, item layout.DisplayItem) error {
	sh := item.Shadow
	if len(item.Glyphs) == 0 { // a decoration line
		r := item.Rect
		tr := paint.Affine{A: 1, D: 1, E: sh.X, F: sh.Y}
		if item.Transform == nil {
			r = snap(r, 1)
		} else {
			tr = *item.Transform
			tr.E += tr.A*sh.X + tr.C*sh.Y
			tr.F += tr.B*sh.X + tr.D*sh.Y
		}
		p := rectPath(r)
		if p == nil {
			return paint.ErrCoordinate
		}
		return s.BlurPath(ctx, p, paint.NonZero, sh.Color, sh.Blur*math.Sqrt(math.Abs(tr.A*tr.D-tr.B*tr.C)), tr)
	}
	move, err := baselineMove(item)
	if err != nil {
		return err
	}
	x, y, blur := sh.X, sh.Y, sh.Blur
	if m := item.Transform; m != nil {
		x, y = m.A*sh.X+m.C*sh.Y, m.B*sh.X+m.D*sh.Y
		blur *= math.Sqrt(math.Abs(m.A*m.D - m.B*m.C))
	}
	move.E += x
	move.F += y
	p := paint.NewPath(16384)
	for _, glyph := range item.Glyphs {
		if err := appendGlyph(p, glyph); err != nil {
			return err
		}
	}
	return s.BlurPath(ctx, p, paint.NonZero, sh.Color, blur, move)
}
