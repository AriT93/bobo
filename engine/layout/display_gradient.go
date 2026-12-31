package layout

import (
	"image/color"
	"math"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/paint"
)

func gradientKind(name string) string {
	name = strings.TrimPrefix(name, "-webkit-")
	name = strings.TrimPrefix(name, "repeating-")
	switch name {
	case "linear-gradient", "radial-gradient", "conic-gradient":
		return name
	}
	return ""
}

func backgroundSizeGradient(v property.Value, bw, bh float64) (float64, float64) {
	w, h := bw, bh
	if len(v) > 0 {
		if n, ok := lengthOf(v[:1]).resolve(bw); ok {
			w = n
		}
	}
	if len(v) > 1 {
		if n, ok := lengthOf(v[1:2]).resolve(bh); ok {
			h = n
		}
	}
	return max(0, w), max(0, h)
}

func gradientAngle(it property.Item) (float64, bool) {
	switch it.Kind {
	case property.Number:
		return it.Num, it.Num == 0
	case property.Dimension:
		switch it.Str {
		case "deg":
			return it.Num, true
		case "turn":
			return it.Num * 360, true
		case "grad":
			return it.Num * .9, true
		case "rad":
			return it.Num * 180 / math.Pi, true
		}
	case property.MathValue:
		if it.Math != nil {
			m := it.Math.Resolve(func(n float64, unit string) (float64, string) {
				v, ok := gradientAngle(property.Item{Kind: property.Dimension, Num: n, Str: unit})
				if ok {
					return v, "deg"
				}
				return n, unit
			})
			if m.Op == 'v' && m.Unit == "deg" {
				return m.Num, true
			}
		}
	}
	return 0, false
}

func gradientPosition(it property.Item, base float64, angular bool) (float64, bool) {
	if it.Kind == property.Percentage {
		return it.Num * base / 100, true
	}
	if angular {
		if deg, ok := gradientAngle(it); ok {
			return deg / 360 * base, true
		}
		if it.Kind == property.MathValue && it.Math != nil {
			m := it.Math.Resolve(func(n float64, u string) (float64, string) {
				if u == "%" {
					return n * base / 100, "turn"
				}
				if deg, ok := gradientAngle(property.Item{Kind: property.Dimension, Num: n, Str: u}); ok {
					return deg / 360 * base, "turn"
				}
				return n, u
			})
			if m.Op == 'v' && m.Unit == "turn" {
				return m.Num, true
			}
		}
		return 0, false
	}
	return lengthOf(property.Value{it}).resolve(base)
}

type gradientColorStop struct {
	pos    float64
	set    bool
	color  color.NRGBA
	isHint bool
	hint   float64
}

