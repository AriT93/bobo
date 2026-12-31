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
	groups := groupBounds(list, surface.Width(), surface.Height())
	var open []bool // for each group, whether it has a layer
	hidden := 0     // how many of them are inside a transparent one
	budget := surface.RemainingWork()
	for index, item := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if hidden > 0 && item.Kind != layout.DisplayPushGroup && item.Kind != layout.DisplayPopGroup && item.Kind != layout.DisplayPushClip && item.Kind != layout.DisplayPopClip {
			continue // clips may go on after the group
		}
		if item.Transform != nil && item.Kind != layout.DisplayText {
			if item.Transform.A*item.Transform.D-item.Transform.B*item.Transform.C == 0 {
				if item.Kind == layout.DisplayPushClip {
					if err := surface.PushClipRect(ctx, 0, 0, 0, 0); err != nil {
						return err
					}
					depth++
				}
				continue
			}
			item = scaleItem(item)
		}
		tr := paint.Identity
		if item.Transform != nil {
			tr = *item.Transform
		}
		switch item.Kind {
		case layout.DisplayPushGroup:
			if hidden > 0 || item.Opacity <= 0 {
				hidden++
				open = append(open, false)
				continue
			}
			b := groups[index]
			err := surface.PushGroup(item.Opacity, paint.ImageRect{X: b.X, Y: b.Y, W: b.W, H: b.H})
			// Without memory for a layer its content is painted opaque.
			if err != nil && err != paint.ErrLimit {
				return err
			}
			open = append(open, err == nil)
		case layout.DisplayPopGroup:
			if len(open) == 0 {
				return paint.ErrGroupUnderflow
			}
			layer := open[len(open)-1]
			open = open[:len(open)-1]
			if hidden > 0 {
				hidden--
			} else if layer {
				if err := surface.PopGroup(); err != nil {
					return err
				}
			}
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
			r := item.Rect
			if item.Transform == nil {
				r = snap(r, 0)
			}
			var err error
			if item.Radii != ([4][2]float64{}) {
				p := roundedPath(r, radii(item.Radii))
				if p == nil {
					return paint.ErrCoordinate
				}
				err = surface.PushClipPath(ctx, p, paint.NonZero, tr)
			} else if item.Transform != nil {
				err = surface.PushClipPath(ctx, rectPath(r), paint.NonZero, tr)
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
			r := item.Rect
			if item.Transform == nil {
				r = snap(r, least)
			}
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
			if err := surface.Fill(ctx, p, item.Color, paint.NonZero, tr); err != nil {
				return err
			}
		case layout.DisplayImage:
			picture, ok := item.Picture.(interface{ RGBA() *image.RGBA })
			if item.Gradient == nil && (!ok || picture.RGBA() == nil) {
				continue
			}
			if item.Transform != nil {
				// Rotated and mirrored tiles retain their local geometry.
			} else if item.TileStep.W <= 0 && item.TileStep.H <= 0 {
				item.Dest = snap(item.Dest, 1)
			} else {
				item.Dest.X, item.Dest.Y = math.Round(item.Dest.X), math.Round(item.Dest.Y)
			}
			if item.Transform == nil {
				item.RepeatBox = snap(item.RepeatBox, 0)
			}
			if item.Transform != nil && item.Radii == ([4][2]float64{}) && item.Dest == item.RepeatBox {
				// The picture ends there by itself: with a clip its smooth
				// edges would count twice.
				item.TileStep, item.RepeatBox = layout.Rect{}, layout.Rect{}
			}
			if item.RepeatBox.W > 0 && item.RepeatBox.H > 0 {
				var err error
				if item.Radii != ([4][2]float64{}) {
					p := roundedPath(item.RepeatBox, radii(item.Radii))
					if p == nil {
						return paint.ErrCoordinate
					}
					err = surface.PushClipPath(ctx, p, paint.NonZero, tr)
				} else if item.Transform != nil {
					err = surface.PushClipPath(ctx, rectPath(item.RepeatBox), paint.NonZero, tr)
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
			if item.Transform != nil && tiled(item) {
				err = drawFlatTiles(ctx, surface, picture, item, sampling)
			} else if item.Gradient != nil {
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
	if depth != 0 || len(open) != 0 {
		return paint.ErrLimit
	}
	return nil
}

// groupBounds unions each group's visible commands once, from the leaves up.
// Shadow blur reaches less than four blur radii in the rasterizer.
func groupBounds(list []layout.DisplayItem, width, height int) map[int]layout.Rect {
	result := make(map[int]layout.Rect)
	type group struct {
		index int
		rect  layout.Rect
		has   bool
	}
	var stack []group
	add := func(g *group, r layout.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		x0, y0 := math.Max(0, r.X), math.Max(0, r.Y)
		x1, y1 := math.Min(float64(width), r.X+r.W), math.Min(float64(height), r.Y+r.H)
		if x1 <= x0 || y1 <= y0 {
			return
		}
		r = layout.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		if !g.has {
			g.rect, g.has = r, true
			return
		}
		x0, y0 = math.Min(g.rect.X, r.X), math.Min(g.rect.Y, r.Y)
		x1, y1 = math.Max(g.rect.X+g.rect.W, r.X+r.W), math.Max(g.rect.Y+g.rect.H, r.Y+r.H)
		g.rect = layout.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	for i, item := range list {
		switch item.Kind {
		case layout.DisplayPushGroup:
			stack = append(stack, group{index: i})
		case layout.DisplayPopGroup:
			if len(stack) == 0 {
				continue
			}
			g := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			result[g.index] = g.rect
			if len(stack) > 0 && g.has {
				add(&stack[len(stack)-1], g.rect)
			}
		default:
			if len(stack) == 0 {
				continue
			}
			r := item.Rect
			if item.Kind == layout.DisplayImage {
				r = item.Dest
				if item.RepeatBox.W > 0 && item.RepeatBox.H > 0 {
					r = item.RepeatBox
				}
			}
			if item.Kind == layout.DisplayText {
				pad := 2 * item.FontSize
				r = layout.Rect{X: r.X - pad, Y: r.Y - pad, W: r.W + 2*pad, H: r.H + 2*pad}
			}
			if item.Kind == layout.DisplayShadow && item.Shadow != nil {
				sh := item.Shadow
				pad := math.Abs(sh.X) + math.Abs(sh.Y) + 4*sh.Blur + math.Abs(sh.Spread) + 2
				if m := item.Transform; m != nil && mappedText(item) {
					pad *= max(1, math.Hypot(m.A, m.B), math.Hypot(m.C, m.D))
				}
				if pad > float64(width+height) || math.IsInf(pad, 0) {
					r = layout.Rect{W: float64(width), H: float64(height)}
				} else {
					r = layout.Rect{X: r.X - pad, Y: r.Y - pad, W: r.W + 2*pad, H: r.H + 2*pad}
				}
			}
			if item.Transform != nil && !mappedText(item) {
				r = mappedRect(r, *item.Transform)
			}
			if item.Kind != layout.DisplayPushClip && item.Kind != layout.DisplayPopClip {
				add(&stack[len(stack)-1], grow(r, 1)) // boxes move to whole pixels
			}
		}
	}
	return result
}

// baselineMove puts the baseline on a whole pixel, as the boxes are.
func baselineMove(item layout.DisplayItem) (paint.Affine, error) {
	move, d, along := paint.Identity, math.Round(item.Baseline)-item.Baseline, 0.0
	if item.Vertical {
		// The block may begin between pixels: its lines go with it.
		along = math.Round(item.BlockY) - item.BlockY
	}
	if item.Transform != nil && (item.Transform.B != 0 || item.Transform.C != 0 || item.Transform.A <= 0 || item.Transform.D <= 0) {
		d, along = 0, 0
	}
	if !finite(d) || !finite(along) {
		return move, paint.ErrCoordinate
	}
	if item.Vertical {
		move.E, move.F = d, along
	} else {
		move.F = d
	}
	return move, nil
}

// mappedText reports whether the glyphs and the rectangle of an item are in
// viewport coordinates although it has a transform.
func mappedText(item layout.DisplayItem) bool {
	return item.Kind == layout.DisplayText || item.Kind == layout.DisplayShadow && len(item.Glyphs) > 0
}

func mappedRect(r layout.Rect, m paint.Affine) layout.Rect {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float64{{r.X, r.Y}, {r.Right(), r.Y}, {r.X, r.Bottom()}, {r.Right(), r.Bottom()}} {
		x, y := m.A*p[0]+m.C*p[1]+m.E, m.B*p[0]+m.D*p[1]+m.F
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return layout.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// Positive axis-aligned scales use the existing snapped viewport path.
func scaleItem(item layout.DisplayItem) layout.DisplayItem {
	m := item.Transform
	if m == nil || m.B != 0 || m.C != 0 || m.A <= 0 || m.D <= 0 {
		return item
	}
	item.Rect = mappedRect(item.Rect, *m)
	item.Dest = mappedRect(item.Dest, *m)
	item.RepeatBox = mappedRect(item.RepeatBox, *m)
	item.TileStep.W *= m.A
	item.TileStep.H *= m.D
	for i := range item.Radii {
		item.Radii[i][0] *= m.A
		item.Radii[i][1] *= m.D
	}
	for i := range item.BorderWidths {
		if i%2 == 0 {
			item.BorderWidths[i] *= m.D
		} else {
			item.BorderWidths[i] *= m.A
		}
	}
	if item.Shadow != nil {
		sh := *item.Shadow
		sh.X *= m.A
		sh.Y *= m.D
		sh.Blur *= math.Sqrt(m.A * m.D)
		sh.Spread *= math.Sqrt(m.A * m.D)
		item.Shadow = &sh
	}
	item.Transform = nil
	return item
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

// tiled reports whether more than one tile of a repeated picture shows.
func tiled(item layout.DisplayItem) bool {
	d, box := item.Dest, item.RepeatBox
	return item.TileStep.W > 0 && (d.X > box.X || d.X+item.TileStep.W < box.Right()) ||
		item.TileStep.H > 0 && (d.Y > box.Y || d.Y+item.TileStep.H < box.Bottom())
}

// drawFlatTiles paints the tiles of a rotated box on a surface of its own and
// draws that as one picture, so that no seams show between them.
func drawFlatTiles(ctx context.Context, surface *paint.Surface, picture interface{ RGBA() *image.RGBA }, item layout.DisplayItem, sampling paint.Sampling) error {
	box, tr := item.RepeatBox, *item.Transform
	if box.W > 8192 || box.H > 8192 {
		return nil // shortcut: a larger rotated pattern is left out
	}
	w, h := int(math.Ceil(box.W)), int(math.Ceil(box.H))
	if err := surface.ReserveWork(int64(w) * int64(h) * 8); err != nil {
		return err
	}
	flat, err := paint.NewSurface(w, h, paint.Limits{})
	if err != nil {
		return nil
	}
	item.Transform = nil
	item.Dest.X -= box.X
	item.Dest.Y -= box.Y
	item.RepeatBox.X, item.RepeatBox.Y = 0, 0
	if item.Gradient != nil {
		err = drawGradientTiles(ctx, flat, item)
	} else {
		err = drawImageTiles(ctx, flat, picture.RGBA(), item, sampling)
	}
	if err != nil {
		return err
	}
	img := &image.RGBA{Pix: flat.Pixels(), Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	r := paint.ImageRect{W: float64(w), H: float64(h)}
	return surface.DrawImage(ctx, img, r, paint.ImageRect{X: box.X, Y: box.Y, W: r.W, H: r.H}, tr, sampling)
}

// maxGradientTiles is how many tiles are filled one by one. More of them are
// copies of one picture.
const maxGradientTiles = 64

func drawGradientTiles(ctx context.Context, surface *paint.Surface, item layout.DisplayItem) error {
	d := item.Dest
	tr := paint.Identity
	if item.Transform != nil {
		tr = *item.Transform
	}
	if d.W <= 0 || d.H <= 0 {
		return nil
	}
	fill := func(s *paint.Surface, r layout.Rect) error {
		// the gradient is laid out for d; r is d moved, on whole pixels
		src := *item.Gradient
		m := src.Transform
		sx, sy := r.W/d.W, r.H/d.H
		src.Transform = paint.Affine{A: m.A * sx, B: m.B * sy, C: m.C * sx, D: m.D * sy, E: m.E*sx + r.X, F: m.F*sy + r.Y}
		return s.FillSource(ctx, rectPath(r), src, paint.NonZero, tr)
	}
	step := item.TileStep
	if step.W <= 0 && step.H <= 0 {
		return fill(surface, d)
	}
	area := item.RepeatBox
	if item.Transform == nil {
		area = area.Intersect(layout.Rect{W: float64(surface.Width()), H: float64(surface.Height())})
	}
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
	if step.W <= 0 {
		x0, x1 = 0, 0
	}
	if step.H <= 0 {
		y0, y1 = 0, 0
	}
	if (x1-x0+1)*(y1-y0+1) <= maxGradientTiles {
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				r := layout.Rect{X: d.X + x*step.W, Y: d.Y + y*step.H, W: d.W, H: d.H}
				if item.Transform == nil {
					r = snap(r, 0)
				}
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
	tr := paint.Identity
	if item.Transform != nil {
		tr = *item.Transform
	}
	sx, sy := item.TileStep.W, item.TileStep.H
	if sx <= 0 && sy <= 0 {
		return surface.DrawImage(ctx, img, src, paint.ImageRect{X: d.X, Y: d.Y, W: d.W, H: d.H}, tr, sampling)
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
