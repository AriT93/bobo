// Package page draws a layout display list on a bounded paint surface.
package page

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"

	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
	"github.com/go-text/typesetting/font/opentype"
)

// Draw clears the canvas to white, then draws the list in paint order.
func Draw(ctx context.Context, surface *paint.Surface, list []layout.DisplayItem) error {
	if surface == nil {
		return errors.New("page: nil surface")
	}
	if len(list) > 1_000_000 {
		return paint.ErrLimit
	}
	white := layout.Rect{W: float64(surface.Width()), H: float64(surface.Height())}
	if err := surface.Fill(ctx, rectPath(white), color.NRGBA{R: 255, G: 255, B: 255, A: 255}, paint.NonZero, paint.Identity); err != nil {
		return err
	}
	depth, glyphs := 0, 0
	budget := surface.RemainingWork()
	for _, item := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch item.Kind {
		case layout.DisplayShadow:
			// A shadow is decoration: when half of the page's work is spent, or
			// a shadow is too large, the page goes on without it.
			if surface.RemainingWork() < budget/2 {
				continue
			}
			_ = drawShadow(ctx, surface, item)
			if err := ctx.Err(); err != nil {
				return err
			}
		case layout.DisplayPushClip:
			r := snap(item.Rect, 0)
			var err error
			if item.Radii != ([4][2]float64{}) {
				p := roundedPath(r, radii(item.Radii))
				if p == nil {
					return paint.ErrCoordinate
				}
				err = surface.PushClipPath(ctx, p, paint.NonZero, paint.Identity)
			} else {
				err = surface.PushClipRect(ctx, r.X, r.Y, r.X+r.W, r.Y+r.H)
			}
			if err != nil {
				return err
			}
			depth++
		case layout.DisplayPopClip:
			if depth == 0 {
				return paint.ErrLimit
			}
			if err := surface.PopClip(); err != nil {
				return err
			}
			depth--
		case layout.DisplayBorder:
			if err := drawBorder(ctx, surface, item); err != nil {
				return err
			}
		case layout.DisplayBackground, layout.DisplayDecoration:
			if item.Color.A == 0 || item.Rect.W <= 0 || item.Rect.H <= 0 {
				continue
			}
			least := 0.0
			if item.Kind != layout.DisplayBackground {
				least = 1 // a thin line does not vanish
			}
			r := snap(item.Rect, least)
			if r.W == 0 || r.H == 0 {
				continue
			}
			p := rectPath(r)
			if item.Radii != ([4][2]float64{}) {
				p = roundedPath(r, radii(item.Radii))
			}
			if p == nil {
				return paint.ErrLimit
			}
			if err := surface.Fill(ctx, p, item.Color, paint.NonZero, paint.Identity); err != nil {
				return err
			}
		case layout.DisplayImage:
			picture, ok := item.Picture.(interface{ RGBA() *image.RGBA })
			if item.Gradient == nil && (!ok || picture.RGBA() == nil) {
				continue
			}
			if item.TileStep.W <= 0 && item.TileStep.H <= 0 {
				item.Dest = snap(item.Dest, 1)
			} else {
				item.Dest.X, item.Dest.Y = math.Round(item.Dest.X), math.Round(item.Dest.Y)
			}
			item.RepeatBox = snap(item.RepeatBox, 0)
			if item.RepeatBox.W > 0 && item.RepeatBox.H > 0 {
				var err error
				if item.Radii != ([4][2]float64{}) {
					p := roundedPath(item.RepeatBox, radii(item.Radii))
					if p == nil {
						return paint.ErrCoordinate
					}
					err = surface.PushClipPath(ctx, p, paint.NonZero, paint.Identity)
				} else {
					err = surface.PushClipRect(ctx, item.RepeatBox.X, item.RepeatBox.Y, item.RepeatBox.X+item.RepeatBox.W, item.RepeatBox.Y+item.RepeatBox.H)
				}
				if err != nil {
					return err
				}
			}
			sampling := paint.SamplingGood
			if item.Nearest {
				sampling = paint.SamplingNearest
			}
			var err error
			if item.Gradient != nil {
				err = drawGradientTiles(ctx, surface, item)
			} else {
				err = drawImageTiles(ctx, surface, picture.RGBA(), item, sampling)
			}
			if item.RepeatBox.W > 0 && item.RepeatBox.H > 0 {
				_ = surface.PopClip()
			}
			if err != nil {
				return err
			}
		case layout.DisplayText:
			if item.Color.A == 0 {
				continue
			}
			move, err := baselineMove(item)
			if err != nil {
				return err
			}
			for _, glyph := range item.Glyphs {
				glyphs++
				if glyphs > 1_000_000 || len(glyph.Commands) > 4096 {
					return paint.ErrLimit
				}
				path := paint.NewPath(4096)
				if err := appendGlyph(path, glyph); err != nil {
					return err
				}
				if err := surface.Fill(ctx, path, item.Color, paint.NonZero, move); err != nil {
					return err
				}
			}
		}
	}
	if depth != 0 {
		return paint.ErrLimit
	}
	return nil
}

// baselineMove puts the baseline on a whole pixel, as the boxes are.
func baselineMove(item layout.DisplayItem) (paint.Affine, error) {
	move, d := paint.Identity, math.Round(item.Baseline)-item.Baseline
	if !finite(d) {
		return move, paint.ErrCoordinate
	}
	if item.Vertical {
		move.E = d
	} else {
		move.F = d
	}
	return move, nil
}