func resolveGradient(it property.Item, style *sty, w, h float64) (*paint.PaintSource, bool) {
	kind := gradientKind(it.Str)
	if kind == "" || w <= 0 || h <= 0 {
		return nil, false
	}
	parts := it.Args.Split()
	if len(parts) < 2 {
		return nil, false
	}
	first := 0
	if len(parts[0]) == 0 || parts[0][0].Kind != property.ColorValue {
		first = 1
	}
	if len(parts)-first < 2 {
		return nil, false
	}
	args := property.Value(nil)
	if first == 1 {
		args = parts[0]
	}
	for i := 0; i < len(args); i++ {
		if args[i].Str == "in" {
			if i+1 >= len(args) || args[i+1].Str != "srgb" {
				return nil, false
			}
		}
	}
	s := &paint.PaintSource{Gradient: true, Premultiplied: true, Spread: paint.Pad, Transform: paint.Identity}
	if strings.Contains(it.Str, "repeating-") {
		s.Spread = paint.Repeat
	}
	base := 1.0
	switch kind {
	case "linear-gradient":
		angle := 180.0
		if len(args) > 0 {
			if a, ok := gradientAngle(args[0]); ok {
				angle = a
				if strings.HasPrefix(it.Str, "-webkit-") {
					angle = 90 - a // counterclockwise from the right
				}
			} else {
				to := false
				sx, sy := 0.0, 0.0
				for _, a := range args {
					switch a.Str {
					case "to":
						to = true
					case "left":
						sx = -1
					case "right":
						sx = 1
					case "top":
						sy = -1
					case "bottom":
						sy = 1
					}
				}
				if !to && strings.HasPrefix(it.Str, "-webkit-") {
					sx, sy = -sx, -sy
				}
				if sx != 0 || sy != 0 {
					if sx != 0 && sy != 0 {
						angle = math.Atan2(sx*h, -sy*w) * 180 / math.Pi
					} else {
						angle = math.Atan2(sx, -sy) * 180 / math.Pi
					}
				}
			}
		}
		a := angle * math.Pi / 180
		dx, dy := math.Sin(a), -math.Cos(a)
		base = math.Abs(w*dx) + math.Abs(h*dy)
		s.X1, s.Y1 = w/2-dx*base/2, h/2-dy*base/2
		s.X2, s.Y2 = w/2+dx*base/2, h/2+dy*base/2
	case "radial-gradient":
		s.Radial = true
		cx, cy := w/2, h/2
		shape, extent := "ellipse", "farthest-corner"
		for _, a := range args {
			if a.Str == "circle" {
				shape = "circle"
			}
		}
		var explicit []float64
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch a.Str {
			case "circle", "ellipse":
				shape = a.Str
			case "closest-side", "closest-corner", "farthest-side", "farthest-corner":
				extent = a.Str
			case "contain":
				extent = "closest-side"
			case "cover":
				extent = "farthest-corner"
			case "at":
				cx, cy = position(args[i+1:], 0, 0, w, h)
				i = len(args)
				continue
			}
			if a.Kind == property.Dimension || a.Kind == property.Percentage || a.Kind == property.MathValue {
				b := w
				if shape == "circle" {
					b = math.Hypot(w, h) / math.Sqrt2
				} else if len(explicit) == 1 {
					b = h
				}
				if v, ok := gradientPosition(a, b, false); ok {
					explicit = append(explicit, v)
				}
			}
		}
		rx, ry := 0.0, 0.0
		if len(explicit) > 0 {
			rx = explicit[0]
			ry = rx
			if len(explicit) > 1 {
				ry = explicit[1]
			}
		} else {
			dx, dy := math.Min(math.Abs(cx), math.Abs(w-cx)), math.Min(math.Abs(cy), math.Abs(h-cy))
			if strings.HasPrefix(extent, "farthest") {
				dx, dy = math.Max(math.Abs(cx), math.Abs(w-cx)), math.Max(math.Abs(cy), math.Abs(h-cy))
			}
			if shape == "circle" {
				if strings.HasSuffix(extent, "corner") {
					rx = math.Hypot(dx, dy)
				} else if strings.HasPrefix(extent, "closest") {
					rx = math.Min(dx, dy)
				} else {
					rx = math.Max(dx, dy)
				}
				ry = rx
			} else {
				rx, ry = dx, dy
				if strings.HasSuffix(extent, "corner") {
					rx *= math.Sqrt2
					ry *= math.Sqrt2
				}
			}
		}
		// CSS Images 3 §3.2.3 keeps a degenerate ellipse visible as a
		// near-line, and a zero circle as a tiny circle.
		if shape == "circle" && rx == 0 {
			rx, ry = .001, .001
		}
		if shape != "circle" {
			if rx == 0 {
				rx, ry = .001, 1000
			} else if ry == 0 {
				rx, ry = 1000, .001
			}
		}
		if rx < 0 || ry < 0 {
			return nil, false
		}
		s.X1, s.Y1 = cx, cy*rx/ry
		s.Radius = rx
		s.Transform = paint.Affine{A: 1, D: ry / rx}
		base = rx
	case "conic-gradient":
		s.Conic = true
		s.X1, s.Y1 = w/2, h/2
		for i := 0; i < len(args); i++ {
			switch args[i].Str {
			case "from":
				if i+1 < len(args) {
					s.X2, _ = gradientAngle(args[i+1]) // a conic source keeps its start here, in degrees
				}
			case "at":
				s.X1, s.Y1 = position(args[i+1:], 0, 0, w, h)
				i = len(args)
			}
		}
	}
	if !isFiniteGradient(base) || base <= 0 {
		return nil, false
	}
	stops, ok := gradientStops(parts[first:], style, base, kind == "conic-gradient", s.Spread == paint.Repeat)
	if !ok {
		return nil, false
	}
	last := len(stops) - 1
	start, end := stops[0].pos/base, stops[last].pos/base
	if !isFiniteGradient(start) || !isFiniteGradient(end) || end <= start {
		s.Stops = []paint.GradientStop{{Offset: 0, Color: stops[last].color}}
		return s, true
	}
	s.StopStart, s.StopEnd = start, end
	for _, st := range stops {
		s.Stops = append(s.Stops, paint.GradientStop{Offset: (st.pos/base - start) / (end - start), Color: st.color})
		s.Hints = append(s.Hints, st.hint)
	}
	return s, true
}

