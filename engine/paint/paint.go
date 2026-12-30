// Package paint rasterizes filled paths into a bounded premultiplied RGBA surface.
package paint

import (
	"context"
	"errors"
	"image/color"
	"math"
)

var (
	ErrLimit         = errors.New("paint: limit exceeded")
	ErrCoordinate    = errors.New("paint: invalid or excessive coordinate")
	ErrPath          = errors.New("paint: invalid path")
	ErrFillRule      = errors.New("paint: invalid fill rule")
	ErrClipUnderflow = errors.New("paint: clip stack is empty")
)

const (
	defaultMaxWidth     = 8192
	defaultMaxHeight    = 8192
	defaultMaxPixels    = 16 << 20
	defaultMaxPoints    = 16384
	defaultMaxClipDepth = 32
	defaultMaxWork      = 500_000_000
	maximumCoordinate   = 1_000_000
	maximumSegments     = 262144
	maxCurveDepth       = 16
	curveTolerance      = 0.125
	samplesPerAxis      = 4
	samplesPerPixel     = samplesPerAxis * samplesPerAxis
)

// Limits bounds memory, path complexity, clip depth, and cumulative raster work.
// A zero field uses the package default. Negative or excessive values are invalid.
type Limits struct {
	MaxWidth, MaxHeight, MaxPixels int
	MaxPoints, MaxClipDepth        int
	MaxWork                        int64
}

func (l Limits) normalize() (Limits, error) {
	if l.MaxWidth == 0 {
		l.MaxWidth = defaultMaxWidth
	}
	if l.MaxHeight == 0 {
		l.MaxHeight = defaultMaxHeight
	}
	if l.MaxPixels == 0 {
		l.MaxPixels = defaultMaxPixels
	}
	if l.MaxPoints == 0 {
		l.MaxPoints = defaultMaxPoints
	}
	if l.MaxClipDepth == 0 {
		l.MaxClipDepth = defaultMaxClipDepth
	}
	if l.MaxWork == 0 {
		l.MaxWork = defaultMaxWork
	}
	if l.MaxWidth < 1 || l.MaxWidth > defaultMaxWidth || l.MaxHeight < 1 || l.MaxHeight > defaultMaxHeight ||
		l.MaxPixels < 1 || l.MaxPixels > defaultMaxPixels || l.MaxPoints < 1 || l.MaxPoints > maximumSegments ||
		l.MaxClipDepth < 1 || l.MaxClipDepth > 64 || l.MaxWork < 1 || l.MaxWork > 1_000_000_000_000 {
		return Limits{}, ErrLimit
	}
	return l, nil
}

// Surface owns width × height RGBA pixels. Channels are premultiplied by alpha.
// Surface is not safe for concurrent mutation.
type Surface struct {
	w, h      int
	pix       []byte
	limits    Limits
	remaining int64
	clips     [][]uint8 // 0..16 coverage per pixel, cumulative at each depth
}

func NewSurface(width, height int, limits Limits) (*Surface, error) {
	l, err := limits.normalize()
	if err != nil {
		return nil, err
	}
	if width < 1 || height < 1 || width > l.MaxWidth || height > l.MaxHeight || int64(width)*int64(height) > int64(l.MaxPixels) {
		return nil, ErrLimit
	}
	return &Surface{w: width, h: height, pix: make([]byte, width*height*4), limits: l, remaining: l.MaxWork}, nil
}

func (s *Surface) Width() int  { return s.w }
func (s *Surface) Height() int { return s.h }

// Pixels returns the writable, row-major premultiplied RGBA buffer.
func (s *Surface) Pixels() []byte { return s.pix }

// RemainingWork returns the amount of work still allowed on this surface.
func (s *Surface) RemainingWork() int64 { return s.remaining }

func (s *Surface) consume(n int64) error {
	if n < 0 || n > s.remaining {
		return ErrLimit
	}
	s.remaining -= n
	return nil
}

// FillRule selects the nonzero winding or even-odd interior rule.
type FillRule uint8

const (
	NonZero FillRule = iota
	EvenOdd
)

func validRule(rule FillRule) bool { return rule == NonZero || rule == EvenOdd }

// Affine maps (x,y) to (A*x+C*y+E, B*x+D*y+F).
type Affine struct{ A, B, C, D, E, F float64 }

var Identity = Affine{A: 1, D: 1}

type point struct{ x, y float64 }

func finiteCoord(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= maximumCoordinate
}

