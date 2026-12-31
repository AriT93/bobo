package page

import (
	"context"
	"image/color"
	"math"

	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
)

type radii [4][2]float64

func roundedPath(r layout.Rect, radii radii) *paint.Path {
	if r.W <= 0 || r.H <= 0 || !finite(r.X) || !finite(r.Y) || !finite(r.W) || !finite(r.H) {
		return nil
	}
	for _, corner := range radii {
		for _, v := range corner {
			if !finite(v) || v < 0 {
				return nil
			}
		}
	}
	p := paint.NewPath(64)
	if !appendRounded(p, r, radii) {
		return nil
	}
	return p
}

func appendRounded(p *paint.Path, r layout.Rect, a radii) bool {
	x, y, w, h := r.X, r.Y, r.W, r.H
	const k = 0.5522847498307936
	move := p.MoveTo(x+a[0][0], y)
	line := func(x, y float64) bool { return p.LineTo(x, y) == nil }
	curve := func(x1, y1, x2, y2, x3, y3 float64) bool { return p.CubicTo(x1, y1, x2, y2, x3, y3) == nil }
	if move != nil || !line(x+w-a[1][0], y) {
		return false
	}
	if a[1][0] > 0 && a[1][1] > 0 {
		if !curve(x+w-a[1][0]+k*a[1][0], y, x+w, y+a[1][1]-k*a[1][1], x+w, y+a[1][1]) {
			return false
		}
	} else if !line(x+w, y) {
		return false
	}
	if !line(x+w, y+h-a[2][1]) {
		return false
	}
	if a[2][0] > 0 && a[2][1] > 0 {
		if !curve(x+w, y+h-a[2][1]+k*a[2][1], x+w-a[2][0]+k*a[2][0], y+h, x+w-a[2][0], y+h) {
			return false
		}
	} else if !line(x+w, y+h) {
		return false
	}
	if !line(x+a[3][0], y+h) {
		return false
	}
	if a[3][0] > 0 && a[3][1] > 0 {
		if !curve(x+a[3][0]-k*a[3][0], y+h, x, y+h-a[3][1]+k*a[3][1], x, y+h-a[3][1]) {
			return false
		}
	} else if !line(x, y+h) {
		return false
	}
	if !line(x, y+a[0][1]) {
		return false
	}
	if a[0][0] > 0 && a[0][1] > 0 {
		if !curve(x, y+a[0][1]-k*a[0][1], x+a[0][0]-k*a[0][0], y, x+a[0][0], y) {
			return false
		}
	} else if !line(x, y) {
		return false
	}
	return p.Close() == nil
}

func innerShape(r layout.Rect, a radii, widths [4]float64) (layout.Rect, radii) {
	t, rt, b, l := widths[0], widths[1], widths[2], widths[3]
	r.X += l
	r.Y += t
	r.W = max(0, r.W-l-rt)
	r.H = max(0, r.H-t-b)
	for i, cut := range [4][2]float64{{l, t}, {rt, t}, {rt, b}, {l, b}} {
		a[i][0] = max(0, a[i][0]-cut[0])
		a[i][1] = max(0, a[i][1]-cut[1])
	}
	return r, a
}

func ringPath(outer layout.Rect, a radii, widths [4]float64) *paint.Path {
	p := roundedPath(outer, a)
	if p == nil {
		return nil
	}
	inner, ia := innerShape(outer, a, widths)
	if inner.W > 0 && inner.H > 0 && !appendRounded(p, inner, ia) {
		return nil
	}
	return p
}

func appendSideClip(p *paint.Path, outer, inner layout.Rect, side int) bool {
	x, y, xx, yy := outer.X, outer.Y, outer.Right(), outer.Bottom()
	ix, iy, ixx, iyy := inner.X, inner.Y, inner.Right(), inner.Bottom()
	var pts [4][2]float64
	switch side {
	case 0:
		pts = [4][2]float64{{x, y}, {xx, y}, {ixx, iy}, {ix, iy}}
	case 1:
		pts = [4][2]float64{{xx, y}, {xx, yy}, {ixx, iyy}, {ixx, iy}}
	case 2:
		pts = [4][2]float64{{xx, yy}, {x, yy}, {ix, iyy}, {ixx, iyy}}
	default:
		pts = [4][2]float64{{x, yy}, {x, y}, {ix, iy}, {ix, iyy}}
	}
	if p.MoveTo(pts[0][0], pts[0][1]) != nil {
		return false
	}
	for _, pt := range pts[1:] {
		if p.LineTo(pt[0], pt[1]) != nil {
			return false
		}
	}
	return p.Close() == nil
}

