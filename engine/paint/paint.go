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
	w, h       int
	pix        []byte
	limits     Limits
	remaining  int64
	clips      []clipFrame
	maskBytes  int64
	lastOpaque color.NRGBA
	hadOpaque  bool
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

func (s *Surface) clipRect() rect {
	if len(s.clips) == 0 {
		return rect{0, 0, float64(s.w), float64(s.h)}
	}
	return s.clips[len(s.clips)-1].area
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
	// The explicit float64 conversions round each product before additions.
	// This prevents arm64 FMA contraction from changing raster coverage.
	return checkedPoint(float64(a.A*p.x)+float64(a.C*p.y)+a.E, float64(a.B*p.x)+float64(a.D*p.y)+a.F)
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

func inside(x, y float64, edges []edge, rule FillRule) bool {
	winding := 0
	for _, e := range edges {
		up := e.a.y <= y && y < e.b.y
		down := e.b.y <= y && y < e.a.y
		if !up && !down {
			continue
		}
		crossX := e.a.x + float64((y-e.a.y)*(e.b.x-e.a.x))/(e.b.y-e.a.y)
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

func (s *Surface) blend(i int, coverage uint8, c color.NRGBA, union bool) {
	for _, clip := range s.clips {
		if clip.mask != nil {
			coverage = uint8(mul255(int(coverage), int(clip.mask.at(i%s.w, i/s.w))))
		}
	}
	alpha := mul255(int(c.A), int(coverage))
	if alpha == 0 {
		return
	}
	j := i * 4
	if union && int(s.pix[j]) == mul255(int(c.R), int(s.pix[j+3])) &&
		int(s.pix[j+1]) == mul255(int(c.G), int(s.pix[j+3])) &&
		int(s.pix[j+2]) == mul255(int(c.B), int(s.pix[j+3])) {
		alpha = min(255, int(s.pix[j+3])+alpha)
		s.pix[j], s.pix[j+1], s.pix[j+2], s.pix[j+3] =
			uint8(mul255(int(c.R), alpha)), uint8(mul255(int(c.G), alpha)), uint8(mul255(int(c.B), alpha)), uint8(alpha)
		return
	}
	s.pix[j] = uint8(mul255(int(c.R), alpha) + mul255(int(s.pix[j]), 255-alpha))
	s.pix[j+1] = uint8(mul255(int(c.G), alpha) + mul255(int(s.pix[j+1]), 255-alpha))
	s.pix[j+2] = uint8(mul255(int(c.B), alpha) + mul255(int(s.pix[j+2]), 255-alpha))
	s.pix[j+3] = uint8(alpha + mul255(int(s.pix[j+3]), 255-alpha))
}

func (s *Surface) fillOpaqueRun(y, x0, x1 int, c color.NRGBA) {
	for i := (y*s.w + x0) * 4; i < (y*s.w+x1)*4; i += 4 {
		s.pix[i], s.pix[i+1], s.pix[i+2], s.pix[i+3] = c.R, c.G, c.B, 255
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
	union := s.hadOpaque && masks == 0 && c.A == 255 && s.lastOpaque == c
	var run func(int, int, int)
	if c.A == 255 && masks == 0 {
		run = func(y, x0, x1 int) { s.fillOpaqueRun(y, x0, x1, c) }
	}
	err = s.raster(ctx, edges, rule, s.clipRect(), int64(masks+1), func(i int, n uint8) { s.blend(i, n, c, union) }, run)
	s.hadOpaque = err == nil && c.A == 255 && masks == 0
	s.lastOpaque = c
	return err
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
	s.clips = append(s.clips, clipFrame{area: s.clipRect().intersect(rect{x0, y0, x1, y1})})
	s.hadOpaque = false
	return nil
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
	area := edgeBounds(edges).intersect(s.clipRect())
	if area.empty() {
		s.clips = append(s.clips, clipFrame{area: rect{}})
		s.hadOpaque = false
		return nil
	}
	x0, y0, x1, y1 := area.pixelBounds()
	bytes := int64(x1-x0) * int64(y1-y0)
	if bytes > s.limits.MaxMaskBytes-s.maskBytes {
		return ErrLimit
	}
	mask := &clipMask{x0: x0, y0: y0, w: x1 - x0, h: y1 - y0, pix: make([]uint8, bytes)}
	// Rasterize the path over the mask's pixel bounds. The fractional rectangle
	// clip is applied once by Fill, rather than being baked into this mask too.
	maskArea := rect{float64(x0), float64(y0), float64(x1), float64(y1)}
	if err := s.raster(ctx, edges, rule, maskArea, 1, func(i int, n uint8) {
		x, y := i%s.w, i/s.w
		mask.pix[(y-y0)*mask.w+x-x0] = n
	}, nil); err != nil {
		return err
	}
	s.maskBytes += bytes
	s.clips = append(s.clips, clipFrame{area: area, mask: mask})
	s.hadOpaque = false
	return nil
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
	s.hadOpaque = false
	return nil
}