func checkedPoint(x, y float64) (point, error) {
	if !finiteCoord(x) || !finiteCoord(y) {
		return point{}, ErrCoordinate
	}
	return point{x, y}, nil
}

func (a Affine) apply(p point) (point, error) {
	if !finiteCoord(a.A) || !finiteCoord(a.B) || !finiteCoord(a.C) || !finiteCoord(a.D) || !finiteCoord(a.E) || !finiteCoord(a.F) {
		return point{}, ErrCoordinate
	}
	return checkedPoint(a.A*p.x+a.C*p.y+a.E, a.B*p.x+a.D*p.y+a.F)
}

type commandKind uint8

const (
	move commandKind = iota
	line
	quad
	cubic
	closePath
)

type command struct {
	kind commandKind
	p    [3]point
}

// Path is a bounded sequence of drawing commands. Coordinates are in user space.
type Path struct {
	commands []command
	points   int
	max      int
	hasMove  bool
}

// NewPath creates a path with at most maxPoints coordinate pairs. Zero uses the
// default limit; larger values are capped at the package maximum.
func NewPath(maxPoints int) *Path {
	if maxPoints == 0 {
		maxPoints = defaultMaxPoints
	}
	if maxPoints < 0 {
		maxPoints = 0
	}
	if maxPoints > maximumSegments {
		maxPoints = maximumSegments
	}
	return &Path{max: maxPoints}
}

func (p *Path) append(kind commandKind, xy ...float64) error {
	if kind != move && !p.hasMove {
		return ErrPath
	}
	n := len(xy) / 2
	if n > p.max-p.points || len(p.commands) >= p.max*2+1 {
		return ErrLimit
	}
	var c command
	c.kind = kind
	for i := 0; i < n; i++ {
		pt, err := checkedPoint(xy[2*i], xy[2*i+1])
		if err != nil {
			return err
		}
		c.p[i] = pt
	}
	p.commands = append(p.commands, c)
	p.points += n
	if kind == move {
		p.hasMove = true
	}
	return nil
}

func (p *Path) MoveTo(x, y float64) error         { return p.append(move, x, y) }
func (p *Path) LineTo(x, y float64) error         { return p.append(line, x, y) }
func (p *Path) QuadTo(cx, cy, x, y float64) error { return p.append(quad, cx, cy, x, y) }
func (p *Path) CubicTo(c1x, c1y, c2x, c2y, x, y float64) error {
	return p.append(cubic, c1x, c1y, c2x, c2y, x, y)
}
func (p *Path) Close() error { return p.append(closePath) }

type edge struct{ a, b point }

func midpoint(a, b point) point { return point{(a.x + b.x) / 2, (a.y + b.y) / 2} }

func deviation(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return math.Hypot(p.x-a.x, p.y-a.y)
	}
	return math.Abs(dx*(p.y-a.y)-dy*(p.x-a.x)) / length
}

func quadFlat(a, b, c point) bool {
	return deviation(b, a, c) <= curveTolerance &&
		math.Hypot(b.x-a.x, b.y-a.y)+math.Hypot(c.x-b.x, c.y-b.y)-math.Hypot(c.x-a.x, c.y-a.y) <= curveTolerance
}

func cubicFlat(a, b, c, d point) bool {
	length := math.Hypot(b.x-a.x, b.y-a.y) + math.Hypot(c.x-b.x, c.y-b.y) + math.Hypot(d.x-c.x, d.y-c.y)
	return math.Max(deviation(b, a, d), deviation(c, a, d)) <= curveTolerance &&
		length-math.Hypot(d.x-a.x, d.y-a.y) <= curveTolerance
}

