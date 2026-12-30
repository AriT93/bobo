package paint

import (
	"context"
	"math"
)

// arcTolerance is the largest distance in device pixels between a round cap or
// join and its straight pieces.
const arcTolerance = 0.01

// LineCap is the shape of the ends of a stroke.
type LineCap uint8

const (
	ButtCap LineCap = iota
	RoundCap
	SquareCap
)

// LineJoin is the shape of the corners of a stroke.
type LineJoin uint8

const (
	MiterJoin LineJoin = iota
	RoundJoin
	BevelJoin
)

// StrokeStyle describes a pen in user coordinates.
type StrokeStyle struct {
	Width      float64
	Cap        LineCap
	Join       LineJoin
	MiterLimit float64
	Dashes     []float64
	DashOffset float64
}

// strokeRun is one connected piece of the pen's way.
type strokeRun struct {
	pts    []point
	closed bool
	// dir is the direction of a dash of length zero.
	dir point
}

func appendStrokePoint(run *strokeRun, p point, limit int) error {
	if len(run.pts) > 0 && run.pts[len(run.pts)-1] == p {
		return nil
	}
	if len(run.pts) >= limit {
		return ErrLimit
	}
	run.pts = append(run.pts, p)
	return nil
}

// Stroke returns an outline to fill with NonZero. A maxPoints of 0 means the
// default limit for the points of the outline.
func Stroke(ctx context.Context, source *Path, style StrokeStyle, tr Affine, maxPoints int) (*Path, error) {
	limit := maxPoints
	if limit == 0 {
		limit = defaultMaxPoints
	}
	if limit <= 0 || limit > maximumSegments {
		return nil, ErrLimit
	}
	out := NewPath(limit)
	if source == nil {
		return nil, ErrPath
	}
	if !finiteCoord(style.Width) || !finiteCoord(style.DashOffset) || style.Width < 0 || math.IsNaN(style.MiterLimit) || math.IsInf(style.MiterLimit, 0) || style.Cap > SquareCap || style.Join > BevelJoin {
		return nil, ErrCoordinate
	}
	if _, err := tr.apply(point{}); err != nil {
		return nil, err
	}
	if style.Width == 0 {
		return out, nil
	}
	if style.MiterLimit == 0 {
		style.MiterLimit = 4
	} else if style.MiterLimit < 1 {
		style.MiterLimit = 1
	}
	// A larger device scale needs smaller user-space curve and arc pieces.
	scale := math.Hypot(math.Hypot(tr.A, tr.B), math.Hypot(tr.C, tr.D))
	if scale < 1 {
		scale = 1
	}
	subpaths, err := collectStrokeSubpaths(ctx, source, scale, limit)
	if err != nil {
		return nil, err
	}
	runs, err := dashStrokeSubpaths(ctx, subpaths, style, limit)
	if err != nil {
		return nil, err
	}
	return outlineStrokeRuns(ctx, runs, style, tr, scale, limit)
}

// join fills the outer corner at b between the segments from a and to c.
func (o *strokeOutliner) join(a, b, c point, style StrokeStyle) error {
	h := o.radius
	u := point{b.x - a.x, b.y - a.y}
	v := point{c.x - b.x, c.y - b.y}
	ul, vl := math.Hypot(u.x, u.y), math.Hypot(v.x, v.y)
	if ul == 0 || vl == 0 {
		return nil
	}
	u.x /= ul
	u.y /= ul
	v.x /= vl
	v.y /= vl
	cross := float64(u.x*v.y) - float64(u.y*v.x)
	dot := float64(u.x*v.x) + float64(u.y*v.y)
	if math.Abs(cross) < 1e-10 {
		// A turn back has no outer corner: only a round join shows.
		if dot < 0 && style.Join == RoundJoin {
			return o.circle(b)
		}
		return nil
	}
	sign := -1.0
	if cross < 0 {
		sign = 1
	}
	n1 := point{-u.y * h * sign, u.x * h * sign}
	n2 := point{-v.y * h * sign, v.x * h * sign}
	o1 := point{b.x + n1.x, b.y + n1.y}
	o2 := point{b.x + n2.x, b.y + n2.y}
	if style.Join == RoundJoin {
		return o.wedge(b, n1, n2)
	}
	if style.Join == MiterJoin {
		distance := h / math.Sqrt((1+dot)/2)
		if distance <= h*style.MiterLimit && !math.IsInf(distance, 0) && !math.IsNaN(distance) {
			t := -h * sign * (1 - dot) / cross
			m := point{float64(o1.x + float64(u.x*t)), float64(o1.y + float64(u.y*t))}
			return o.polygon(b, o1, m, o2)
		}
	}
	return o.polygon(b, o1, o2)
}

