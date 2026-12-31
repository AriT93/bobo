// Package paint rasterizes filled paths into a bounded premultiplied RGBA surface.
package paint

import (
	"context"
	"errors"
	"image/color"
	"math"
	"math/bits"
	"sort"
)

var (
	ErrLimit          = errors.New("paint: limit exceeded")
	ErrCoordinate     = errors.New("paint: invalid or excessive coordinate")
	ErrPath           = errors.New("paint: invalid path")
	ErrFillRule       = errors.New("paint: invalid fill rule")
	ErrClipUnderflow  = errors.New("paint: clip stack is empty")
	ErrGroupUnderflow = errors.New("paint: group stack is empty")
)

const (
	defaultMaxWidth     = 8192
	defaultMaxHeight    = 8192
	defaultMaxPixels    = 16 << 20
	defaultMaxPoints    = 16384
	defaultMaxClipDepth = 1024
	defaultMaxMaskBytes = 64 << 20
	defaultMaxWork      = 500_000_000
	maximumCoordinate   = 1_000_000
	maximumSegments     = 262144
	maxCurveDepth       = 16
	curveTolerance      = 0.125
	glyphSubRows        = 16
	largeSubRows        = 4
)

// Limits bounds memory, path complexity, clip depth, and cumulative raster work.
// A zero field uses the package default. Negative or excessive values are invalid.
type Limits struct {
	MaxWidth, MaxHeight, MaxPixels int
	MaxPoints, MaxClipDepth        int
	MaxWork                        int64
	MaxMaskBytes                   int64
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
	if l.MaxMaskBytes == 0 {
		l.MaxMaskBytes = defaultMaxMaskBytes
	}
	if l.MaxWidth < 1 || l.MaxWidth > defaultMaxWidth || l.MaxHeight < 1 || l.MaxHeight > defaultMaxHeight ||
		l.MaxPixels < 1 || l.MaxPixels > defaultMaxPixels || l.MaxPoints < 1 || l.MaxPoints > maximumSegments ||
		l.MaxClipDepth < 1 || l.MaxClipDepth > 1024 || l.MaxWork < 1 || l.MaxWork > 1_000_000_000_000 ||
		l.MaxMaskBytes < 1 || l.MaxMaskBytes > 256<<20 {
		return Limits{}, ErrLimit
	}
	return l, nil
}

// Surface owns width × height RGBA pixels. Channels are premultiplied by alpha.
// Surface is not safe for concurrent mutation.
type Surface struct {
	w, h             int
	pix              []byte
	limits           Limits
	remaining        int64
	clips            []clipFrame
	maskBytes        int64
	workingMaskBytes int64
	groups           []groupLayer
	groupBytes       int64
}

type groupLayer struct {
	x0, y0, w, h int
	opacity      float64
	pix          []byte
}

type rect struct{ x0, y0, x1, y1 float64 }

func (r rect) intersect(q rect) rect {
	r.x0, r.y0 = math.Max(r.x0, q.x0), math.Max(r.y0, q.y0)
	r.x1, r.y1 = math.Min(r.x1, q.x1), math.Min(r.y1, q.y1)
	if r.x0 >= r.x1 || r.y0 >= r.y1 {
		return rect{}
	}
	return r
}

func (r rect) empty() bool { return r.x0 >= r.x1 || r.y0 >= r.y1 }

func (r rect) pixelBounds() (int, int, int, int) {
	if r.empty() {
		return 0, 0, 0, 0
	}
	return int(math.Floor(r.x0)), int(math.Floor(r.y0)), int(math.Ceil(r.x1)), int(math.Ceil(r.y1))
}

type clipMask struct {
	x0, y0, w, h int
	pix          []uint8
}

func (m *clipMask) at(x, y int) uint8 {
	if x < m.x0 || y < m.y0 || x >= m.x0+m.w || y >= m.y0+m.h {
		return 0
	}
	return m.pix[(y-m.y0)*m.w+x-m.x0]
}

type clipFrame struct {
	area rect
	mask *clipMask
}

// ClipPathShape is one member of a union clip. Each shape uses its own fill rule.
type ClipPathShape struct {
	Path      *Path
	Rule      FillRule
	Transform Affine
	Nested    [][]ClipPathShape
}

