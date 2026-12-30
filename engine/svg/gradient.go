package svg

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

func gradientRef(value string) string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "url(") {
		return ""
	}
	end := strings.IndexByte(value, ')')
	if end < 0 {
		return ""
	}
	ref := strings.Trim(strings.TrimSpace(value[4:end]), "\"'")
	if len(ref) < 2 || ref[0] != '#' {
		return ""
	}
	return ref[1:]
}

type gradientDefinition struct {
	attrs  map[string]string
	stops  []paint.GradientStop
	units  string
	radial bool
	ok     bool
	err    error
}
type gradientKey struct {
	id string
	vp Viewport
}
type gradientSource struct {
	source *paint.PaintSource
	units  string
	ok     bool
	err    error
}
type gradientStops struct {
	stops []paint.GradientStop
	has   bool
	err   error
}
type gradientCache struct {
	definitions map[string]gradientDefinition
	sources     map[gradientKey]gradientSource
	stops       map[*dom.Node]gradientStops
}

func newGradientCache() *gradientCache {
	return &gradientCache{make(map[string]gradientDefinition), make(map[gradientKey]gradientSource), make(map[*dom.Node]gradientStops)}
}
func (cache *gradientCache) definition(id string, defs map[string]*dom.Node, maxDepth int) gradientDefinition {
	if d, ok := cache.definitions[id]; ok {
		return d
	}
	result := gradientDefinition{}
	defer func() { cache.definitions[id] = result }()
	chain := make([]*dom.Node, 0, 8)
	seen := make(map[string]bool)
	next := id
	for next != "" {
		if seen[next] {
			return result
		}
		if len(chain) >= maxDepth {
			result.err = ErrLimit
			return result
		}
		seen[next] = true
		node := defs[next]
		if node == nil || (node.LocalName() != "linearGradient" && node.LocalName() != "radialGradient") {
			return result
		}
		chain = append(chain, node)
		href := attribute(node, "href")
		if href == "" {
			href = attribute(node, "xlink:href")
		}
		if href == "" {
			break
		}
		if len(href) < 2 || href[0] != '#' {
			return result
		}
		next = href[1:]
	}
	result.radial = chain[0].LocalName() == "radialGradient"
	result.attrs = make(map[string]string)
	for i := len(chain) - 1; i >= 0; i-- {
		for _, name := range []string{"gradientUnits", "gradientTransform", "spreadMethod", "x1", "y1", "x2", "y2", "cx", "cy", "r", "fx", "fy", "fr"} {
			if v, ok := chain[i].GetAttribute(name); ok {
				result.attrs[name] = v
			}
		}
	}
	result.units = result.attrs["gradientUnits"]
	if result.units == "" {
		result.units = "objectBoundingBox"
	}
	for _, node := range chain {
		entry, ok := cache.stops[node]
		if !ok {
			entry = parseGradientStops(node)
			cache.stops[node] = entry
		}
		if entry.err != nil {
			result.err = entry.err
			return result
		}
		if entry.has {
			result.stops = entry.stops
			result.ok = len(entry.stops) > 0
			break
		}
	}
	return result
}
func parseGradientStops(node *dom.Node) gradientStops {
	out := gradientStops{}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != dom.ElementNode || child.LocalName() != "stop" {
			continue
		}
		out.has = true
		if len(out.stops) >= 4096 {
			out.err = ErrLimit
			return out
		}
		offset := gradientNumber(attribute(child, "offset"), 0)
		offset = math.Max(0, math.Min(1, offset))
		text := styleAttribute(child, "stop-color")
		if text == "" {
			text = "black"
		}
		c, ok := cssColor(text)
		if !ok {
			c = color.NRGBA{A: 255}
		}
		alpha := gradientNumber(styleAttribute(child, "stop-opacity"), 1)
		c.A = uint8(math.Round(float64(c.A) * math.Max(0, math.Min(1, alpha))))
		if len(out.stops) > 0 && offset < out.stops[len(out.stops)-1].Offset {
			offset = out.stops[len(out.stops)-1].Offset
		}
		out.stops = append(out.stops, paint.GradientStop{Offset: offset, Color: c})
	}
	return out
}
func cachedGradient(value string, defs map[string]*dom.Node, path *paint.Path, vp Viewport, maxDepth int, cache *gradientCache) (*paint.PaintSource, bool, error) {
	id := gradientRef(value)
	if id == "" {
		return nil, false, nil
	}
	key := gradientKey{id, vp}
	entry, ok := cache.sources[key]
	if !ok {
		def := cache.definition(id, defs, maxDepth)
		entry = gradientSource{units: def.units, ok: def.ok, err: def.err}
		if def.ok {
			source := &paint.PaintSource{Gradient: true, Radial: def.radial, Stops: def.stops, Transform: paint.Identity}
			attrs, units := def.attrs, def.units
			if attrs["spreadMethod"] == "reflect" {
				source.Spread = paint.Reflect
			} else if attrs["spreadMethod"] == "repeat" {
				source.Spread = paint.Repeat
			}
			if source.Radial {
				source.X1 = gradCoord(attrs, "cx", "50%", vp.Width, units)
				source.Y1 = gradCoord(attrs, "cy", "50%", vp.Height, units)
				source.Radius = gradCoord(attrs, "r", "50%", math.Hypot(vp.Width, vp.Height)/math.Sqrt2, units)
				source.FX = gradCoord(attrs, "fx", attrsValue(attrs, "cx", "50%"), vp.Width, units)
				source.FY = gradCoord(attrs, "fy", attrsValue(attrs, "cy", "50%"), vp.Height, units)
				source.InnerRadius = gradCoord(attrs, "fr", "0%", math.Hypot(vp.Width, vp.Height)/math.Sqrt2, units)
				source.HasFocal = true
			} else {
				source.X1 = gradCoord(attrs, "x1", "0%", vp.Width, units)
				source.Y1 = gradCoord(attrs, "y1", "0%", vp.Height, units)
				source.X2 = gradCoord(attrs, "x2", "100%", vp.Width, units)
				source.Y2 = gradCoord(attrs, "y2", "0%", vp.Height, units)
			}
			if tr, err := ParseTransform(attrs["gradientTransform"]); err == nil && attrs["gradientTransform"] != "" {
				source.Transform = tr
			}
			entry.source = source
		}
		cache.sources[key] = entry
	}
	if entry.err != nil {
		return nil, false, entry.err
	}
	if !entry.ok {
		return nil, false, nil
	}
	if entry.units == "userSpaceOnUse" {
		return entry.source, true, nil
	}
	box := pathBounds(path)
	result := *entry.source
	result.Transform = Mul(paint.Affine{A: box[2] - box[0], D: box[3] - box[1], E: box[0], F: box[1]}, result.Transform)
	return &result, true, nil
}