type strokeOutliner struct {
	path      *Path
	transform Affine
	radius    float64
	scale     float64
	limit     int
}

func (o *strokeOutliner) polygon(points ...point) error {
	if len(points) < 3 {
		return nil
	}
	area := 0.0
	for index, current := range points {
		next := points[(index+1)%len(points)]
		area += float64(current.x*next.y) - float64(next.x*current.y)
	}
	if area > 0 {
		for left, right := 0, len(points)-1; left < right; left, right = left+1, right-1 {
			points[left], points[right] = points[right], points[left]
		}
	}
	for index, current := range points {
		device, err := o.transform.apply(current)
		if err != nil {
			return err
		}
		if index == 0 {
			err = o.path.MoveTo(device.x, device.y)
		} else {
			err = o.path.LineTo(device.x, device.y)
		}
		if err != nil {
			return err
		}
	}
	return o.path.Close()
}

// arcStep is the angle of one straight piece of a round cap or join.
func (o *strokeOutliner) arcStep() float64 {
	return 2 * math.Acos(math.Max(math.Sqrt2/2, 1-arcTolerance/(o.radius*o.scale)))
}

// wedge fills the sector between two offsets of the pen, the short way round.
func (o *strokeOutliner) wedge(center, from, to point) error {
	start := math.Atan2(from.y, from.x)
	turn := math.Remainder(math.Atan2(to.y, to.x)-start, 2*math.Pi)
	pieces := int(math.Ceil(math.Abs(turn) / o.arcStep()))
	if pieces > o.limit {
		return ErrLimit
	}
	points := make([]point, 0, pieces+2)
	points = append(points, center, point{center.x + from.x, center.y + from.y})
	for index := 1; index < pieces; index++ {
		angle := start + float64(turn*float64(index))/float64(pieces)
		points = append(points, point{center.x + float64(o.radius*math.Cos(angle)), center.y + float64(o.radius*math.Sin(angle))})
	}
	return o.polygon(append(points, point{center.x + to.x, center.y + to.y})...)
}

func (o *strokeOutliner) circle(center point) error {
	segments := int(math.Ceil(2 * math.Pi / o.arcStep()))
	if segments > o.limit {
		return ErrLimit
	}
	points := make([]point, 0, segments)
	for index := 0; index < segments; index++ {
		angle := 2 * math.Pi * float64(index) / float64(segments)
		points = append(points, point{center.x + float64(o.radius*math.Cos(angle)), center.y + float64(o.radius*math.Sin(angle))})
	}
	return o.polygon(points...)
}

func (o *strokeOutliner) segment(start, end point, first, last, closed bool, cap LineCap) error {
	dx, dy := end.x-start.x, end.y-start.y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return nil
	}
	ux, uy := dx/length, dy/length
	nx, ny := -uy*o.radius, ux*o.radius
	if !closed && cap == SquareCap {
		if first {
			start = point{start.x - ux*o.radius, start.y - uy*o.radius}
		}
		if last {
			end = point{end.x + ux*o.radius, end.y + uy*o.radius}
		}
	}
	return o.polygon(
		point{start.x + nx, start.y + ny},
		point{end.x + nx, end.y + ny},
		point{end.x - nx, end.y - ny},
		point{start.x - nx, start.y - ny},
	)
}

// square fills the two square caps of a line of length zero.
func (o *strokeOutliner) square(center, dir point) error {
	if dir == (point{}) {
		dir.x = 1
	}
	x, y := dir.x*o.radius, dir.y*o.radius
	return o.polygon(
		point{center.x - x + y, center.y - y - x},
		point{center.x + x + y, center.y + y - x},
		point{center.x + x - y, center.y + y + x},
		point{center.x - x - y, center.y - y + x},
	)
}

