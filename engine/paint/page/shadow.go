package page

import (
	"context"
	"math"

	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
	"github.com/go-text/typesetting/font/opentype"
)

func shadowRadii(a radii, spread float64) radii {
	for i := range a {
		for j, r := range a[i] {
			if r <= 0 {
				continue
			}
			change := spread
			if spread < 0 && r < -spread { // CSS Backgrounds 3 §6.2 small-radius rule
				change = spread * (1 - math.Pow(1-r/-spread, 2))
			}
			a[i][j] = max(0, r+change)
		}
	}
	return a
}

func drawShadow(ctx context.Context, s *paint.Surface, sh *layout.DisplayShadowData) error {
	if sh == nil || sh.Color.A == 0 {
		return nil
	}
	if sh.Blur > 512 {
		return paint.ErrLimit
	}
	if sh.Text {
		return drawTextShadow(ctx, s, sh)
	}
	border := snap(sh.Box, 0)
	if border.W <= 0 || border.H <= 0 {
		return nil
	}
	outerRadii := radii(sh.Radii)
	var shape, clip *paint.Path
	var rule paint.FillRule
	if sh.Inset {
		padding, pr := innerShape(border, outerRadii, sh.BorderWidths)
		if padding.W <= 0 || padding.H <= 0 {
			return nil
		}
		clip = roundedPath(padding, pr)
		hole := padding
		hole.X += sh.X + sh.Spread
		hole.Y += sh.Y + sh.Spread
		hole.W -= 2 * sh.Spread
		hole.H -= 2 * sh.Spread
		shape = paint.NewPath(128)
		margin := sh.Blur*2 + math.Abs(sh.X) + math.Abs(sh.Y) + math.Abs(sh.Spread) + 2
		ext := layout.Rect{X: -margin, Y: -margin, W: float64(s.Width()) + 2*margin, H: float64(s.Height()) + 2*margin}
		if !appendRounded(shape, ext, radii{}) {
			return paint.ErrCoordinate
		}
		if hole.W > 0 && hole.H > 0 && !appendRounded(shape, hole, shadowRadii(pr, -sh.Spread)) {
			return paint.ErrCoordinate
		}
		rule = paint.EvenOdd
	} else {
		r := border
		r.X += sh.X - sh.Spread
		r.Y += sh.Y - sh.Spread
		r.W += 2 * sh.Spread
		r.H += 2 * sh.Spread
		if r.W <= 0 || r.H <= 0 {
			return nil
		}
		shape = roundedPath(r, shadowRadii(outerRadii, sh.Spread))
		clip = paint.NewPath(128)
		if !appendRounded(clip, layout.Rect{W: float64(s.Width()), H: float64(s.Height())}, radii{}) || !appendRounded(clip, border, outerRadii) {
			return paint.ErrCoordinate
		}
		rule = paint.NonZero
	}
	if shape == nil || clip == nil {
		return paint.ErrCoordinate
	}
	clipRule := paint.NonZero
	if !sh.Inset {
		clipRule = paint.EvenOdd
	}
	if err := s.PushClipPath(ctx, clip, clipRule, paint.Identity); err != nil {
		return err
	}
	err := s.BlurPath(ctx, shape, rule, sh.Color, sh.Blur)
	pop := s.PopClip()
	if err != nil {
		return err
	}
	return pop
}

func drawTextShadow(ctx context.Context, s *paint.Surface, sh *layout.DisplayShadowData) error {
	p := paint.NewPath(16384)
	for _, g := range sh.Glyphs {
		if len(g.Commands) > 4096 {
			return paint.ErrLimit
		}
		for _, cmd := range g.Commands {
			v := cmd.Points
			var err error
			switch cmd.Op {
			case opentype.SegmentOpMoveTo:
				err = p.MoveTo(v[0]+sh.X, v[1]+sh.Y)
			case opentype.SegmentOpLineTo:
				err = p.LineTo(v[0]+sh.X, v[1]+sh.Y)
			case opentype.SegmentOpQuadTo:
				err = p.QuadTo(v[0]+sh.X, v[1]+sh.Y, v[2]+sh.X, v[3]+sh.Y)
			case opentype.SegmentOpCubeTo:
				err = p.CubicTo(v[0]+sh.X, v[1]+sh.Y, v[2]+sh.X, v[3]+sh.Y, v[4]+sh.X, v[5]+sh.Y)
			default:
				return paint.ErrPath
			}
			if err != nil {
				return err
			}
		}
	}
	for _, r := range sh.Decorations {
		r.X += sh.X
		r.Y += sh.Y
		if !appendRounded(p, r, radii{}) {
			return paint.ErrCoordinate
		}
	}
	return s.BlurPath(ctx, p, paint.NonZero, sh.Color, sh.Blur)
}
