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

// appendSideClip adds the part of the border that belongs to one side. Its
// joins go from the outer corner through the inner one to the center of the
// inner curve: a rounded ring reaches into the corners of the inner box.
func appendSideClip(p *paint.Path, outer, inner layout.Rect, ia radii, side int) bool {
	corner := func(i int) (o, in, center [2]float64) {
		o, in = [2]float64{outer.X, outer.Y}, [2]float64{inner.X, inner.Y}
		center = [2]float64{inner.X + ia[i][0], inner.Y + ia[i][1]}
		if i == 1 || i == 2 {
			o[0], in[0], center[0] = outer.Right(), inner.Right(), inner.Right()-ia[i][0]
		}
		if i >= 2 {
			o[1], in[1], center[1] = outer.Bottom(), inner.Bottom(), inner.Bottom()-ia[i][1]
		}
		return
	}
	o1, i1, c1 := corner(side) // corners and sides count clockwise from the top left
	o2, i2, c2 := corner((side + 1) % 4)
	if p.MoveTo(o1[0], o1[1]) != nil {
		return false
	}
	for _, pt := range [5][2]float64{o2, i2, c2, c1, i1} {
		if p.LineTo(pt[0], pt[1]) != nil {
			return false
		}
	}
	return p.Close() == nil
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
	r := item.Rect
	tr := paint.Identity
	if item.Transform == nil {
		r = snap(r, 0)
	} else {
		tr = *item.Transform
	}
	if r.W <= 0 || r.H <= 0 {
		return nil
	}
	a := radii(item.Radii)
	w := item.BorderWidths
	if item.Transform == nil {
		w = snappedWidths(w)
	}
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
	inner, ia := innerShape(r, a, w)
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
		return s.Fill(ctx, ring, item.BorderColors[0], paint.EvenOdd, tr)
	}
	style := item.BorderStyles[0]
	uniform := (style == "dashed" || style == "dotted") && w[0] > 0
	for i := 1; i < 4; i++ {
		uniform = uniform && w[i] == w[0] && item.BorderStyles[i] == style && item.BorderColors[i] == item.BorderColors[0]
	}
	if uniform && a != (radii{}) {
		return patternedRing(ctx, s, style, item.BorderColors[0], r, a, w, w[0], ring, tr)
	}
	if uniform {
		// One path: the sides share their corner marks.
		marks := []*paint.Path{}
		for side := range w {
			p, err := sideMarks(ctx, style, side, r, w[side])
			if err != nil {
				return err
			}
			marks = append(marks, p)
		}
		return fillPaths(ctx, s, marks, item.BorderColors[0], tr)
	}
	// Sides that look alike are filled at once, so that no seam shows where
	// they meet.
	look := func(i int) sideLook {
		k := sideLook{style: item.BorderStyles[i], color: item.BorderColors[i], thin: w[i] < 3}
		switch k.style {
		case "dashed", "dotted":
			k.side = i + 1
		case "inset", "outset", "groove", "ridge":
			k.light = (i == 1 || i == 2) == (k.style == "inset" || k.style == "groove")
		}
		if k.style != "double" {
			k.thin = false
		}
		return k
	}
	var done [4]bool
	for side := range w {
		if done[side] || w[side] == 0 || item.BorderColors[side].A == 0 {
			continue
		}
		k := look(side)
		clip := paint.NewPath(24)
		for j := side; j < 4; j++ {
			if w[j] == 0 || look(j) != k {
				continue
			}
			if !appendSideClip(clip, r, inner, ia, j) {
				return paint.ErrCoordinate
			}
			done[j] = true
		}
		if err := s.PushClipPath(ctx, clip, paint.NonZero, tr); err != nil {
			return err
		}
		err := drawBorderSides(ctx, s, k, side, r, a, w, ring, tr)
		_ = s.PopClip()
		if err != nil {
			return err
		}
	}
	return nil
}

// sideLook is what makes two sides of a border look the same.
type sideLook struct {
	style       string
	color       color.NRGBA
	light, thin bool
	side        int // of a dashed or dotted side, which is drawn alone
}