func (o *strokeOutliner) run(run strokeRun, style StrokeStyle) error {
	points := run.pts
	if len(points) == 0 {
		return nil
	}
	if len(points) == 1 {
		switch style.Cap {
		case RoundCap:
			return o.circle(points[0])
		case SquareCap:
			return o.square(points[0], run.dir)
		}
		return nil
	}
	segments := len(points) - 1
	if run.closed {
		segments = len(points)
	}
	for index := 0; index < segments; index++ {
		if err := o.segment(points[index], points[(index+1)%len(points)], index == 0, index == segments-1, run.closed, style.Cap); err != nil {
			return err
		}
	}
	for index := 1; index < segments; index++ {
		if err := o.join(points[index-1], points[index], points[(index+1)%len(points)], style); err != nil {
			return err
		}
	}
	if run.closed {
		return o.join(points[len(points)-1], points[0], points[1], style)
	}
	if style.Cap == RoundCap {
		if err := o.circle(points[0]); err != nil {
			return err
		}
		return o.circle(points[len(points)-1])
	}
	return nil
}

func outlineStrokeRuns(ctx context.Context, runs []strokeRun, style StrokeStyle, tr Affine, scale float64, limit int) (*Path, error) {
	outliner := strokeOutliner{path: NewPath(limit), transform: tr, radius: style.Width / 2, scale: scale, limit: limit}
	for _, run := range runs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := outliner.run(run, style); err != nil {
			return nil, err
		}
	}
	return outliner.path, nil
}

func dashStrokeSubpaths(ctx context.Context, subpaths []strokeRun, style StrokeStyle, limit int) ([]strokeRun, error) {
	// Validate the entire dash list. Odd lists repeat implicitly.
	period := 0.0
	solid := false
	for index, d := range style.Dashes {
		if index&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if math.IsNaN(d) || math.IsInf(d, 0) || d < 0 {
			solid = true
			break
		}
		period += d
	}
	if period == 0 || !finiteCoord(period) {
		solid = true
	}
	if len(style.Dashes)%2 == 1 {
		period *= 2
	}
	if !finiteCoord(period) {
		solid = true
	}
	getDash := func(i int) float64 { return style.Dashes[i%len(style.Dashes)] }
	var runs []strokeRun
	for _, sub := range subpaths {
		firstRun := len(runs)
		if solid {
			runs = append(runs, sub)
			continue
		}
		pts := sub.pts
		if sub.closed && len(pts) > 1 {
			pts = append(append([]point(nil), pts...), pts[0])
		}
		if len(pts) < 2 {
			runs = append(runs, sub)
			continue
		}
		phase := math.Mod(style.DashOffset, period)
		if phase < 0 {
			phase += period
		}
		idx := 0
		// A dash of length zero at the start stays: it may draw a dot.
		for phase >= getDash(idx) && (phase > 0 || getDash(idx) > 0) {
			d := getDash(idx)
			idx++
			if d > 0 {
				phase -= d
			}
			if idx > 2*len(style.Dashes) {
				break
			}
		}
		left := getDash(idx) - phase
		var active strokeRun
		for j := 1; j < len(pts); j++ {
			a, b := pts[j-1], pts[j]
			length := math.Hypot(b.x-a.x, b.y-a.y)
			if length == 0 {
				continue
			}
			pos := 0.0
			for pos < length {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if len(runs) > limit || len(active.pts) > limit {
					return nil, ErrLimit
				}
				if left <= 0 {
					if idx%2 == 0 {
						if len(active.pts) == 0 {
							dir := point{(b.x - a.x) / length, (b.y - a.y) / length}
							dot := point{a.x + float64(dir.x*pos), a.y + float64(dir.y*pos)}
							active = strokeRun{pts: []point{dot}, dir: dir}
						}
						runs = append(runs, active)
						active = strokeRun{}
					}
					idx++
					left = getDash(idx)
					continue
				}
				step := math.Min(left, length-pos)
				next := pos + step
				if idx%2 == 0 {
					p := point{float64(a.x + float64((b.x-a.x)*(pos/length))), float64(a.y + float64((b.y-a.y)*(pos/length)))}
					q := point{float64(a.x + float64((b.x-a.x)*(next/length))), float64(a.y + float64((b.y-a.y)*(next/length)))}
					if err := appendStrokePoint(&active, p, limit); err != nil {
						return nil, err
					}
					if err := appendStrokePoint(&active, q, limit); err != nil {
						return nil, err
					}
				}
				pos = next
				left -= step
			}
		}
		if len(active.pts) > 0 {
			runs = append(runs, active)
		}
		if sub.closed && len(runs) > firstRun {
			first := &runs[firstRun]
			last := &runs[len(runs)-1]
			if first.pts[0] == pts[0] && last.pts[len(last.pts)-1] == pts[0] {
				if firstRun == len(runs)-1 {
					if len(first.pts) == 1 {
						continue
					}
					first.closed = true
					first.pts = first.pts[:len(first.pts)-1]
				} else {
					if len(last.pts)+len(first.pts)-1 > limit {
						return nil, ErrLimit
					}
					first.pts = append(last.pts, first.pts[1:]...)
					runs = runs[:len(runs)-1]
				}
			}
		}
	}
	return runs, nil
}