func sideClip(outer, inner layout.Rect, side int) *paint.Path {
	p := paint.NewPath(4)
	if !appendSideClip(p, outer, inner, side) {
		return nil
	}
	return p
}

func snappedWidths(v [4]float64) [4]float64 {
	for i, w := range v {
		if !finite(w) || w <= 0 {
			v[i] = 0
		} else {
			v[i] = max(1, math.Floor(w))
		}
	}
	return v
}

func drawBorder(ctx context.Context, s *paint.Surface, item layout.DisplayItem) error {
	r := snap(item.Rect, 0)
	if r.W <= 0 || r.H <= 0 {
		return nil
	}
	a := radii(item.Radii)
	w := snappedWidths(item.BorderWidths)
	for i := range w {
		if w[i] > r.W && i%2 == 1 {
			w[i] = r.W
		}
		if w[i] > r.H && i%2 == 0 {
			w[i] = r.H
		}
	}
	if w == ([4]float64{}) {
		return nil
	}
	inner, _ := innerShape(r, a, w)
	ring := ringPath(r, a, w)
	if ring == nil {
		return paint.ErrCoordinate
	}
	// One fill avoids seams and repeated alpha blending at equal-color joins.
	all := true
	for i := 1; i < 4; i++ {
		if item.BorderColors[i] != item.BorderColors[0] || item.BorderStyles[i] != "solid" {
			all = false
		}
	}
	if item.BorderStyles[0] != "solid" {
		all = false
	}
	if all {
		return s.Fill(ctx, ring, item.BorderColors[0], paint.EvenOdd, paint.Identity)
	}
	pattern := item.BorderStyles[0]
	uniform := (pattern == "dashed" || pattern == "dotted") && w[0] > 0
	for i := 1; i < 4; i++ {
		uniform = uniform && w[i] == w[0] && item.BorderStyles[i] == pattern && item.BorderColors[i] == item.BorderColors[0]
	}
	if uniform {
		return patternedRing(ctx, s, pattern, item.BorderColors[0], r, a, w[0], ring)
	}
	var done [4]bool
	for side := 0; side < 4; side++ {
		if done[side] || item.BorderStyles[side] != "solid" || w[side] == 0 || item.BorderColors[side].A == 0 {
			continue
		}
		group := paint.NewPath(16)
		for j := side; j < 4; j++ {
			if item.BorderStyles[j] == "solid" && w[j] > 0 && item.BorderColors[j] == item.BorderColors[side] {
				if !appendSideClip(group, r, inner, j) {
					return paint.ErrCoordinate
				}
				done[j] = true
			}
		}
		if err := s.PushClipPath(ctx, group, paint.NonZero, paint.Identity); err != nil {
			return err
		}
		err := s.Fill(ctx, ring, item.BorderColors[side], paint.EvenOdd, paint.Identity)
		_ = s.PopClip()
		if err != nil {
			return err
		}
	}
	for side := 0; side < 4; side++ {
		if done[side] {
			continue
		}
		if w[side] == 0 || item.BorderColors[side].A == 0 {
			continue
		}
		clip := sideClip(r, inner, side)
		if clip == nil {
			return paint.ErrCoordinate
		}
		if err := s.PushClipPath(ctx, clip, paint.NonZero, paint.Identity); err != nil {
			return err
		}
		err := drawBorderSide(ctx, s, item.BorderStyles[side], item.BorderColors[side], side, r, a, w, ring)
		_ = s.PopClip()
		if err != nil {
			return err
		}
	}
	return nil
}