// clipArea is the bound of the clip. A clip may outlive the group it was
// pushed in, so the bounds of groups are not part of it.
func (s *Surface) clipArea() rect {
	if len(s.clips) == 0 {
		return rect{0, 0, float64(s.w), float64(s.h)}
	}
	return s.clips[len(s.clips)-1].area
}

// clipRect bounds what can be painted now.
func (s *Surface) clipRect() rect {
	area := s.clipArea()
	if len(s.groups) > 0 {
		area = area.intersect(s.groups[len(s.groups)-1].rect())
	}
	return area
}

func (g *groupLayer) rect() rect {
	return rect{float64(g.x0), float64(g.y0), float64(g.x0 + g.w), float64(g.y0 + g.h)}
}

func (s *Surface) pathMaskCount() int {
	n := 0
	for _, c := range s.clips {
		if c.mask != nil {
			n++
		}
	}
	return n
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

// PushGroup starts an isolated premultiplied layer. An optional destination
// bound limits allocation; without one the viewport or parent layer is used.
func (s *Surface) PushGroup(opacity float64, bounds ...ImageRect) error {
	if math.IsNaN(opacity) || math.IsInf(opacity, 0) || opacity < 0 || opacity > 1 || len(bounds) > 1 {
		return ErrCoordinate
	}
	if len(s.groups) >= 1000 {
		return ErrLimit
	}
	area := rect{0, 0, float64(s.w), float64(s.h)}
	if len(s.groups) > 0 {
		area = area.intersect(s.groups[len(s.groups)-1].rect())
	}
	if len(bounds) == 1 {
		b := bounds[0]
		if !finiteCoord(b.X) || !finiteCoord(b.Y) || !finiteCoord(b.W) || !finiteCoord(b.H) || b.W < 0 || b.H < 0 {
			return ErrCoordinate
		}
		area = area.intersect(rect{b.X, b.Y, b.X + b.W, b.Y + b.H})
	}
	x0, y0, x1, y1 := area.pixelBounds()
	w, h := x1-x0, y1-y0
	n := int64(w) * int64(h) * 4
	if n > 64<<20-s.groupBytes {
		return ErrLimit
	}
	if err := s.consume(int64(w)*int64(h) + 1); err != nil {
		return err
	}
	s.groups = append(s.groups, groupLayer{x0: x0, y0: y0, w: w, h: h, opacity: opacity, pix: make([]byte, n)})
	s.groupBytes += n
	return nil
}

// PopGroup composites the layer once onto its parent.
func (s *Surface) PopGroup() error {
	if len(s.groups) == 0 {
		return ErrGroupUnderflow
	}
	g := s.groups[len(s.groups)-1]
	if err := s.consume(int64(g.w) * int64(g.h)); err != nil {
		return err
	}
	s.groups[len(s.groups)-1] = groupLayer{}
	s.groups = s.groups[:len(s.groups)-1]
	s.groupBytes -= int64(len(g.pix))
	opacity := int(math.Round(g.opacity * 255))
	for y := 0; y < g.h; y++ {
		for x := 0; x < g.w; x++ {
			i := (y*g.w + x) * 4
			a := mul255(int(g.pix[i+3]), opacity)
			if a == 0 {
				continue
			}
			dst, j := s.pixel(y+g.y0, x+g.x0)
			inv := 255 - a
			for k := 0; k < 3; k++ {
				dst[j+k] = byte(mul255(int(g.pix[i+k]), opacity) + mul255(int(dst[j+k]), inv))
			}
			dst[j+3] = byte(a + mul255(int(dst[j+3]), inv))
		}
	}
	return nil
}

// pixel returns the backing slice and index for a viewport pixel.
func (s *Surface) pixel(y, x int) ([]byte, int) {
	if len(s.groups) == 0 {
		return s.pix, (y*s.w + x) * 4
	}
	g := &s.groups[len(s.groups)-1]
	return g.pix, ((y-g.y0)*g.w + x - g.x0) * 4
}

// RemainingWork returns the amount of work still allowed on this surface.
func (s *Surface) RemainingWork() int64 { return s.remaining }

// ReserveWork charges work performed on a temporary image to this surface.
func (s *Surface) ReserveWork(n int64) error { return s.consume(n) }

func (s *Surface) consume(n int64) error {
	if n < 0 || n > s.remaining {
		return ErrLimit
	}
	s.remaining -= n
	return nil
}

func (s *Surface) reserveMask(n int64) error {
	if n < 0 || n > s.limits.MaxMaskBytes-s.maskBytes-s.workingMaskBytes {
		return ErrLimit
	}
	s.workingMaskBytes += n
	return nil
}
func (s *Surface) releaseMask(n int64) { s.workingMaskBytes -= n }

// FillRule selects the nonzero winding or even-odd interior rule.
type FillRule uint8

const (
	NonZero FillRule = iota
	EvenOdd
)

func validRule(rule FillRule) bool { return rule == NonZero || rule == EvenOdd }

// GradientStop is a straight-alpha sRGB color at an offset in [0,1].
type GradientStop struct {
	Offset float64
	Color  color.NRGBA
}

// PaintSource describes a solid color or a linear, radial, or conic gradient.
// Gradient coordinates are evaluated after Transform.
type PaintSource struct {
	Solid    color.NRGBA
	Gradient bool
	Radial   bool
	Conic    bool // around X1, Y1, clockwise from X2 degrees after the top
	// Premultiplied selects CSS color interpolation; SVG keeps straight alpha.
	Premultiplied bool
	// StopStart and StopEnd map geometric progress to the stop interval.
	StopStart, StopEnd float64
	X1, Y1             float64
	X2, Y2             float64
	Radius             float64
	FX, FY             float64
	InnerRadius        float64
	HasFocal           bool
	Spread             SpreadMethod
	Stops              []GradientStop
	// Hints holds CSS transition midpoints, indexed by the following stop.
	Hints     []float64
	Transform Affine
	// OpacityScale adjusts sampled alpha from one; zero keeps it unchanged.
	OpacityScale              float64
	radDX, radDY, radDR, radA float64
}

// SpreadMethod controls sampling outside a gradient's stop interval.
type SpreadMethod uint8

const (
	Pad SpreadMethod = iota
	Reflect
	Repeat
)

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
	// The explicit float64 conversions round each product before additions.
	// This prevents arm64 FMA contraction from changing raster coverage.
	return checkedPoint(float64(a.A*p.x)+float64(a.C*p.y)+a.E, float64(a.B*p.x)+float64(a.D*p.y)+a.F)
}