func (s *Surface) flatten(ctx context.Context, p *Path, tr Affine) ([]edge, error) {
	if p == nil || p.points > s.limits.MaxPoints || len(p.commands) > s.limits.MaxPoints*2+1 {
		return nil, ErrLimit
	}
	if _, err := tr.apply(point{}); err != nil {
		return nil, err
	}
	var edges []edge
	add := func(a, b point) error {
		if a == b {
			return nil
		}
		if len(edges) >= maximumSegments {
			return ErrLimit
		}
		if err := s.consume(1); err != nil {
			return err
		}
		edges = append(edges, edge{a, b})
		return nil
	}
	var flattenQuad func(point, point, point, int) error
	flattenQuad = func(a, b, c point, depth int) error {
		if err := s.consume(1); err != nil {
			return err
		}
		if quadFlat(a, b, c) {
			return add(a, c)
		}
		if depth == maxCurveDepth {
			return ErrLimit
		}
		ab, bc := midpoint(a, b), midpoint(b, c)
		m := midpoint(ab, bc)
		if err := flattenQuad(a, ab, m, depth+1); err != nil {
			return err
		}
		return flattenQuad(m, bc, c, depth+1)
	}
	var flattenCubic func(point, point, point, point, int) error
	flattenCubic = func(a, b, c, d point, depth int) error {
		if err := s.consume(1); err != nil {
			return err
		}
		if cubicFlat(a, b, c, d) {
			return add(a, d)
		}
		if depth == maxCurveDepth {
			return ErrLimit
		}
		ab, bc, cd := midpoint(a, b), midpoint(b, c), midpoint(c, d)
		abc, bcd := midpoint(ab, bc), midpoint(bc, cd)
		m := midpoint(abc, bcd)
		if err := flattenCubic(a, ab, abc, m, depth+1); err != nil {
			return err
		}
		return flattenCubic(m, bcd, cd, d, depth+1)
	}
	var current, start point
	open := false
	for i, cmd := range p.commands {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if err := s.consume(1); err != nil {
			return nil, err
		}
		var pts [3]point
		for j := 0; j < 3; j++ {
			if (cmd.kind == move || cmd.kind == line) && j > 0 || cmd.kind == quad && j > 1 || cmd.kind == closePath {
				break
			}
			var err error
			pts[j], err = tr.apply(cmd.p[j])
			if err != nil {
				return nil, err
			}
		}
		switch cmd.kind {
		case move:
			if open {
				if err := add(current, start); err != nil {
					return nil, err
				}
			}
			start, current, open = pts[0], pts[0], true
		case line:
			if !open {
				start, open = current, true
			}
			if err := add(current, pts[0]); err != nil {
				return nil, err
			}
			current = pts[0]
		case quad:
			if !open {
				start, open = current, true
			}
			if err := flattenQuad(current, pts[0], pts[1], 0); err != nil {
				return nil, err
			}
			current = pts[1]
		case cubic:
			if !open {
				start, open = current, true
			}
			if err := flattenCubic(current, pts[0], pts[1], pts[2], 0); err != nil {
				return nil, err
			}
			current = pts[2]
		case closePath:
			if open {
				if err := add(current, start); err != nil {
					return nil, err
				}
				current, open = start, false
			}
		}
	}
	if open {
		if err := add(current, start); err != nil {
			return nil, err
		}
	}
	return edges, nil
}

func inside(x, y float64, edges []edge, rule FillRule) bool {
	winding := 0
	for _, e := range edges {
		up := e.a.y <= y && y < e.b.y
		down := e.b.y <= y && y < e.a.y
		if !up && !down {
			continue
		}
		crossX := e.a.x + (y-e.a.y)*(e.b.x-e.a.x)/(e.b.y-e.a.y)
		if crossX > x {
			if up {
				winding++
			} else {
				winding--
			}
		}
	}
	if rule == EvenOdd {
		return winding&1 != 0
	}
	return winding != 0
}

func bounds(edges []edge, width, height int) (int, int, int, int) {
	minX, minY := float64(width), float64(height)
	maxX, maxY := float64(0), float64(0)
	for _, e := range edges {
		for _, p := range [...]point{e.a, e.b} {
			minX = math.Min(minX, p.x)
			minY = math.Min(minY, p.y)
			maxX = math.Max(maxX, p.x)
			maxY = math.Max(maxY, p.y)
		}
	}
	x0 := max(0, int(math.Floor(minX)))
	y0 := max(0, int(math.Floor(minY)))
	x1 := min(width, int(math.Ceil(maxX)))
	y1 := min(height, int(math.Ceil(maxY)))
	return x0, y0, x1, y1
}

func (s *Surface) raster(ctx context.Context, edges []edge, rule FillRule, visit func(int, uint8)) error {
	if len(edges) == 0 {
		return ctx.Err()
	}
	x0, y0, x1, y1 := bounds(edges, s.w, s.h)
	if x0 >= x1 || y0 >= y1 {
		return ctx.Err()
	}
	cost := int64(x1-x0) * int64(y1-y0) * samplesPerPixel * int64(len(edges)+1)
	if err := s.consume(cost); err != nil {
		return err
	}
	for y := y0; y < y1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := x0; x < x1; x++ {
			var n uint8
			for sy := 0; sy < samplesPerAxis; sy++ {
				fy := float64(y) + (float64(sy)+0.5)/samplesPerAxis
				for sx := 0; sx < samplesPerAxis; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/samplesPerAxis
					if inside(fx, fy, edges, rule) {
						n++
					}
				}
			}
			if n != 0 {
				visit(y*s.w+x, n)
			}
		}
	}
	return nil
}