func appendGlyph(path *paint.Path, glyph layout.DisplayGlyph) error {
	for _, cmd := range glyph.Commands {
		v := cmd.Points
		var err error
		switch cmd.Op {
		case opentype.SegmentOpMoveTo:
			err = path.MoveTo(v[0], v[1])
		case opentype.SegmentOpLineTo:
			err = path.LineTo(v[0], v[1])
		case opentype.SegmentOpQuadTo:
			err = path.QuadTo(v[0], v[1], v[2], v[3])
		case opentype.SegmentOpCubeTo:
			err = path.CubicTo(v[0], v[1], v[2], v[3], v[4], v[5])
		default:
			return paint.ErrPath
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// maxGradientTiles is how many tiles are filled one by one. More of them are
// copies of one picture.
const maxGradientTiles = 64

func drawGradientTiles(ctx context.Context, surface *paint.Surface, item layout.DisplayItem) error {
	d := item.Dest
	if d.W <= 0 || d.H <= 0 {
		return nil
	}
	fill := func(s *paint.Surface, r layout.Rect) error {
		// the gradient is laid out for d; r is d moved, on whole pixels
		src := *item.Gradient
		m := src.Transform
		sx, sy := r.W/d.W, r.H/d.H
		src.Transform = paint.Affine{A: m.A * sx, B: m.B * sy, C: m.C * sx, D: m.D * sy, E: m.E*sx + r.X, F: m.F*sy + r.Y}
		return s.FillSource(ctx, rectPath(r), src, paint.NonZero, paint.Identity)
	}
	step := item.TileStep
	if step.W <= 0 && step.H <= 0 {
		return fill(surface, d)
	}
	area := item.RepeatBox.Intersect(layout.Rect{W: float64(surface.Width()), H: float64(surface.Height())})
	if area.W <= 0 || area.H <= 0 {
		return nil
	}
	// The tiles that show, as step numbers.
	span := func(at, size, step, from, to float64) (float64, float64) {
		if step <= 0 {
			return 0, 0
		}
		return math.Floor((from-at-size)/step) + 1, math.Ceil((to-at)/step) - 1
	}
	x0, x1 := span(d.X, d.W, step.W, area.X, area.Right())
	y0, y1 := span(d.Y, d.H, step.H, area.Y, area.Bottom())
	if (x1-x0+1)*(y1-y0+1) <= maxGradientTiles {
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				r := snap(layout.Rect{X: d.X + x*step.W, Y: d.Y + y*step.H, W: d.W, H: d.H}, 0)
				if r.W <= 0 || r.H <= 0 {
					continue
				}
				if err := fill(surface, r); err != nil {
					return err
				}
			}
		}
		return nil
	}
	w, h := int(math.Ceil(d.W)), int(math.Ceil(d.H))
	if err := surface.ReserveWork(int64(w) * int64(h) * 8); err != nil {
		return err
	}
	tile, err := paint.NewSurface(w, h, paint.Limits{})
	if err != nil {
		return err
	}
	if err := fill(tile, layout.Rect{W: float64(w), H: float64(h)}); err != nil {
		return err
	}
	img := &image.RGBA{Pix: tile.Pixels(), Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	box := item.RepeatBox
	return surface.DrawImageTiled(ctx, img, paint.ImageRect{W: float64(w), H: float64(h)}, paint.ImageRect{X: d.X, Y: d.Y, W: d.W, H: d.H}, step.W, step.H, paint.ImageRect{X: box.X, Y: box.Y, W: box.W, H: box.H}, paint.SamplingGood)
}

func drawImageTiles(ctx context.Context, surface *paint.Surface, img *image.RGBA, item layout.DisplayItem, sampling paint.Sampling) error {
	src := paint.ImageRect{X: item.Source.X, Y: item.Source.Y, W: item.Source.W, H: item.Source.H}
	d := item.Dest
	sx, sy := item.TileStep.W, item.TileStep.H
	if sx <= 0 && sy <= 0 {
		return surface.DrawImage(ctx, img, src, paint.ImageRect{X: d.X, Y: d.Y, W: d.W, H: d.H}, paint.Identity, sampling)
	}
	box := item.RepeatBox
	return surface.DrawImageTiled(ctx, img, src, paint.ImageRect{X: d.X, Y: d.Y, W: d.W, H: d.H}, sx, sy, paint.ImageRect{X: box.X, Y: box.Y, W: box.W, H: box.H}, sampling)
}

// snap moves the edges of a box to whole pixels, as browsers do, so that boxes
// that touch or cover each other show no blended line between them. A size of
// more than zero stays at least least.
func snap(r layout.Rect, least float64) layout.Rect {
	x, y := math.Round(r.X), math.Round(r.Y)
	w, h := math.Round(r.X+r.W)-x, math.Round(r.Y+r.H)-y
	if r.W > 0 {
		w = max(w, least)
	}
	if r.H > 0 {
		h = max(h, least)
	}
	return layout.Rect{X: x, Y: y, W: w, H: h}
}

func rectPath(r layout.Rect) *paint.Path {
	if r.W <= 0 || r.H <= 0 || !finite(r.X) || !finite(r.Y) || !finite(r.W) || !finite(r.H) {
		return nil
	}
	p := paint.NewPath(4)
	if p.MoveTo(r.X, r.Y) != nil || p.LineTo(r.X+r.W, r.Y) != nil || p.LineTo(r.X+r.W, r.Y+r.H) != nil || p.LineTo(r.X, r.Y+r.H) != nil || p.Close() != nil {
		return nil
	}
	return p
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