// commandKind identifies one operation stored in a path.
type commandKind uint8

const (
	move commandKind = iota
	line
	quad
	cubic
	closePath
)

// command stores one path operation and its coordinate pairs.
type command struct {
	kind commandKind
	p    [3]point
}

// PathVerb identifies one operation in an exported path command.
type PathVerb uint8

const (
	PathMove PathVerb = iota
	PathLine
	PathQuad
	PathCubic
	PathClose
)

// PathCommand is a copy of one path operation and its coordinate pairs.
type PathCommand struct {
	Verb   PathVerb
	Points [6]float64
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

// PointCount reports the number of coordinate pairs stored in the path.
func (p *Path) PointCount() int { return p.points }

// Commands returns a copy of the path's operations in insertion order.
func (p *Path) Commands() []PathCommand {
	result := make([]PathCommand, len(p.commands))
	for index, item := range p.commands {
		result[index].Verb = PathVerb(item.kind)
		for pointIndex, coordinate := range item.p {
			result[index].Points[pointIndex*2] = coordinate.x
			result[index].Points[pointIndex*2+1] = coordinate.y
		}
	}
	return result
}

type edge struct{ a, b point }

func midpoint(a, b point) point { return point{(a.x + b.x) / 2, (a.y + b.y) / 2} }

func deviation(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return math.Hypot(p.x-a.x, p.y-a.y)
	}
	return math.Abs(float64(dx*(p.y-a.y))-float64(dy*(p.x-a.x))) / length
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

func edgeBounds(edges []edge) rect {
	if len(edges) == 0 {
		return rect{}
	}
	r := rect{edges[0].a.x, edges[0].a.y, edges[0].a.x, edges[0].a.y}
	for _, e := range edges {
		for _, p := range [...]point{e.a, e.b} {
			r.x0, r.y0 = math.Min(r.x0, p.x), math.Min(r.y0, p.y)
			r.x1, r.y1 = math.Max(r.x1, p.x), math.Max(r.y1, p.y)
		}
	}
	return r
}

// A single axis-aligned contour can be integrated exactly in both dimensions.
func rectangleBounds(edges []edge) (rect, bool) {
	if len(edges) != 4 {
		return rect{}, false
	}
	r := edgeBounds(edges)
	if r.empty() {
		return rect{}, false
	}
	sides := 0
	for _, e := range edges {
		switch {
		case e.a.x == e.b.x && e.a.x == r.x0 && math.Min(e.a.y, e.b.y) == r.y0 && math.Max(e.a.y, e.b.y) == r.y1:
			sides |= 1
		case e.a.x == e.b.x && e.a.x == r.x1 && math.Min(e.a.y, e.b.y) == r.y0 && math.Max(e.a.y, e.b.y) == r.y1:
			sides |= 2
		case e.a.y == e.b.y && e.a.y == r.y0 && math.Min(e.a.x, e.b.x) == r.x0 && math.Max(e.a.x, e.b.x) == r.x1:
			sides |= 4
		case e.a.y == e.b.y && e.a.y == r.y1 && math.Min(e.a.x, e.b.x) == r.x0 && math.Max(e.a.x, e.b.x) == r.x1:
			sides |= 8
		default:
			return rect{}, false
		}
	}
	return r, sides == 15
}

type crossing struct {
	x     float64
	delta int
}

type scanEdge struct {
	edge
	top, bottom float64
	delta       int
}

func addSpan(row []float64, rowX int, left, right, weight float64, clip rect) int {
	left = math.Max(left, clip.x0)
	right = math.Min(right, clip.x1)
	if left >= right {
		return 0
	}
	x0, x1 := int(math.Floor(left)), int(math.Ceil(right))
	for x := x0; x < x1; x++ {
		part := math.Min(float64(x+1), right) - math.Max(float64(x), left)
		row[x-rowX] += float64(part * weight)
	}
	return x1 - x0
}

func (s *Surface) rasterRect(ctx context.Context, r rect, pixelCost int64, visit func(int, uint8), run func(int, int, int)) error {
	if r.empty() {
		return ctx.Err()
	}
	x0, y0, x1, y1 := r.pixelBounds()
	if err := s.consume(int64(x1-x0) * int64(y1-y0) * pixelCost); err != nil {
		return err
	}
	for y := y0; y < y1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		yPart := math.Min(float64(y+1), r.y1) - math.Max(float64(y), r.y0)
		if run != nil && yPart == 1 && r.x0 <= float64(x0) && r.x1 >= float64(x1) {
			run(y, x0, x1)
			continue
		}
		for x := x0; x < x1; x++ {
			xPart := math.Min(float64(x+1), r.x1) - math.Max(float64(x), r.x0)
			coverage := uint8(math.Round(255 * float64(xPart*yPart)))
			if coverage != 0 {
				visit(y*s.w+x, coverage)
			}
		}
	}
	return nil
}