func mul255(a, b int) int { return (a*b + 127) / 255 }

func (s *Surface) blend(i int, coverage uint8, c color.NRGBA) {
	if len(s.clips) != 0 {
		coverage = uint8((int(coverage)*int(s.clips[len(s.clips)-1][i]) + 8) / samplesPerPixel)
	}
	alpha := (int(c.A)*int(coverage) + samplesPerPixel/2) / samplesPerPixel
	if alpha == 0 {
		return
	}
	j := i * 4
	s.pix[j] = uint8(mul255(int(c.R), alpha) + mul255(int(s.pix[j]), 255-alpha))
	s.pix[j+1] = uint8(mul255(int(c.G), alpha) + mul255(int(s.pix[j+1]), 255-alpha))
	s.pix[j+2] = uint8(mul255(int(c.B), alpha) + mul255(int(s.pix[j+2]), 255-alpha))
	s.pix[j+3] = uint8(alpha + mul255(int(s.pix[j+3]), 255-alpha))
}

// Fill paints a solid straight-alpha color with source-over compositing.
// Open subpaths are closed for filling. A canceled operation can leave partial
// pixels; the surface remains valid and within its work budget.
func (s *Surface) Fill(ctx context.Context, path *Path, c color.NRGBA, rule FillRule, tr Affine) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validRule(rule) {
		return ErrFillRule
	}
	edges, err := s.flatten(ctx, path, tr)
	if err != nil {
		return err
	}
	return s.raster(ctx, edges, rule, func(i int, n uint8) { s.blend(i, n, c) })
}

func (s *Surface) pushMask(ctx context.Context, mask []uint8) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(s.clips) >= s.limits.MaxClipDepth {
		return ErrLimit
	}
	if len(s.clips) != 0 {
		if err := s.consume(int64(len(mask))); err != nil {
			return err
		}
		prev := s.clips[len(s.clips)-1]
		for i := range mask {
			if i&65535 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			mask[i] = uint8((int(mask[i])*int(prev[i]) + 8) / samplesPerPixel)
		}
	}
	s.clips = append(s.clips, mask)
	return nil
}

// PushClipRect intersects the current clip with an axis-aligned rectangle.
func (s *Surface) PushClipRect(ctx context.Context, x0, y0, x1, y1 float64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, v := range [...]float64{x0, y0, x1, y1} {
		if !finiteCoord(v) {
			return ErrCoordinate
		}
	}
	if len(s.clips) >= s.limits.MaxClipDepth {
		return ErrLimit
	}
	if err := s.consume(int64(s.w) * int64(s.h) * samplesPerPixel); err != nil {
		return err
	}
	mask := make([]uint8, s.w*s.h)
	for y := 0; y < s.h; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := 0; x < s.w; x++ {
			for sy := 0; sy < samplesPerAxis; sy++ {
				fy := float64(y) + (float64(sy)+0.5)/samplesPerAxis
				if fy < y0 || fy >= y1 {
					continue
				}
				for sx := 0; sx < samplesPerAxis; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/samplesPerAxis
					if fx >= x0 && fx < x1 {
						mask[y*s.w+x]++
					}
				}
			}
		}
	}
	return s.pushMask(ctx, mask)
}

// PushClipPath intersects the current clip with a path coverage mask.
func (s *Surface) PushClipPath(ctx context.Context, path *Path, rule FillRule, tr Affine) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validRule(rule) {
		return ErrFillRule
	}
	if len(s.clips) >= s.limits.MaxClipDepth {
		return ErrLimit
	}
	edges, err := s.flatten(ctx, path, tr)
	if err != nil {
		return err
	}
	mask := make([]uint8, s.w*s.h)
	if err := s.raster(ctx, edges, rule, func(i int, n uint8) { mask[i] = n }); err != nil {
		return err
	}
	return s.pushMask(ctx, mask)
}

// PopClip restores the clip active before the last push.
func (s *Surface) PopClip() error {
	if len(s.clips) == 0 {
		return ErrClipUnderflow
	}
	s.clips[len(s.clips)-1] = nil
	s.clips = s.clips[:len(s.clips)-1]
	return nil
}