// gradientStops reads the color stops and gives each one a position (CSS
// Images 3 §3.4.3). hint of a result is the midpoint before it, from 0 to 1,
// or 0 for none.
func gradientStops(parts []property.Value, style *sty, base float64, angular, repeating bool) ([]gradientColorStop, bool) {
	var list []gradientColorStop // hints are entries of their own here
	for _, part := range parts {
		if len(part) == 0 {
			return nil, false
		}
		st := gradientColorStop{}
		positions := part
		if part[0].Kind == property.ColorValue {
			positions = part[1:]
			c := part[0].Color
			if c.IsCurrent() {
				st.color = displayColor(style, "color")
			} else {
				r, g, b, a := c.SRGB()
				st.color = color.NRGBA{uint8(math.Round(r)), uint8(math.Round(g)), uint8(math.Round(b)), uint8(math.Round(a * 255))}
			}
			if len(positions) == 0 {
				list = append(list, st)
				continue
			}
		} else {
			if len(part) != 1 || len(list) == 0 || list[len(list)-1].isHint {
				return nil, false
			}
			st.isHint = true
		}
		for _, it := range positions {
			v, ok := gradientPosition(it, base, angular)
			if !ok || !isFiniteGradient(v) {
				return nil, false
			}
			st.pos, st.set = v, true
			list = append(list, st)
		}
	}
	last := len(list) - 1
	if last < 1 || list[last].isHint {
		return nil, false
	}
	list[0].set = true // at 0 if it was not
	if !list[last].set {
		list[last].pos, list[last].set = base, true
	}
	// No position goes back; the ones without share the room between others.
	known := 0
	for i := 1; i <= last; i++ {
		if !list[i].set {
			continue
		}
		list[i].pos = max(list[i].pos, list[known].pos)
		step := (list[i].pos - list[known].pos) / float64(i-known)
		for k := known + 1; k < i; k++ {
			list[k].pos = list[known].pos + step*float64(k-known)
		}
		known = i
	}
	var out []gradientColorStop
	if !repeating && list[0].pos == list[last].pos {
		// One hard edge: the first color reaches it from far away.
		edge := list[0]
		edge.pos -= base
		out = append(out, edge)
	}
	for i, st := range list {
		if st.isHint {
			continue
		}
		if i > 0 && list[i-1].isHint {
			from, to := list[i-2], st
			mid := (list[i-1].pos - from.pos) / (to.pos - from.pos)
			switch {
			case !(to.pos > from.pos):
			case mid <= 0:
				out = append(out, gradientColorStop{pos: from.pos, color: to.color})
			case mid >= 1:
				out = append(out, gradientColorStop{pos: to.pos, color: from.color})
			default:
				st.hint = mid
			}
		}
		out = append(out, st)
	}
	return out, true
}

func isFiniteGradient(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