// raster walks sorted edge crossings for each sub-row, then integrates each
// interior span horizontally. Product rounding is explicit wherever a product
// is added, so amd64 and arm64 choose the same covered pixels.
func (s *Surface) raster(ctx context.Context, edges []edge, rule FillRule, clip rect, pixelCost int64, visit func(int, uint8), run func(int, int, int)) error {
	shape := edgeBounds(edges)
	area := shape.intersect(clip)
	if area.empty() {
		return ctx.Err()
	}
	if r, ok := rectangleBounds(edges); ok {
		return s.rasterRect(ctx, r.intersect(clip), pixelCost, visit, run)
	}
	x0, y0, x1, y1 := area.pixelBounds()
	subRows := largeSubRows
	if shape.y1-shape.y0 <= 64 {
		subRows = glyphSubRows
	}
	ordered := make([]scanEdge, 0, len(edges))
	for _, e := range edges {
		if e.a.y == e.b.y {
			continue
		}
		delta := 1
		if e.a.y > e.b.y {
			delta = -1
		}
		ordered = append(ordered, scanEdge{edge: e, top: math.Min(e.a.y, e.b.y), bottom: math.Max(e.a.y, e.b.y), delta: delta})
	}
	if err := s.consume(int64(len(ordered)) * int64(bits.Len(uint(len(ordered)))+1)); err != nil {
		return err
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].top < ordered[j].top })
	active := make([]scanEdge, 0, min(len(ordered), 128))
	crossings := make([]crossing, 0, min(len(ordered), 128))
	row := make([]float64, x1-x0)
	next := 0
	for y := y0; y < y1; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.consume(int64(2 * (x1 - x0))); err != nil {
			return err
		}
		clear(row)
		for sy := 0; sy < subRows; sy++ {
			slice0 := float64(y) + float64(sy)/float64(subRows)
			slice1 := float64(y) + float64(sy+1)/float64(subRows)
			weight := (math.Min(slice1, area.y1) - math.Max(slice0, area.y0)) * float64(subRows)
			if weight <= 0 {
				continue
			}
			fy := float64(y) + (float64(sy)+0.5)/float64(subRows)
			for next < len(ordered) && ordered[next].top <= fy {
				active = append(active, ordered[next])
				next++
			}
			if err := s.consume(int64(len(active)) + int64(bits.Len(uint(len(active)))+1)*int64(len(active))); err != nil {
				return err
			}
			crossings = crossings[:0]
			kept := active[:0]
			for _, e := range active {
				if e.bottom <= fy {
					continue
				}
				kept = append(kept, e)
				x := e.a.x + float64((fy-e.a.y)*(e.b.x-e.a.x))/(e.b.y-e.a.y)
				crossings = append(crossings, crossing{x: x, delta: e.delta})
			}
			active = kept
			sort.Slice(crossings, func(i, j int) bool { return crossings[i].x < crossings[j].x })
			winding := 0
			for i := 1; i < len(crossings); i++ {
				winding += crossings[i-1].delta
				filled := winding != 0
				if rule == EvenOdd {
					filled = winding&1 != 0
				}
				if !filled {
					continue
				}
				left := math.Max(crossings[i-1].x, area.x0)
				right := math.Min(crossings[i].x, area.x1)
				if left < right {
					count := int(math.Ceil(right)) - int(math.Floor(left))
					if err := s.consume(int64(count) * pixelCost); err != nil {
						return err
					}
					addSpan(row, x0, left, right, weight, area)
				}
			}
		}
		for x := 0; x < len(row); x++ {
			value := row[x]
			coverage := uint8(math.Round(math.Min(255, math.Max(0, value*255/float64(subRows)))))
			if coverage == 0 {
				continue
			}
			if run != nil && coverage == 255 {
				start := x
				for x+1 < len(row) && math.Round(math.Min(255, row[x+1]*255/float64(subRows))) == 255 {
					x++
				}
				run(y, x0+start, x0+x+1)
				continue
			}
			visit(y*s.w+x0+x, coverage)
		}
	}
	return nil
}

