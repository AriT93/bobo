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
	ref := strings.TrimSpace(value[4:end])
	if len(ref) < 2 || ref[0] != '#' {
		return ""
	}
	return ref[1:]
}

func gradientChainLimited(id string, defs map[string]*dom.Node, maxDepth int) bool {
	seen := make(map[string]bool, maxDepth)
	for depth := 0; depth < maxDepth; depth++ {
		if seen[id] {
			return true
		}
		seen[id] = true
		node := defs[id]
		if node == nil {
			return false
		}
		href := attribute(node, "href")
		if href == "" {
			href = attribute(node, "xlink:href")
		}
		if href == "" {
			return false
		}
		if len(href) < 2 || href[0] != '#' {
			return false
		}
		id = href[1:]
	}
	return true
}

func resolveGradient(value string, defs map[string]*dom.Node, path *paint.Path, vp Viewport, maxDepth int) (*paint.PaintSource, bool) {
	id := gradientRef(value)
	if id == "" {
		return nil, false
	}
	chain := make([]*dom.Node, 0, maxDepth)
	seen := make(map[string]bool)
	for len(chain) < maxDepth {
		if seen[id] {
			return nil, false
		}
		seen[id] = true
		node := defs[id]
		if node == nil || (node.LocalName() != "linearGradient" && node.LocalName() != "radialGradient") {
			return nil, false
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
			return nil, false
		}
		id = href[1:]
	}
	if len(chain) == maxDepth && (attribute(chain[len(chain)-1], "href") != "" || attribute(chain[len(chain)-1], "xlink:href") != "") {
		return nil, false
	}
	base := chain[0]
	attrs := map[string]string{}
	for i := len(chain) - 1; i >= 0; i-- {
		for _, name := range []string{"gradientUnits", "gradientTransform", "spreadMethod", "x1", "y1", "x2", "y2", "cx", "cy", "r"} {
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
		return nil, false
	}
	stops := make([]paint.GradientStop, 0, 8)
	for child := stopsNode.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != dom.ElementNode || child.LocalName() != "stop" {
			continue
		}
		if len(stops) >= 4096 {
			return nil, false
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
		return nil, false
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
		box := pathBounds(path)
		source.Transform = Mul(paint.Affine{A: box[2] - box[0], D: box[3] - box[1], E: box[0], F: box[1]}, source.Transform)
	}
	return source, true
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
		return gradientNumber(text, 0)
	}
	n, err := length(text, basis)
	if err != nil {
		return 0
	}
	return n
}

func pathBounds(path *paint.Path) [4]float64 {
	var box [4]float64
	first := true
	for _, c := range path.Commands() {
		n := 3
		if c.Verb == paint.PathMove || c.Verb == paint.PathLine {
			n = 1
		}
		if c.Verb == paint.PathClose {
			continue
		}
		for i := 0; i < n; i++ {
			x, y := c.Points[i*2], c.Points[i*2+1]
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
	}
	return box
}
