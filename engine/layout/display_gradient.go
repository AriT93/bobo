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
	pos   float64
	set   bool
	color color.NRGBA
	hint  float64
}

func resolveGradient(it property.Item, style *sty, w, h float64) (paint.PaintSource, bool) {
	kind := gradientKind(it.Str)
	if kind == "" || w <= 0 || h <= 0 {
		return paint.PaintSource{}, false
	}
	parts := it.Args.Split()
	if len(parts) < 2 {
		return paint.PaintSource{}, false
	}
	first := 0
	if len(parts[0]) == 0 || parts[0][0].Kind != property.ColorValue {
		first = 1
	}
	if len(parts)-first < 2 {
		return paint.PaintSource{}, false
	}
	args := property.Value(nil)
	if first == 1 {
		args = parts[0]
	}
	for i := 0; i < len(args); i++ {
		if args[i].Str == "in" {
			if i+1 >= len(args) || args[i+1].Str != "srgb" {
				return paint.PaintSource{}, false
			}
		}
	}
	s := paint.PaintSource{Gradient: true, Premultiplied: true, Spread: paint.Pad, Transform: paint.Identity}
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
			return paint.PaintSource{}, false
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
					s.X2, _ = gradientAngle(args[i+1])
				}
			case "at":
				s.X1, s.Y1 = position(args[i+1:], 0, 0, w, h)
				i = len(args)
			}
		}
	}
	if !isFiniteGradient(base) || base <= 0 {
		return paint.PaintSource{}, false
	}
	var stops []gradientColorStop
	angular := kind == "conic-gradient"
	for _, part := range parts[first:] {
		if len(part) == 0 {
			return paint.PaintSource{}, false
		}
		if part[0].Kind != property.ColorValue {
			if len(part) != 1 || len(stops) == 0 {
				return paint.PaintSource{}, false
			}
			v, ok := gradientPosition(part[0], base, angular)
			if !ok {
				return paint.PaintSource{}, false
			}
			stops[len(stops)-1].hint = v
			continue
		}
		c := part[0].Color
		col := color.NRGBA{}
		if c.IsCurrent() {
			col = displayColor(style, "color")
		} else {
			r, g, b, a := c.SRGB()
			col = color.NRGBA{uint8(math.Round(r)), uint8(math.Round(g)), uint8(math.Round(b)), uint8(math.Round(a * 255))}
		}
		if len(part) == 1 {
			stops = append(stops, gradientColorStop{color: col})
			continue
		}
		for _, p := range part[1:] {
			v, ok := gradientPosition(p, base, angular)
			if !ok {
				return paint.PaintSource{}, false
			}
			stops = append(stops, gradientColorStop{pos: v, set: true, color: col})
		}
	}
	if len(stops) < 2 {
		return paint.PaintSource{}, false
	}
	if !stops[0].set {
		stops[0].pos = 0
		stops[0].set = true
	}
	last := len(stops) - 1
	if !stops[last].set {
		stops[last].pos = base
		stops[last].set = true
	}
	for i := 1; i < len(stops); i++ {
		if stops[i].set && stops[i].pos < stops[i-1].pos && stops[i-1].set {
			stops[i].pos = stops[i-1].pos
		}
	}
	for i := 1; i < len(stops); {
		if stops[i].set {
			i++
			continue
		}
		j := i
		for j < len(stops) && !stops[j].set {
			j++
		}
		step := (stops[j].pos - stops[i-1].pos) / float64(j-i+1)
		for k := i; k < j; k++ {
			stops[k].pos = stops[i-1].pos + step*float64(k-i+1)
			stops[k].set = true
		}
		i = j + 1
	}
	start, end := stops[0].pos/base, stops[last].pos/base
	if !isFiniteGradient(start) || !isFiniteGradient(end) || end <= start {
		s.Stops = []paint.GradientStop{{Offset: 0, Color: stops[last].color}}
		return s, true
	}
	s.StopStart, s.StopEnd = start, end
	for i, st := range stops {
		v := (st.pos/base - start) / (end - start)
		stop := paint.GradientStop{Offset: v, Color: st.color}
		hint := 0.0
		if i > 0 && stops[i-1].hint != 0 && st.pos > stops[i-1].pos {
			hint = (stops[i-1].hint - stops[i-1].pos) / (st.pos - stops[i-1].pos)
		}
		s.Stops = append(s.Stops, stop)
		s.Hints = append(s.Hints, hint)
	}
	return s, true
}

func isFiniteGradient(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