func mul255(a, b int) int { return (a*b + 127) / 255 }

func (s *Surface) blend(i int, coverage uint8, c color.NRGBA) {
	for _, clip := range s.clips {
		if clip.mask != nil {
			coverage = uint8(mul255(int(coverage), int(clip.mask.at(i%s.w, i/s.w))))
		}
	}
	alpha := mul255(int(c.A), int(coverage))
	if alpha == 0 {
		return
	}
	p, j := s.pixel(i/s.w, i%s.w)
	p[j] = uint8(mul255(int(c.R), alpha) + mul255(int(p[j]), 255-alpha))
	p[j+1] = uint8(mul255(int(c.G), alpha) + mul255(int(p[j+1]), 255-alpha))
	p[j+2] = uint8(mul255(int(c.B), alpha) + mul255(int(p[j+2]), 255-alpha))
	p[j+3] = uint8(alpha + mul255(int(p[j+3]), 255-alpha))
}

func (s *Surface) fillOpaqueRun(y, x0, x1 int, c color.NRGBA) {
	if len(s.groups) == 0 {
		for i := (y*s.w + x0) * 4; i < (y*s.w+x1)*4; i += 4 {
			s.pix[i], s.pix[i+1], s.pix[i+2], s.pix[i+3] = c.R, c.G, c.B, 255
		}
		return
	}
	g := &s.groups[len(s.groups)-1]
	for x := x0; x < x1; x++ {
		i := ((y-g.y0)*g.w + x - g.x0) * 4
		g.pix[i], g.pix[i+1], g.pix[i+2], g.pix[i+3] = c.R, c.G, c.B, 255
	}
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
	masks := s.pathMaskCount()
	var run func(int, int, int)
	if c.A == 255 && masks == 0 {
		run = func(y, x0, x1 int) { s.fillOpaqueRun(y, x0, x1, c) }
	}
	return s.raster(ctx, edges, rule, s.clipRect(), int64(masks+1), func(i int, n uint8) { s.blend(i, n, c) }, run)
}

