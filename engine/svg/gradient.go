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

func resolveGradient(value string, defs map[string]*dom.Node, path *paint.Path, vp Viewport, maxDepth int) (*paint.PaintSource, bool, error) {
	id := gradientRef(value)
	if id == "" {
		return nil, false, nil
	}
	chain := make([]*dom.Node, 0, maxDepth)
	seen := make(map[string]bool)
	for len(chain) < maxDepth {
		if seen[id] {
			return nil, false, nil
		}
		seen[id] = true
		node := defs[id]
		if node == nil || (node.LocalName() != "linearGradient" && node.LocalName() != "radialGradient") {
			return nil, false, nil
		}
		chain = append(chain, node)
		href := attribute(node, "href")
		if href == "" {
			href = attribute(node, "xlink:href")
		}
		if href == "" {
			break
		}
		if !strings.HasPrefix(href, "#") || len(href) < 2 {
			return nil, false, nil
		}
		id = href[1:]
	}
	if len(chain) == maxDepth && (attribute(chain[len(chain)-1], "href") != "" || attribute(chain[len(chain)-1], "xlink:href") != "") {
		return nil, false, ErrLimit
	}
	base := chain[0]
	attrs := map[string]string{}
	for i := len(chain) - 1; i >= 0; i-- {
		for _, name := range []string{"gradientUnits", "gradientTransform", "spreadMethod", "x1", "y1", "x2", "y2", "cx", "cy", "r", "fx", "fy", "fr"} {
			if v, ok := chain[i].GetAttribute(name); ok {
				attrs[name] = v
			}
		}
	}
	stopsNode := (*dom.Node)(nil)
	for _, n := range chain {
		if hasElement(n, "stop") {
			stopsNode = n
			break
		}
	}
	if stopsNode == nil {
		return nil, false, nil
	}
	stops := make([]paint.GradientStop, 0, 8)
	for child := stopsNode.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != dom.ElementNode || child.LocalName() != "stop" {
			continue
		}
		if len(stops) >= 4096 {
			return nil, false, ErrLimit
		}
		offset := gradientNumber(attribute(child, "offset"), 0)
		offset = math.Max(0, math.Min(1, offset))
		text := attribute(child, "stop-color")
		if text == "" {
			text = "black"
		}
		if strings.Contains(attribute(child, "style"), "stop-color:") {
			text = cssDecl(attribute(child, "style"), "stop-color", text)
		}
		c, ok := cssColor(text)
		if !ok {
			c = color.NRGBA{A: 255}
		}
		alpha := 1.0
		if a := attribute(child, "stop-opacity"); a != "" {
			alpha = gradientNumber(a, 1)
		}
		if a := cssDecl(attribute(child, "style"), "stop-opacity", ""); a != "" {
			alpha = gradientNumber(a, alpha)
		}
		c.A = uint8(math.Round(float64(c.A) * math.Max(0, math.Min(1, alpha))))
		if len(stops) > 0 && offset < stops[len(stops)-1].Offset {
			offset = stops[len(stops)-1].Offset
		}
		stops = append(stops, paint.GradientStop{Offset: offset, Color: c})
	}
	if len(stops) == 0 {
		return nil, false, nil
	}
	source := &paint.PaintSource{Gradient: true, Radial: base.LocalName() == "radialGradient", Stops: stops, Transform: paint.Identity}
	if attrs["spreadMethod"] == "reflect" {
		source.Spread = paint.Reflect
	} else if attrs["spreadMethod"] == "repeat" {
		source.Spread = paint.Repeat
	}
	units := attrs["gradientUnits"]
	if units == "" {
		units = "objectBoundingBox"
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
	if units != "userSpaceOnUse" {
		// The object box is applied by cachedGradient so stop parsing is shared
		// across every shape that references this gradient.
	}
	return source, true, nil
}

func cachedGradient(value string, defs map[string]*dom.Node, path *paint.Path, vp Viewport, maxDepth int, cache map[string]*paint.PaintSource) (*paint.PaintSource, bool, error) {
	id := gradientRef(value)
	if id == "" {
		return nil, false, nil
	}
	key := id
	if source, ok := cache[key]; ok {
		return gradientForPath(source, id, defs, path, maxDepth), true, nil
	}
	source, ok, err := resolveGradient(value, defs, path, vp, maxDepth)
	if err != nil {
		return nil, false, err
	}
	if ok {
		cache[key] = source
		source = gradientForPath(source, id, defs, path, maxDepth)
	}
	return source, ok, nil
}

func gradientForPath(source *paint.PaintSource, id string, defs map[string]*dom.Node, path *paint.Path, maxDepth int) *paint.PaintSource {
	units := ""
	seen := make(map[string]bool)
	for depth := 0; depth < maxDepth && id != "" && !seen[id]; depth++ {
		seen[id] = true
		node := defs[id]
		if node == nil {
			break
		}
		if v := attribute(node, "gradientUnits"); v != "" {
			units = v
			break
		}
		href := attribute(node, "href")
		if href == "" {
			href = attribute(node, "xlink:href")
		}
		if len(href) < 2 || href[0] != '#' {
			break
		}
		id = href[1:]
	}
	if units == "userSpaceOnUse" {
		return source
	}
	box := pathBounds(path)
	result := *source
	result.Transform = Mul(paint.Affine{A: box[2] - box[0], D: box[3] - box[1], E: box[0], F: box[1]}, source.Transform)
	return &result
}

func gradientOpacity(source *paint.PaintSource, opacity float64) *paint.PaintSource {
	copySource := *source
	copySource.Stops = append([]paint.GradientStop(nil), source.Stops...)
	for i := range copySource.Stops {
		copySource.Stops[i].Color.A = uint8(math.Round(float64(copySource.Stops[i].Color.A) * opacity))
	}
	return &copySource
}

func hasElement(node *dom.Node, name string) bool {
	for n := node.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == dom.ElementNode && n.LocalName() == name {
			return true
		}
	}
	return false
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