func fillPaths(ctx context.Context, s *paint.Surface, paths []*paint.Path, c color.NRGBA, tr paint.Affine) error {
	points := 0
	for _, p := range paths {
		points += p.PointCount()
	}
	all := paint.NewPath(points)
	for _, p := range paths {
		for _, cmd := range p.Commands() {
			v := cmd.Points
			var err error
			switch cmd.Verb {
			case paint.PathMove:
				err = all.MoveTo(v[0], v[1])
			case paint.PathLine:
				err = all.LineTo(v[0], v[1])
			case paint.PathQuad:
				err = all.QuadTo(v[0], v[1], v[2], v[3])
			case paint.PathCubic:
				err = all.CubicTo(v[0], v[1], v[2], v[3], v[4], v[5])
			case paint.PathClose:
				err = all.Close()
			}
			if err != nil {
				return err
			}
		}
	}
	return s.Fill(ctx, all, c, paint.NonZero, tr)
}

// roundedLength is the length of a rounded rectangle's outline.
func roundedLength(r layout.Rect, a radii) float64 {
	n := 2 * (r.W + r.H)
	for _, c := range a {
		if c[0] <= 0 || c[1] <= 0 {
			continue
		}
		// Ramanujan's approximation for a quarter of the ellipse
		h := (c[0] - c[1]) / (c[0] + c[1])
		h *= h
		n += math.Pi/4*(c[0]+c[1])*(1+3*h/(10+math.Sqrt(4-3*h))) - c[0] - c[1]
	}
	return n
}

// patternedRing draws dashes or dots of the given width along the middle of a
// rounded border.
func patternedRing(ctx context.Context, s *paint.Surface, style string, c color.NRGBA, r layout.Rect, a radii, w [4]float64, width float64, ring *paint.Path, tr paint.Affine) error {
	r, a = innerShape(r, a, [4]float64{w[0] / 2, w[1] / 2, w[2] / 2, w[3] / 2})
	if r.W <= 0 || r.H <= 0 {
		return s.Fill(ctx, ring, c, paint.EvenOdd, tr)
	}
	p := roundedPath(r, a)
	if p == nil {
		return paint.ErrCoordinate
	}
	length := roundedLength(r, a)
	dash, gap, cap := dashes(style, width)
	n := math.Max(1, math.Round(length/(dash+gap)))
	if n > 10000 {
		return s.Fill(ctx, ring, c, paint.EvenOdd, tr)
	}
	scale := length / n / (dash + gap)
	stroke, err := paint.Stroke(ctx, p, paint.StrokeStyle{Width: width, Cap: cap, Dashes: []float64{dash * scale, gap * scale}}, paint.Identity, maxMarkPoints)
	if err == paint.ErrLimit {
		return s.Fill(ctx, ring, c, paint.EvenOdd, tr)
	}
	if err != nil {
		return err
	}
	return s.Fill(ctx, stroke, c, paint.NonZero, tr)
}

const (
	maxMarkPoints = 200_004
	maximumLine   = 1e7 // longer than a side can be
)