// FillSource fills a path from a solid or gradient source. Solid sources use
// Fill's optimized path. Gradient stops must be finite, ordered, and bounded.
func (s *Surface) FillSource(ctx context.Context, path *Path, source PaintSource, rule FillRule, tr Affine) error {
	if !source.Gradient {
		return s.Fill(ctx, path, source.Solid, rule, tr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validRule(rule) || source.Spread > Repeat || len(source.Stops) == 0 {
		return ErrFillRule
	}
	for _, v := range [...]float64{source.X1, source.Y1, source.X2, source.Y2, source.Radius, source.FX, source.FY, source.InnerRadius} {
		if !finiteCoord(v) {
			return ErrCoordinate
		}
	}
	degenerate := source.Radial && source.Radius <= 0
	if source.Radial {
		fx, fy := source.FX, source.FY
		if !source.HasFocal {
			fx, fy = source.X1, source.Y1
		}
		source.radDX, source.radDY = source.X1-fx, source.Y1-fy
		source.radDR = source.Radius - source.InnerRadius
		source.radA = source.radDX*source.radDX + source.radDY*source.radDY - source.radDR*source.radDR
	}
	if !source.Radial && !source.Conic && source.X1 == source.X2 && source.Y1 == source.Y2 {
		degenerate = true
	}
	for i, stop := range source.Stops {
		if math.IsNaN(stop.Offset) || math.IsInf(stop.Offset, 0) || stop.Offset < 0 || stop.Offset > 1 || (i > 0 && stop.Offset < source.Stops[i-1].Offset) {
			return ErrPath
		}
	}
	gradientTransform := source.Transform
	if gradientTransform == (Affine{}) {
		gradientTransform = Identity
	}
	combined := Affine{A: tr.A*gradientTransform.A + tr.C*gradientTransform.B, B: tr.B*gradientTransform.A + tr.D*gradientTransform.B,
		C: tr.A*gradientTransform.C + tr.C*gradientTransform.D, D: tr.B*gradientTransform.C + tr.D*gradientTransform.D,
		E: tr.A*gradientTransform.E + tr.C*gradientTransform.F + tr.E, F: tr.B*gradientTransform.E + tr.D*gradientTransform.F + tr.F}
	det := combined.A*combined.D - combined.B*combined.C
	if !finiteCoord(det) || math.Abs(det) < 1e-18 {
		return nil
	}
	inv := Affine{A: combined.D / det, B: -combined.B / det, C: -combined.C / det, D: combined.A / det,
		E: (combined.C*combined.F - combined.D*combined.E) / det, F: (combined.B*combined.E - combined.A*combined.F) / det}
	edges, err := s.flatten(ctx, path, tr)
	if err != nil {
		return err
	}
	masks := s.pathMaskCount()
	return s.raster(ctx, edges, rule, s.clipRect(), int64(masks+1), func(i int, coverage uint8) {
		p, _ := inv.apply(point{float64(i%s.w) + 0.5, float64(i/s.w) + 0.5})
		c := source.sample(p)
		if degenerate {
			c = source.Stops[len(source.Stops)-1].Color
		}
		if source.OpacityScale != 0 {
			c.A = uint8(math.Round(float64(c.A) * (1 + source.OpacityScale)))
		}
		s.blend(i, coverage, c)
	}, nil)
}

func (source PaintSource) sample(p point) color.NRGBA {
	t := 0.0
	if source.Radial {
		fx, fy := source.FX, source.FY
		if !source.HasFocal {
			fx, fy = source.X1, source.Y1
		}
		qx, qy := p.x-fx, p.y-fy
		b := -2 * (qx*source.radDX + qy*source.radDY + source.InnerRadius*source.radDR)
		c := qx*qx + qy*qy - source.InnerRadius*source.InnerRadius
		valid := false
		accept := func(root float64) {
			if !math.IsNaN(root) && !math.IsInf(root, 0) && source.InnerRadius+root*source.radDR >= 0 && (!valid || root > t) {
				t = root
				valid = true
			}
		}
		if math.Abs(source.radA) < 1e-14 {
			if b != 0 {
				accept(-c / b)
			}
		} else {
			disc := b*b - 4*source.radA*c
			if disc >= 0 {
				root := math.Sqrt(disc)
				accept((-b + root) / (2 * source.radA))
				accept((-b - root) / (2 * source.radA))
			}
		}
		if !valid {
			return color.NRGBA{}
		}
	} else if source.Conic {
		t = math.Atan2(p.x-source.X1, source.Y1-p.y)/(2*math.Pi) - source.X2/360
		t -= math.Floor(t)
	} else {
		dx, dy := source.X2-source.X1, source.Y2-source.Y1
		denom := dx*dx + dy*dy
		if denom != 0 {
			t = ((p.x-source.X1)*dx + (p.y-source.Y1)*dy) / denom
		}
	}
	if source.StopEnd > source.StopStart {
		t = (t - source.StopStart) / (source.StopEnd - source.StopStart)
	}
	switch source.Spread {
	case Repeat:
		t -= math.Floor(t)
	case Reflect:
		t = math.Mod(t, 2)
		if t < 0 {
			t += 2
		}
		if t > 1 {
			t = 2 - t
		}
	default:
		t = math.Max(0, math.Min(1, t))
	}
	stops := source.Stops
	if len(stops) == 1 {
		return stops[0].Color
	}
	if t <= stops[0].Offset {
		return stops[0].Color
	}
	i := sort.Search(len(stops), func(i int) bool { return stops[i].Offset > t })
	if i == 0 {
		return stops[0].Color
	}
	if i == len(stops) {
		return stops[len(stops)-1].Color
	}
	left, right := stops[i-1], stops[i]
	f := (t - left.Offset) / (right.Offset - left.Offset)
	if i < len(source.Hints) && source.Hints[i] > 0 && source.Hints[i] < 1 {
		f = math.Pow(f, math.Log(.5)/math.Log(source.Hints[i]))
	}
	if source.Premultiplied {
		a := float64(lerp8(left.Color.A, right.Color.A, f))
		if a == 0 {
			return color.NRGBA{}
		}
		mix := func(x, y uint8) uint8 {
			v := (float64(x)*float64(left.Color.A)*(1-f) + float64(y)*float64(right.Color.A)*f) / a
			return uint8(math.Round(math.Max(0, math.Min(255, v))))
		}
		return color.NRGBA{R: mix(left.Color.R, right.Color.R), G: mix(left.Color.G, right.Color.G), B: mix(left.Color.B, right.Color.B), A: uint8(a)}
	}
	return color.NRGBA{R: lerp8(left.Color.R, right.Color.R, f), G: lerp8(left.Color.G, right.Color.G, f), B: lerp8(left.Color.B, right.Color.B, f), A: lerp8(left.Color.A, right.Color.A, f)}
}

func lerp8(a, b uint8, t float64) uint8 {
	return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t))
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
	if err := s.consume(1); err != nil {
		return err
	}
	s.clips = append(s.clips, clipFrame{area: s.clipArea().intersect(rect{x0, y0, x1, y1})})
	return nil
}