func gradientOpacity(source *paint.PaintSource, opacity float64) *paint.PaintSource {
	copySource := *source
	copySource.OpacityScale = opacity - 1
	return &copySource
}

func cssDecl(style, name, fallback string) string {
	for _, part := range strings.Split(style, ";") {
		key, value, ok := strings.Cut(part, ":")
		if ok && strings.TrimSpace(key) == name {
			return strings.TrimSpace(value)
		}
	}
	return fallback
}

func gradientNumber(text string, fallback float64) float64 {
	text = strings.TrimSpace(text)
	if strings.HasSuffix(text, "%") {
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(text, "%")), 64)
		if err == nil {
			return n / 100
		}
		return fallback
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return fallback
	}
	return n
}

func gradCoord(attrs map[string]string, name, fallback string, basis float64, units string) float64 {
	text := attrs[name]
	if text == "" {
		text = fallback
	}
	if units != "userSpaceOnUse" {
		value := gradientNumber(text, gradientNumber(fallback, 0))
		if math.Abs(value) > 1_000_000 {
			return gradientNumber(fallback, 0)
		}
		return value
	}
	n, err := length(text, basis)
	if err != nil || math.Abs(n) > 1_000_000 {
		n, err = length(fallback, basis)
		if err != nil || math.Abs(n) > 1_000_000 {
			return 0
		}
	}
	return n
}

func attrsValue(attrs map[string]string, name, fallback string) string {
	if attrs[name] != "" {
		return attrs[name]
	}
	return fallback
}

func pathBounds(path *paint.Path) [4]float64 {
	var box [4]float64
	first := true
	add := func(x, y float64) {
		if first {
			box = [4]float64{x, y, x, y}
			first = false
		} else {
			box[0] = math.Min(box[0], x)
			box[1] = math.Min(box[1], y)
			box[2] = math.Max(box[2], x)
			box[3] = math.Max(box[3], y)
		}
	}
	var current point2
	for _, c := range path.Commands() {
		switch c.Verb {
		case paint.PathMove:
			current = point2{c.Points[0], c.Points[1]}
			add(current.x, current.y)
		case paint.PathLine:
			current = point2{c.Points[0], c.Points[1]}
			add(current.x, current.y)
		case paint.PathQuad:
			q := point2{c.Points[0], c.Points[1]}
			end := point2{c.Points[2], c.Points[3]}
			add(end.x, end.y)
			for _, axis := range []int{0, 1} {
				p0, p1, p2 := current.x, q.x, end.x
				if axis == 1 {
					p0, p1, p2 = current.y, q.y, end.y
				}
				den := p0 - 2*p1 + p2
				if den != 0 {
					t := (p0 - p1) / den
					if t > 0 && t < 1 {
						x := quadAt(current.x, q.x, end.x, t)
						y := quadAt(current.y, q.y, end.y, t)
						add(x, y)
					}
				}
			}
			current = end
		case paint.PathCubic:
			c1 := point2{c.Points[0], c.Points[1]}
			c2 := point2{c.Points[2], c.Points[3]}
			end := point2{c.Points[4], c.Points[5]}
			add(end.x, end.y)
			roots := append(cubicRoots(current.x, c1.x, c2.x, end.x), cubicRoots(current.y, c1.y, c2.y, end.y)...)
			for _, t := range roots {
				add(cubicAt(current.x, c1.x, c2.x, end.x, t), cubicAt(current.y, c1.y, c2.y, end.y, t))
			}
			current = end
		}
	}
	return box
}

type point2 struct{ x, y float64 }

func quadAt(a, b, c, t float64) float64 { u := 1 - t; return u*u*a + 2*u*t*b + t*t*c }
func cubicAt(a, b, c, d, t float64) float64 {
	u := 1 - t
	return u*u*u*a + 3*u*u*t*b + 3*u*t*t*c + t*t*t*d
}
func cubicRoots(p0, p1, p2, p3 float64) []float64 {
	a := -p0 + 3*p1 - 3*p2 + p3
	b := 2 * (p0 - 2*p1 + p2)
	c := p1 - p0
	if math.Abs(a) < 1e-15 {
		if b == 0 {
			return nil
		}
		t := -c / b
		if t > 0 && t < 1 {
			return []float64{t}
		}
		return nil
	}
	disc := b*b - 4*a*c
	if disc < 0 {
		return nil
	}
	root := math.Sqrt(disc)
	out := []float64{}
	for _, t := range []float64{(-b + root) / (2 * a), (-b - root) / (2 * a)} {
		if t > 0 && t < 1 {
			out = append(out, t)
		}
	}
	return out
}