// dashes returns the pattern of a border of the given width. Dots are dashes
// without length: the line cap draws them.
func dashes(style string, width float64) (dash, gap float64, cap paint.LineCap) {
	switch {
	case style == "solid":
		return maximumLine, 0, paint.ButtCap
	case style == "dotted" && width <= 1:
		return 0, 2 * width, paint.SquareCap
	case style == "dotted":
		return 0, 2 * width, paint.RoundCap
	case width < 3:
		return 3 * width, width, paint.ButtCap
	}
	return 2 * width, width, paint.ButtCap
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

// drawBorderSides fills the ring for the sides that share look k; the caller
// clips it to them. side is one of these.
func drawBorderSides(ctx context.Context, s *paint.Surface, k sideLook, side int, r layout.Rect, a radii, w [4]float64, ring *paint.Path, tr paint.Affine) error {
	style, c, light := k.style, k.color, k.light
	switch style {
	case "double":
		if k.thin {
			return s.Fill(ctx, ring, c, paint.EvenOdd, tr)
		}
		var thirds [4]float64
		for i := range thirds {
			thirds[i] = math.Floor((w[i] + 1) / 3) // 5px is 2, 1, 2
		}
		outer := ringPath(r, a, thirds)
		if outer == nil {
			return paint.ErrCoordinate
		}
		if err := s.Fill(ctx, outer, c, paint.EvenOdd, tr); err != nil {
			return err
		}
		middle, ma := innerShape(r, a, [4]float64{w[0] - thirds[0], w[1] - thirds[1], w[2] - thirds[2], w[3] - thirds[3]})
		inner := ringPath(middle, ma, thirds)
		if inner == nil {
			return paint.ErrCoordinate
		}
		return s.Fill(ctx, inner, c, paint.EvenOdd, tr)
	case "inset", "outset", "groove", "ridge":
		if style == "groove" || style == "ridge" {
			var half [4]float64
			for i := range half {
				half[i] = math.Floor(w[i] / 2)
			}
			outer := ringPath(r, a, half)
			if outer == nil {
				return paint.ErrCoordinate
			}
			if err := s.Fill(ctx, outer, shadeBorder(c, !light), paint.EvenOdd, tr); err != nil {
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
			return s.Fill(ctx, inner, shadeBorder(c, light), paint.EvenOdd, tr)
		}
		return s.Fill(ctx, ring, shadeBorder(c, !light), paint.EvenOdd, tr)
	case "dashed", "dotted":
		if a != (radii{}) {
			if err := s.PushClipPath(ctx, ring, paint.EvenOdd, tr); err != nil {
				return err
			}
			err := patternedRing(ctx, s, style, c, r, a, w, w[side], ring, tr)
			_ = s.PopClip()
			return err
		}
		p, err := sideMarks(ctx, style, side, r, w[side])
		if err != nil {
			return err
		}
		return s.Fill(ctx, p, c, paint.NonZero, tr)
	default:
		return s.Fill(ctx, ring, c, paint.EvenOdd, tr)
	}
}

// sideMarks returns the dashes or dots of one straight side. The first and the
// last one are in the corners. With too few or too many, it is a solid line.
func sideMarks(ctx context.Context, style string, side int, r layout.Rect, width float64) (*paint.Path, error) {
	x1, y1, length := r.X, r.Y+width/2, r.W
	switch side {
	case 1:
		x1, y1, length = r.Right()-width/2, r.Y, r.H
	case 2:
		y1 = r.Bottom() - width/2
	case 3:
		x1, y1, length = r.X+width/2, r.Y, r.H
	}
	dash, gap, cap := dashes(style, width)
	if dash == 0 {
		// the centers of the outer dots are half a dot inside
		if side == 0 || side == 2 {
			x1 += width / 2
		} else {
			y1 += width / 2
		}
		length = max(0, length-width)
	}
	n := math.Round((length + gap) / (dash + gap))
	step := (length - dash) / (n - 1)
	if n < 2 || n > 10000 || step <= dash {
		n, dash, step = 1, length, 0
		if cap == paint.RoundCap {
			cap = paint.SquareCap
		}
	}
	dx, dy := 0.0, 0.0
	if side == 0 || side == 2 {
		dx = 1
	} else {
		dy = 1
	}
	p := paint.NewPath(2 * int(n))
	for i := range int(n) {
		at := float64(i) * step
		if err := p.MoveTo(x1+dx*at, y1+dy*at); err != nil {
			return nil, err
		}
		if err := p.LineTo(x1+dx*(at+dash), y1+dy*(at+dash)); err != nil {
			return nil, err
		}
	}
	marks, err := paint.Stroke(ctx, p, paint.StrokeStyle{Width: width, Cap: cap}, paint.Identity, maxMarkPoints)
	if err == paint.ErrLimit && n > 1 {
		return sideMarks(ctx, "solid", side, r, width)
	}
	return marks, err
}