func patternedRing(ctx context.Context, s *paint.Surface, style string, c color.NRGBA, r layout.Rect, a radii, width float64, ring *paint.Path) error {
	r.X += width / 2
	r.Y += width / 2
	r.W -= width
	r.H -= width
	if r.W <= 0 || r.H <= 0 {
		return s.Fill(ctx, ring, c, paint.EvenOdd, paint.Identity)
	}
	for i := range a {
		a[i][0] = max(0, a[i][0]-width/2)
		a[i][1] = max(0, a[i][1]-width/2)
	}
	p := roundedPath(r, a)
	if p == nil {
		return paint.ErrCoordinate
	}
	perimeter := 2 * (r.W + r.H)
	dash, gap, cap := 2*width, width, paint.ButtCap
	if width < 3 {
		dash, gap = 3*width, width
	}
	if style == "dotted" {
		dash, gap, cap = 0, 2*width, paint.RoundCap
		if width <= 1 {
			cap = paint.SquareCap
		}
	}
	n := math.Max(1, math.Round(perimeter/(dash+gap)))
	if n > 10000 {
		return s.Fill(ctx, ring, c, paint.EvenOdd, paint.Identity)
	}
	scale := perimeter / n / (dash + gap)
	if dash == 0 {
		dash = 0
		gap = perimeter / n
	} else {
		dash *= scale
		gap *= scale
	}
	stroke, err := paint.Stroke(ctx, p, paint.StrokeStyle{Width: width, Cap: cap, Dashes: []float64{dash, gap}}, paint.Identity, 200004)
	if err == paint.ErrLimit {
		return s.Fill(ctx, ring, c, paint.EvenOdd, paint.Identity)
	}
	if err != nil {
		return err
	}
	return s.Fill(ctx, stroke, c, paint.NonZero, paint.Identity)
}