// PushClipPath intersects the current clip with a path coverage mask.
func (s *Surface) PushClipPath(ctx context.Context, path *Path, rule FillRule, tr Affine) error {
	return s.PushClip(ctx, []ClipPathShape{{Path: path, Rule: rule, Transform: tr}})
}

// PushClip adds the maximum coverage of several independently ruled paths as
// one intersecting clip region.
func (s *Surface) PushClip(ctx context.Context, shapes []ClipPathShape) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(s.clips) >= s.limits.MaxClipDepth {
		return ErrLimit
	}
	if err := s.consume(1); err != nil {
		return err
	}
	area := rect{}
	for _, shape := range shapes {
		if !validRule(shape.Rule) {
			return ErrFillRule
		}
		tr := shape.Transform
		if tr == (Affine{}) {
			tr = Identity
		}
		edges, err := s.flatten(ctx, shape.Path, tr)
		if err != nil {
			return err
		}
		b := edgeBounds(edges)
		if b.empty() {
			continue
		}
		if area.empty() {
			area = b
		} else {
			area = rect{math.Min(area.x0, b.x0), math.Min(area.y0, b.y0), math.Max(area.x1, b.x1), math.Max(area.y1, b.y1)}
		}
	}
	area = area.intersect(s.clipArea())
	if area.empty() {
		s.clips = append(s.clips, clipFrame{area: rect{}})
		return nil
	}
	x0, y0, x1, y1 := area.pixelBounds()
	bytes := int64(x1-x0) * int64(y1-y0)
	maskArea := rect{float64(x0), float64(y0), float64(x1), float64(y1)}
	pix, err := s.unionClipMask(ctx, shapes, maskArea, 0)
	if err != nil {
		return err
	}
	mask := &clipMask{x0: x0, y0: y0, w: x1 - x0, h: y1 - y0, pix: pix}
	s.maskBytes += bytes
	s.releaseMask(bytes)
	s.clips = append(s.clips, clipFrame{area: area, mask: mask})
	return nil
}