func collectStrokeSubpaths(ctx context.Context, source *Path, scale float64, limit int) ([]strokeRun, error) {
	var subpaths []strokeRun
	var run strokeRun
	flush := func() {
		if len(run.pts) > 0 {
			subpaths = append(subpaths, run)
		}
		run = strokeRun{}
	}
	var current point
	for i, c := range source.commands {
		if i&63 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		switch c.kind {
		case move:
			flush()
			current = c.p[0]
			if err := appendStrokePoint(&run, current, limit); err != nil {
				return nil, err
			}
		case line:
			current = c.p[0]
			if err := appendStrokePoint(&run, current, limit); err != nil {
				return nil, err
			}
		case quad, cubic:
			start := current
			var flatten func(point, point, point, point, int) error
			flatten = func(a, b, d, e point, depth int) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				flat := false
				if c.kind == quad {
					flat = deviation(b, a, d)*scale <= curveTolerance && math.Hypot(b.x-a.x, b.y-a.y)+math.Hypot(d.x-b.x, d.y-b.y)-math.Hypot(d.x-a.x, d.y-a.y) <= curveTolerance/scale
				} else {
					flat = math.Max(deviation(b, a, e), deviation(d, a, e))*scale <= curveTolerance && math.Hypot(b.x-a.x, b.y-a.y)+math.Hypot(d.x-b.x, d.y-b.y)+math.Hypot(e.x-d.x, e.y-d.y)-math.Hypot(e.x-a.x, e.y-a.y) <= curveTolerance/scale
				}
				if flat {
					if c.kind == quad {
						return appendStrokePoint(&run, d, limit)
					}
					return appendStrokePoint(&run, e, limit)
				}
				if depth >= maxCurveDepth {
					return ErrLimit
				}
				if c.kind == quad {
					ab, bd := midpoint(a, b), midpoint(b, d)
					m := midpoint(ab, bd)
					if err := flatten(a, ab, m, point{}, depth+1); err != nil {
						return err
					}
					return flatten(m, bd, d, point{}, depth+1)
				}
				ab, bd, de := midpoint(a, b), midpoint(b, d), midpoint(d, e)
				abd, bde := midpoint(ab, bd), midpoint(bd, de)
				m := midpoint(abd, bde)
				if err := flatten(a, ab, abd, m, depth+1); err != nil {
					return err
				}
				return flatten(m, bde, de, e, depth+1)
			}
			if c.kind == quad {
				current = c.p[1]
				if err := flatten(start, c.p[0], current, point{}, 0); err != nil {
					return nil, err
				}
			} else {
				current = c.p[2]
				if err := flatten(start, c.p[0], c.p[1], current, 0); err != nil {
					return nil, err
				}
			}
		case closePath:
			run.closed = true
			// The last point may already be the first one.
			if last := len(run.pts) - 1; last > 0 && run.pts[last] == run.pts[0] {
				run.pts = run.pts[:last]
			}
			flush()
		}
	}
	flush()
	return subpaths, nil
}
