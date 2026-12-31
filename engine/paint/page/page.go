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
	for _, item := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch item.Kind {
		case layout.DisplayPushClip:
			r := item.Rect
			if err := surface.PushClipRect(ctx, r.X, r.Y, r.X+r.W, r.Y+r.H); err != nil {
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
		case layout.DisplayBackground, layout.DisplayBorder, layout.DisplayDecoration:
			if item.Color.A == 0 || item.Rect.W <= 0 || item.Rect.H <= 0 {
				continue
			}
			p := rectPath(item.Rect)
			if p == nil {
				return paint.ErrLimit
			}
			if err := surface.Fill(ctx, p, item.Color, paint.NonZero, paint.Identity); err != nil {
				return err
			}
		case layout.DisplayImage:
			picture, ok := item.Picture.(interface{ RGBA() *image.RGBA })
			if !ok || picture.RGBA() == nil {
				continue
			}
			if item.RepeatBox.W > 0 && item.RepeatBox.H > 0 {
				if err := surface.PushClipRect(ctx, item.RepeatBox.X, item.RepeatBox.Y, item.RepeatBox.X+item.RepeatBox.W, item.RepeatBox.Y+item.RepeatBox.H); err != nil {
					return err
				}
			}
			sampling := paint.SamplingGood
			if item.Nearest {
				sampling = paint.SamplingNearest
			}
			err := drawImageTiles(ctx, surface, picture.RGBA(), item, sampling)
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
			for _, glyph := range item.Glyphs {
				glyphs++
				if glyphs > 1_000_000 || len(glyph.Commands) > 4096 {
					return paint.ErrLimit
				}
				path := paint.NewPath(4096)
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
				if err := surface.Fill(ctx, path, item.Color, paint.NonZero, paint.Identity); err != nil {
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

func drawImageTiles(ctx context.Context, surface *paint.Surface, img *image.RGBA, item layout.DisplayItem, sampling paint.Sampling) error {
	src := paint.ImageRect{X: item.Source.X, Y: item.Source.Y, W: item.Source.W, H: item.Source.H}
	d := item.Dest
	sx, sy := item.TileStep.W, item.TileStep.H
	if sx <= 0 && sy <= 0 {
		return surface.DrawImage(ctx, img, src, paint.ImageRect{X: d.X, Y: d.Y, W: d.W, H: d.H}, paint.Identity, sampling)
	}
	box := item.RepeatBox
	if sx <= 0 {
		sx = d.W
	}
	if sy <= 0 {
		sy = d.H
	}
	firstX, firstY := d.X, d.Y
	if item.TileStep.W > 0 {
		firstX -= math.Ceil(max((d.X-box.X)/sx, 0)) * sx
	}
	if item.TileStep.H > 0 {
		firstY -= math.Ceil(max((d.Y-box.Y)/sy, 0)) * sy
	}
	if firstX > box.X {
		firstX -= math.Ceil((firstX-box.X)/sx) * sx
	}
	if firstY > box.Y {
		firstY -= math.Ceil((firstY-box.Y)/sy) * sy
	}
	cols := int(math.Ceil((box.X + box.W - firstX) / sx))
	rows := int(math.Ceil((box.Y + box.H - firstY) / sy))
	if cols < 0 || rows < 0 || int64(cols)*int64(rows) > 1_000_000 {
		return paint.ErrLimit
	}
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			tile := paint.ImageRect{X: firstX + float64(x)*sx, Y: firstY + float64(y)*sy, W: d.W, H: d.H}
			if err := surface.DrawImage(ctx, img, src, tile, paint.Identity, sampling); err != nil {
				return err
			}
		}
	}
	return nil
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