func (s *Surface) unionClipMask(ctx context.Context, shapes []ClipPathShape, area rect, depth int) ([]uint8, error) {
	if depth > 32 || len(s.clips)+depth >= s.limits.MaxClipDepth {
		return nil, ErrLimit
	}
	x0, y0, x1, y1 := area.pixelBounds()
	w, h := x1-x0, y1-y0
	size := int64(w) * int64(h)
	if err := s.reserveMask(size); err != nil {
		return nil, err
	}
	keep := false
	partReserved := int64(0)
	defer func() {
		s.releaseMask(partReserved)
		if !keep {
			s.releaseMask(size)
		}
	}()
	result := make([]uint8, size)
	var part []uint8
	for _, shape := range shapes {
		if !validRule(shape.Rule) {
			return nil, ErrFillRule
		}
		tr := shape.Transform
		if tr == (Affine{}) {
			tr = Identity
		}
		edges, err := s.flatten(ctx, shape.Path, tr)
		if err != nil {
			return nil, err
		}
		b := edgeBounds(edges).intersect(area)
		if b.empty() {
			continue
		}
		bx0, by0, bx1, by1 := b.pixelBounds()
		pw, ph := bx1-bx0, by1-by0
		partSize := int64(pw) * int64(ph)
		if err := s.consume(partSize); err != nil {
			return nil, err
		}
		direct := len(shapes) == 1 && len(shape.Nested) == 0 && bx0 == x0 && by0 == y0 && pw == w && ph == h
		target := result
		if !direct {
			if partSize > partReserved {
				if err := s.reserveMask(partSize); err != nil {
					return nil, err
				}
				newPart := make([]uint8, partSize)
				s.releaseMask(partReserved)
				partReserved = partSize
				part = newPart
			}
			target = part[:partSize]
			clear(target)
		}
		partArea := rect{float64(bx0), float64(by0), float64(bx1), float64(by1)}
		if err := s.raster(ctx, edges, shape.Rule, partArea, 1, func(i int, n uint8) {
			x, y := i%s.w, i/s.w
			if direct {
				target[(y-y0)*w+x-x0] = n
			} else {
				target[(y-by0)*pw+x-bx0] = n
			}
		}, nil); err != nil {
			return nil, err
		}
		for _, nested := range shape.Nested {
			child, err := s.unionClipMask(ctx, nested, partArea, depth+1)
			if err != nil {
				return nil, err
			}
			if err := s.consume(partSize); err != nil {
				s.releaseMask(partSize)
				return nil, err
			}
			for i := range target {
				target[i] = uint8(mul255(int(target[i]), int(child[i])))
			}
			s.releaseMask(partSize)
		}
		if !direct {
			for y := 0; y < ph; y++ {
				for x := 0; x < pw; x++ {
					i := (y+by0-y0)*w + x + bx0 - x0
					n := target[y*pw+x]
					if n > result[i] {
						result[i] = n
					}
				}
			}
		}
	}
	keep = true
	return result, nil
}

// PopClip restores the clip active before the last push.
func (s *Surface) PopClip() error {
	if len(s.clips) == 0 {
		return ErrClipUnderflow
	}
	if mask := s.clips[len(s.clips)-1].mask; mask != nil {
		s.maskBytes -= int64(len(mask.pix))
	}
	s.clips[len(s.clips)-1] = clipFrame{}
	s.clips = s.clips[:len(s.clips)-1]
	return nil
}