// Chromium's border shade uses a 0.33 shift in the largest sRGB channel.
// Its light edge is the original color unless that is too close to the dark edge.
func shadeBorder(c color.NRGBA, dark bool) color.NRGBA {
	v := float64(max(c.R, max(c.G, c.B))) / 255
	if dark {
		if v == 0 {
			return c
		}
		m := max(0, (v-.33)/v)
		c.R = uint8(math.Round(float64(c.R) * m))
		c.G = uint8(math.Round(float64(c.G) * m))
		c.B = uint8(math.Round(float64(c.B) * m))
		return c
	}
	if c.R >= 150 || c.G >= 92 {
		return c
	}
	d := shadeBorder(c, true)
	lum := func(c color.NRGBA) float64 {
		channel := func(x uint8) float64 {
			v := float64(x) / 255
			if v <= .04045 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .2126*channel(c.R) + .7152*channel(c.G) + .0722*channel(c.B)
	}
	l1, l2 := lum(c), lum(d)
	if (l1+.05)/(l2+.05) >= 1.75 {
		return c
	}
	if v == 0 {
		c.R, c.G, c.B = 84, 84, 84
		return c
	}
	m := min(1, v+.33) / v
	c.R = uint8(math.Round(min(255, float64(c.R)*m)))
	c.G = uint8(math.Round(min(255, float64(c.G)*m)))
	c.B = uint8(math.Round(min(255, float64(c.B)*m)))
	return c
}

func drawBorderSide(ctx context.Context, s *paint.Surface, style string, c color.NRGBA, side int, r layout.Rect, a radii, w [4]float64, ring *paint.Path) error {
	switch style {
	case "double":
		if w[side] < 3 {
			return s.Fill(ctx, ring, c, paint.EvenOdd, paint.Identity)
		}
		var thirds [4]float64
		for i := range thirds {
			thirds[i] = math.Floor(w[i] / 3)
		}
		outer := ringPath(r, a, thirds)
		if outer == nil {
			return paint.ErrCoordinate
		}
		if err := s.Fill(ctx, outer, c, paint.EvenOdd, paint.Identity); err != nil {
			return err
		}
		middle, ma := innerShape(r, a, [4]float64{w[0] - thirds[0], w[1] - thirds[1], w[2] - thirds[2], w[3] - thirds[3]})
		inner := ringPath(middle, ma, thirds)
		if inner == nil {
			return paint.ErrCoordinate
		}
		return s.Fill(ctx, inner, c, paint.EvenOdd, paint.Identity)
	case "inset", "outset", "groove", "ridge":
		light := side == 1 || side == 2
		if style == "outset" || style == "ridge" {
			light = !light
		}
		if style == "groove" || style == "ridge" {
			var half [4]float64
			for i := range half {
				half[i] = math.Floor(w[i] / 2)
			}
			outer := ringPath(r, a, half)
			if outer == nil {
				return paint.ErrCoordinate
			}
			if err := s.Fill(ctx, outer, shadeBorder(c, !light), paint.EvenOdd, paint.Identity); err != nil {
				return err
			}
			middle, ma := innerShape(r, a, half)
			for i := range half {
				half[i] = w[i] - half[i]
			}
			inner := ringPath(middle, ma, half)
			if inner == nil {
				return paint.ErrCoordinate
			}
			return s.Fill(ctx, inner, shadeBorder(c, light), paint.EvenOdd, paint.Identity)
		}
		return s.Fill(ctx, ring, shadeBorder(c, !light), paint.EvenOdd, paint.Identity)
	case "dashed", "dotted":
		return patternedSide(ctx, s, style, c, side, r, w)
	default:
		return s.Fill(ctx, ring, c, paint.EvenOdd, paint.Identity)
	}
}

func patternedSide(ctx context.Context, s *paint.Surface, style string, c color.NRGBA, side int, r layout.Rect, w [4]float64) error {
	width := w[side]
	if width <= 0 {
		return nil
	}
	var x1, y1, x2, y2 float64
	switch side {
	case 0:
		x1, y1, x2, y2 = r.X, r.Y+width/2, r.Right(), r.Y+width/2
	case 1:
		x1, y1, x2, y2 = r.Right()-width/2, r.Y, r.Right()-width/2, r.Bottom()
	case 2:
		x1, y1, x2, y2 = r.X, r.Bottom()-width/2, r.Right(), r.Bottom()-width/2
	case 3:
		x1, y1, x2, y2 = r.X+width/2, r.Y, r.X+width/2, r.Bottom()
	}
	length := math.Hypot(x2-x1, y2-y1)
	unit := 2 * width
	if width < 3 {
		unit = 3 * width
	}
	if style == "dotted" {
		unit = width
	}
	n := int(math.Floor(length / (unit * 2)))
	if style == "dotted" {
		n = int(math.Floor(length / (unit * 2)))
	}
	if n > 100000 || n < 1 {
		p := paint.NewPath(2)
		_ = p.MoveTo(x1, y1)
		_ = p.LineTo(x2, y2)
		stroke, err := paint.Stroke(ctx, p, paint.StrokeStyle{Width: width}, paint.Identity, 200004)
		if err != nil {
			return err
		}
		return s.Fill(ctx, stroke, c, paint.NonZero, paint.Identity)
	}
	// Evenly distribute whole marks; their centers stay away from corners.
	p := paint.NewPath(min(2*n, 200002))
	dx, dy := (x2-x1)/length, (y2-y1)/length
	gap := (length - float64(n)*unit) / float64(n+1)
	for i := 0; i < n; i++ {
		start := gap + float64(i)*(unit+gap)
		if style == "dotted" {
			start += unit / 2
		}
		if err := p.MoveTo(x1+dx*start, y1+dy*start); err != nil {
			return err
		}
		end := start
		if style == "dashed" {
			end += unit
		}
		if err := p.LineTo(x1+dx*end, y1+dy*end); err != nil {
			return err
		}
	}
	cap := paint.ButtCap
	if style == "dotted" {
		cap = paint.SquareCap
		if width > 1 {
			cap = paint.RoundCap
		}
	}
	stroke, err := paint.Stroke(ctx, p, paint.StrokeStyle{Width: width, Cap: cap}, paint.Identity, 200004)
	if err == paint.ErrLimit {
		p := paint.NewPath(2)
		_ = p.MoveTo(x1, y1)
		_ = p.LineTo(x2, y2)
		stroke, err = paint.Stroke(ctx, p, paint.StrokeStyle{Width: width}, paint.Identity, 200004)
	}
	if err != nil {
		return err
	}
	return s.Fill(ctx, stroke, c, paint.NonZero, paint.Identity)
}
