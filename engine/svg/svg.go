// Package svg converts SVG geometry attributes in a DOM subtree to paint paths.
package svg

import (
	"errors"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

// ErrInvalid reports malformed SVG geometry or transforms.
var ErrInvalid = errors.New("svg: invalid geometry")

// ErrLimit reports a configured complexity limit being exceeded.
var ErrLimit = errors.New("svg: complexity limit exceeded")

// Shape is one geometry path together with its transform and fill rule.
type Shape struct {
	Path             *paint.Path
	Transform        paint.Affine
	Rule             paint.FillRule
	Fill, Stroke     Paint
	StrokeStyle      paint.StrokeStyle
	Visible          bool
	NoFill           bool
	NonScalingStroke bool
	Clips            []*ClipPath
}

// ClipShape is one transformed member of an SVG clip region.
type ClipShape struct {
	Path      *paint.Path
	Transform paint.Affine
	Rule      paint.FillRule
	Nested    []ClipPath
}

// ClipPath is a union of shapes intersected with its nested clip regions.
type ClipPath struct {
	Shapes    []ClipShape
	Nested    []ClipPath
	Transform paint.Affine
}

type clipReference struct {
	ID        string
	Transform paint.Affine
	Bounds    [4]float64
	HasBounds bool
	Resolved  *ClipPath
}

// Paint holds a solid SVG paint or none.
type Paint struct {
	Color  color.NRGBA
	None   bool
	Source *paint.PaintSource
}

// Limits bounds geometry points, nested elements, and emitted shapes.
type Limits struct{ MaxPoints, MaxDepth, MaxShapes int }

// Viewport provides the containing SVG viewport dimensions in CSS pixels.
type Viewport struct{ Width, Height float64 }

const maxAttributeBytes = 1 << 20

func normalizedLimits(value Limits) Limits {
	if value.MaxPoints <= 0 {
		value.MaxPoints = 16384
	}
	if value.MaxDepth <= 0 {
		value.MaxDepth = 64
	}
	if value.MaxShapes <= 0 {
		value.MaxShapes = 4096
	}
	return value
}

// Shapes walks an SVG element, interpreting geometry attributes only.
func Shapes(root *dom.Node, vp Viewport, lim Limits) ([]Shape, error) {
	if root == nil || root.Type != dom.ElementNode {
		return nil, nil
	}
	lim = normalizedLimits(lim)
	defs := make(map[string]*dom.Node)
	defCount := 0
	var collect func(*dom.Node, int) error
	collect = func(node *dom.Node, depth int) error {
		if depth > lim.MaxDepth {
			return ErrLimit
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != dom.ElementNode {
				continue
			}
			defCount++
			if defCount > lim.MaxShapes*16 {
				return ErrLimit
			}
			if id := attribute(child, "id"); id != "" {
				if _, exists := defs[id]; !exists {
					defs[id] = child
				}
			}
			if err := collect(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := collect(root, 0); err != nil {
		return nil, err
	}
	var out []Shape
	points := 0
	visited := 0
	clipBudget := lim.MaxPoints
	boundsBudget := lim.MaxShapes * 16
	gradientCache := newGradientCache()
	activeUse := make(map[string]bool)
	var walk func(*dom.Node, paint.Affine, int, Viewport, svgStyle, int, []clipReference) error
	walk = func(node *dom.Node, parentTransform paint.Affine, depth int, viewport Viewport, inherited svgStyle, useDepth int, inheritedClips []clipReference) error {
		if depth > lim.MaxDepth {
			return ErrLimit
		}
		if node == nil || node.Type != dom.ElementNode {
			return nil
		}
		visited++
		if visited > lim.MaxShapes*16 {
			return ErrLimit
		}
		name := node.LocalName()
		if name != "svg" && name != "g" && name != "a" && name != "switch" && name != "use" && name != "rect" && name != "circle" && name != "ellipse" && name != "line" && name != "polyline" && name != "polygon" && name != "path" {
			return nil
		}
		style := resolveStyle(node, inherited, viewport)
		if style.displayNone {
			return nil
		}
		transform := parentTransform
		if transformText, ok := node.GetAttribute("transform"); ok {
			localTransform, err := ParseTransform(transformText)
			if err == nil {
				transform = Mul(transform, localTransform)
			}
		}
		if name == "svg" {
			transform, viewport = svgViewport(node, transform, viewport)
		}
		clips := inheritedClips
		clipText := attribute(node, "clip-path")
		if styled := cssDecl(attribute(node, "style"), "clip-path", ""); styled != "" {
			clipText = styled
		}
		if id := gradientRef(clipText); id != "" {
			ref := clipReference{ID: id, Transform: transform}
			if name == "g" || name == "a" {
				var err error
				ref.Bounds, ref.HasBounds, err = groupBounds(node, defs, viewport, lim.MaxPoints-points, &boundsBudget)
				if err != nil {
					return err
				}
				bounds := ref.Bounds
				ref.Resolved, err = resolveClipPath(ref.ID, defs, bounds, viewport, ref.Transform, lim.MaxDepth, lim.MaxPoints-points, &clipBudget)
				if err != nil {
					return err
				}
			}
			clips = append(append([]clipReference(nil), clips...), ref)
		}
		if name == "use" {
			if useDepth >= 32 {
				return ErrLimit
			}
			ref := attribute(node, "href")
			if ref == "" {
				ref = attribute(node, "xlink:href")
			}
			if len(ref) < 2 || ref[0] != '#' {
				return nil
			}
			id := ref[1:]
			if activeUse[id] {
				return nil
			}
			target := defs[id]
			if target == nil {
				return nil
			}
			x, _ := getLength(node, "x", viewport.Width)
			y, _ := getLength(node, "y", viewport.Height)
			transform = Mul(transform, paint.Affine{A: 1, D: 1, E: x, F: y})
			activeUse[id] = true
			defer delete(activeUse, id)
			if target.LocalName() == "symbol" {
				w, _ := getLength(node, "width", viewport.Width)
				h, _ := getLength(node, "height", viewport.Height)
				if w <= 0 {
					w = viewport.Width
				}
				if h <= 0 {
					h = viewport.Height
				}
				style = resolveStyle(target, style, viewport)
				transform, viewport = svgViewport(target, transform, Viewport{w, h})
				for child := target.FirstChild; child != nil; child = child.NextSibling {
					if child.Type == dom.ElementNode {
						if err := walk(child, transform, depth+1, viewport, style, useDepth+1, clips); err != nil {
							return err
						}
					}
				}
				return nil
			}
			if target.LocalName() == "svg" {
				w, _ := getLength(node, "width", viewport.Width)
				h, _ := getLength(node, "height", viewport.Height)
				if w > 0 && h > 0 {
					viewport = Viewport{w, h}
				}
			}
			return walk(target, transform, depth+1, viewport, style, useDepth+1, clips)
		}
		if name != "svg" && name != "g" && name != "a" && name != "switch" {
			path, err := geometry(node, viewport, lim.MaxPoints-points)
			if err != nil {
				if errors.Is(err, ErrLimit) || errors.Is(err, paint.ErrLimit) {
					return ErrLimit
				}
				path = nil
			}
			if path != nil {
				points += path.PointCount()
				if points > lim.MaxPoints {
					return ErrLimit
				}
				fill := style.fill
				source, ok, err := cachedGradient(style.fillText, defs, path, viewport, lim.MaxDepth, gradientCache)
				if err != nil {
					return err
				}
				if ok {
					fill.Source = source
					fill.None = false
					fill.Source = gradientOpacity(source, style.fillOpacity*style.opacity)
				}
				stroke := style.stroke
				source, ok, err = cachedGradient(style.strokeText, defs, path, viewport, lim.MaxDepth, gradientCache)
				if err != nil {
					return err
				}
				if ok {
					stroke.Source = source
					stroke.None = false
					stroke.Source = gradientOpacity(source, style.strokeOpacity*style.opacity)
				}
				resolvedClips := make([]*ClipPath, 0, len(clips))
				for _, ref := range clips {
					if ref.Resolved != nil {
						resolvedClips = append(resolvedClips, ref.Resolved)
						continue
					}
					bounds := ref.Bounds
					if !ref.HasBounds {
						bounds = pathBounds(path)
					}
					clip, err := resolveClipPath(ref.ID, defs, bounds, viewport, ref.Transform, lim.MaxDepth, lim.MaxPoints-points, &clipBudget)
					if err != nil {
						return err
					}
					if clip != nil {
						resolvedClips = append(resolvedClips, clip)
					}
				}
				out = append(out, Shape{Path: path, Transform: transform, Rule: style.rule, Fill: fill, Stroke: stroke, StrokeStyle: style.strokeStyle, Visible: style.visible, NoFill: name == "line", NonScalingStroke: style.nonScaling, Clips: resolvedClips})
				if len(out) > lim.MaxShapes {
					return ErrLimit
				}
			}
		}
		if name == "switch" {
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type != dom.ElementNode || switchChildFails(child) {
					continue
				}
				return walk(child, transform, depth+1, viewport, style, useDepth, clips)
			}
			return nil
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == dom.ElementNode {
				if err := walk(child, transform, depth+1, viewport, style, useDepth, clips); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, paint.Identity, 0, vp, defaultStyle(), 0, nil); err != nil {
		return nil, err
	}
	return out, nil
}

// switchChildFails treats each unsupported nonempty requirement as a failure.
func switchChildFails(node *dom.Node) bool {
	return trimSVGSpace(attribute(node, "requiredExtensions")) != "" || trimSVGSpace(attribute(node, "systemLanguage")) != ""
}

func attribute(node *dom.Node, name string) string {
	value, _ := node.GetAttribute(name)
	return value
}

// groupBounds measures the contents of a group. A use can name a group with
// more of them, and clipped groups can be nested, so all calls for a drawing
// share one budget of elements and points.
func groupBounds(node *dom.Node, defs map[string]*dom.Node, viewport Viewport, maxPoints int, budget *int) ([4]float64, bool, error) {
	var box [4]float64
	found := false
	count := 0
	active := make(map[*dom.Node]bool)
	var visit func(*dom.Node, paint.Affine, Viewport, svgStyle, int)
	visit = func(child *dom.Node, tr paint.Affine, vp Viewport, inherited svgStyle, depth int) {
		if child == nil || child.Type != dom.ElementNode || depth > 64 || count >= maxPoints || active[child] || *budget < 0 {
			return
		}
		*budget--
		active[child] = true
		defer delete(active, child)
		style := resolveStyle(child, inherited, vp)
		if style.displayNone {
			return
		}
		local := tr
		if text := attribute(child, "transform"); text != "" {
			if a, err := ParseTransform(text); err == nil {
				local = Mul(local, a)
			}
		}
		name := child.LocalName()
		if name == "use" {
			ref := attribute(child, "href")
			if ref == "" {
				ref = attribute(child, "xlink:href")
			}
			if len(ref) < 2 || ref[0] != '#' {
				return
			}
			target := defs[ref[1:]]
			x, _ := getLength(child, "x", vp.Width)
			y, _ := getLength(child, "y", vp.Height)
			local = Mul(local, paint.Affine{A: 1, D: 1, E: x, F: y})
			if target != nil {
				visit(target, local, vp, style, depth+1)
			}
			return
		}
		if name == "svg" {
			local, vp = svgViewport(child, local, vp)
		}
		switch name {
		case "rect", "circle", "ellipse", "line", "polyline", "polygon", "path":
			path, err := geometry(child, vp, maxPoints-count)
			if err == nil && path != nil {
				count += path.PointCount()
				*budget -= path.PointCount()
				if count <= maxPoints {
					p, err := transformPath(path, local)
					if err == nil {
						b := pathBounds(p)
						if !found {
							box = b
							found = true
						} else {
							box = [4]float64{math.Min(box[0], b[0]), math.Min(box[1], b[1]), math.Max(box[2], b[2]), math.Max(box[3], b[3])}
						}
					}
				}
			}
		case "g", "a", "svg", "symbol", "switch":
			for c := child.FirstChild; c != nil; c = c.NextSibling {
				visit(c, local, vp, style, depth+1)
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		visit(child, paint.Identity, viewport, defaultStyle(), 0)
	}
	if *budget < 0 {
		return box, found, ErrLimit
	}
	return box, found, nil
}

func length(text string, base float64) (float64, error) {
	text = trimSVGSpace(text)
	if text == "" {
		return 0, nil
	}
	unit := ""
	for _, candidate := range []string{"px", "pt", "pc", "mm", "cm", "in", "em", "ex", "%"} {
		if strings.HasSuffix(text, candidate) {
			unit = candidate
			text = trimSVGSpace(strings.TrimSuffix(text, candidate))
			break
		}
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, ErrInvalid
	}
	switch unit {
	case "%":
		value = value * base / 100
	case "in":
		value *= 96
	case "cm":
		value *= 96 / 2.54
	case "mm":
		value *= 96 / 25.4
	case "pt":
		value *= 4.0 / 3
	case "pc":
		value *= 16
	case "em":
		value *= 16
	case "ex":
		value *= 8
	}
	return value, nil
}
func getLength(node *dom.Node, name string, basis float64) (float64, error) {
	return length(attribute(node, name), basis)
}

// svgViewport applies the nested viewport translation and viewBox mapping.
func svgViewport(node *dom.Node, transform paint.Affine, viewport Viewport) (paint.Affine, Viewport) {
	x, _ := getLength(node, "x", viewport.Width)
	y, _ := getLength(node, "y", viewport.Height)
	w, _ := getLength(node, "width", viewport.Width)
	h, _ := getLength(node, "height", viewport.Height)
	if w <= 0 {
		w = viewport.Width
	}
	if h <= 0 {
		h = viewport.Height
	}
	transform = Mul(transform, paint.Affine{A: 1, D: 1, E: x, F: y})
	if viewBox := attribute(node, "viewBox"); viewBox != "" {
		values, valid := strictNumbers(viewBox)
		if valid && len(values) == 4 && values[2] > 0 && values[3] > 0 {
			scaleX, scaleY := w/values[2], h/values[3]
			alignment, meetOrSlice := preserveAspectRatio(attribute(node, "preserveAspectRatio"))
			if alignment != "none" {
				// SVG's default meet behavior centers unused viewport space.
				scale := math.Min(scaleX, scaleY)
				if meetOrSlice == "slice" {
					scale = math.Max(scaleX, scaleY)
				}
				scaleX, scaleY = scale, scale
				deltaX, deltaY := w-values[2]*scale, h-values[3]*scale
				if strings.HasPrefix(alignment, "xMin") {
					deltaX = 0
				} else if strings.HasPrefix(alignment, "xMid") {
					deltaX /= 2
				}
				if strings.HasSuffix(alignment, "YMin") {
					deltaY = 0
				} else if strings.HasSuffix(alignment, "YMid") {
					deltaY /= 2
				}
				transform = Mul(transform, paint.Affine{A: scaleX, D: scaleY, E: deltaX - values[0]*scaleX, F: deltaY - values[1]*scaleY})
			} else {
				transform = Mul(transform, paint.Affine{A: scaleX, D: scaleY, E: -values[0] * scaleX, F: -values[1] * scaleY})
			}
			return transform, Viewport{values[2], values[3]}
		}
	}
	return transform, Viewport{w, h}
}

// preserveAspectRatio validates the two SVG words and applies the spec default
// whenever alignment or meet/slice is missing or unknown.
func preserveAspectRatio(value string) (string, string) {
	words := strings.FieldsFunc(value, func(char rune) bool {
		return char < 128 && isSVGSpace(byte(char))
	})
	if len(words) > 0 && words[0] == "defer" {
		words = words[1:]
	}
	alignment := "xMidYMid"
	if len(words) > 0 {
		switch words[0] {
		case "none", "xMinYMin", "xMidYMin", "xMaxYMin", "xMinYMid", "xMidYMid", "xMaxYMid", "xMinYMax", "xMidYMax", "xMaxYMax":
			alignment = words[0]
		default:
			return alignment, "meet"
		}
	}
	meetOrSlice := "meet"
	if len(words) > 1 && (words[1] == "meet" || words[1] == "slice") {
		meetOrSlice = words[1]
	}
	return alignment, meetOrSlice
}

// geometry creates the paint path for one supported SVG shape element.
func geometry(node *dom.Node, viewport Viewport, maxPoints int) (*paint.Path, error) {
	path := paint.NewPath(maxPoints)
	name := node.LocalName()
	x, _ := getLength(node, "x", viewport.Width)
	y, _ := getLength(node, "y", viewport.Height)
	width, _ := getLength(node, "width", viewport.Width)
	height, _ := getLength(node, "height", viewport.Height)
	var err error
	switch name {
	case "rect":
		if width <= 0 || height <= 0 {
			return nil, nil
		}
		radiusX, errX := getLength(node, "rx", viewport.Width)
		radiusY, errY := getLength(node, "ry", viewport.Height)
		_, hasRadiusX := node.GetAttribute("rx")
		_, hasRadiusY := node.GetAttribute("ry")
		radiusXValid := hasRadiusX && errX == nil && radiusX >= 0
		radiusYValid := hasRadiusY && errY == nil && radiusY >= 0
		if !radiusXValid {
			radiusX = radiusY
		}
		if !radiusYValid {
			radiusY = radiusX
		}
		if !radiusXValid && !radiusYValid {
			radiusX, radiusY = 0, 0
		}
		radiusX = math.Min(radiusX, width/2)
		radiusY = math.Min(radiusY, height/2)
		if radiusX == 0 || radiusY == 0 {
			err = path.MoveTo(x, y)
			if err == nil {
				err = path.LineTo(x+width, y)
			}
			if err == nil {
				err = path.LineTo(x+width, y+height)
			}
			if err == nil {
				err = path.LineTo(x, y+height)
			}
			if err == nil {
				err = path.Close()
			}
		} else {
			err = roundedRect(path, x, y, width, height, radiusX, radiusY)
		}
	case "circle", "ellipse":
		centerX, _ := getLength(node, "cx", viewport.Width)
		centerY, _ := getLength(node, "cy", viewport.Height)
		radiusX, radiusY := 0.0, 0.0
		if name == "circle" {
			// SVG percentages for r use the normalized viewport diagonal.
			diagonal := math.Hypot(viewport.Width, viewport.Height) / math.Sqrt2
			radiusX, _ = getLength(node, "r", diagonal)
			radiusY = radiusX
		} else {
			radiusX, _ = getLength(node, "rx", viewport.Width)
			radiusY, _ = getLength(node, "ry", viewport.Height)
		}
		if radiusX <= 0 || radiusY <= 0 {
			return nil, nil
		}
		err = ellipse(path, centerX, centerY, radiusX, radiusY)
	case "line":
		startX, _ := getLength(node, "x1", viewport.Width)
		startY, _ := getLength(node, "y1", viewport.Height)
		endX, _ := getLength(node, "x2", viewport.Width)
		endY, _ := getLength(node, "y2", viewport.Height)
		err = path.MoveTo(startX, startY)
		if err == nil {
			err = path.LineTo(endX, endY)
		}
	case "polyline", "polygon":
		coordinates := numbers(attribute(node, "points"))
		coordinates = coordinates[:len(coordinates)-len(coordinates)%2]
		if len(coordinates) < 4 {
			return nil, nil
		}
		err = path.MoveTo(coordinates[0], coordinates[1])
		for index := 2; err == nil && index < len(coordinates); index += 2 {
			err = path.LineTo(coordinates[index], coordinates[index+1])
		}
		if err == nil && name == "polygon" {
			err = path.Close()
		}
	case "path":
		parsed, parseErr := parsePath(attribute(node, "d"), maxPoints)
		if parseErr != nil {
			return nil, parseErr
		}
		if parsed.PointCount() == 0 {
			return nil, nil
		}
		return parsed, nil
	}
	if err != nil {
		return nil, err
	}
	return path, nil
}

const kappa = 0.5522847498307936

func ellipse(path *paint.Path, centerX, centerY, radiusX, radiusY float64) error {
	if err := path.MoveTo(centerX+radiusX, centerY); err != nil {
		return err
	}
	curves := [][6]float64{
		{centerX + radiusX, centerY + kappa*radiusY, centerX + kappa*radiusX, centerY + radiusY, centerX, centerY + radiusY},
		{centerX - kappa*radiusX, centerY + radiusY, centerX - radiusX, centerY + kappa*radiusY, centerX - radiusX, centerY},
		{centerX - radiusX, centerY - kappa*radiusY, centerX - kappa*radiusX, centerY - radiusY, centerX, centerY - radiusY},
		{centerX + kappa*radiusX, centerY - radiusY, centerX + radiusX, centerY - kappa*radiusY, centerX + radiusX, centerY},
	}
	for _, curve := range curves {
		if err := path.CubicTo(curve[0], curve[1], curve[2], curve[3], curve[4], curve[5]); err != nil {
			return err
		}
	}
	return path.Close()
}

// roundedRect uses the standard cubic approximation for quarter-circle corners.
func roundedRect(path *paint.Path, x, y, width, height, radiusX, radiusY float64) error {
	if err := path.MoveTo(x+radiusX, y); err != nil {
		return err
	}
	if err := path.LineTo(x+width-radiusX, y); err != nil {
		return err
	}
	if err := path.CubicTo(x+width-radiusX+kappa*radiusX, y, x+width, y+radiusY-kappa*radiusY, x+width, y+radiusY); err != nil {
		return err
	}
	if err := path.LineTo(x+width, y+height-radiusY); err != nil {
		return err
	}
	if err := path.CubicTo(x+width, y+height-radiusY+kappa*radiusY, x+width-radiusX+kappa*radiusX, y+height, x+width-radiusX, y+height); err != nil {
		return err
	}
	if err := path.LineTo(x+radiusX, y+height); err != nil {
		return err
	}
	if err := path.CubicTo(x+radiusX-kappa*radiusX, y+height, x, y+height-radiusY+kappa*radiusY, x, y+height-radiusY); err != nil {
		return err
	}
	if err := path.LineTo(x, y+radiusY); err != nil {
		return err
	}
	if err := path.CubicTo(x, y+radiusY-kappa*radiusY, x+radiusX-kappa*radiusX, y, x+radiusX, y); err != nil {
		return err
	}
	return path.Close()
}

// Mul composes transforms: Mul(a,b) applies b, then a.
// Each product is rounded before summing to keep results stable across CPUs.
func Mul(a, b paint.Affine) paint.Affine {
	return paint.Affine{
		A: float64(a.A*b.A) + float64(a.C*b.B),
		B: float64(a.B*b.A) + float64(a.D*b.B),
		C: float64(a.A*b.C) + float64(a.C*b.D),
		D: float64(a.B*b.C) + float64(a.D*b.D),
		E: float64(a.A*b.E) + float64(a.C*b.F) + a.E,
		F: float64(a.B*b.E) + float64(a.D*b.F) + a.F,
	}
}

// ParseTransform parses the SVG transform list in its written order.
func ParseTransform(text string) (paint.Affine, error) {
	if len(text) > maxAttributeBytes {
		return paint.Identity, ErrLimit
	}
	transform := paint.Identity
	for offset := 0; offset < len(text); {
		for offset < len(text) && (isSVGSpace(text[offset]) || text[offset] == ',') {
			offset++
		}
		if offset == len(text) {
			break
		}
		nameEnd := offset
		for nameEnd < len(text) && isLetter(text[nameEnd]) {
			nameEnd++
		}
		if nameEnd == offset {
			return transform, ErrInvalid
		}
		name := text[offset:nameEnd]
		offset = nameEnd
		for offset < len(text) && isSVGSpace(text[offset]) {
			offset++
		}
		if offset >= len(text) || text[offset] != '(' {
			return transform, ErrInvalid
		}
		offset++
		closeOffset := strings.IndexByte(text[offset:], ')')
		if closeOffset < 0 {
			return transform, ErrInvalid
		}
		values, valid := strictNumbers(text[offset : offset+closeOffset])
		if !valid {
			return transform, ErrInvalid
		}
		offset += closeOffset + 1
		var operation paint.Affine
		switch name {
		case "matrix":
			if len(values) != 6 {
				return transform, ErrInvalid
			}
			operation = paint.Affine{A: values[0], B: values[1], C: values[2], D: values[3], E: values[4], F: values[5]}
		case "translate":
			if len(values) < 1 || len(values) > 2 {
				return transform, ErrInvalid
			}
			operation = paint.Affine{A: 1, D: 1, E: values[0]}
			if len(values) == 2 {
				operation.F = values[1]
			}
		case "scale":
			if len(values) < 1 || len(values) > 2 {
				return transform, ErrInvalid
			}
			operation = paint.Affine{A: values[0], D: values[0]}
			if len(values) == 2 {
				operation.D = values[1]
			}
		case "rotate":
			if len(values) != 1 && len(values) != 3 {
				return transform, ErrInvalid
			}
			angle := values[0] * math.Pi / 180
			cosine, sine := math.Cos(angle), math.Sin(angle)
			operation = paint.Affine{A: cosine, B: sine, C: -sine, D: cosine}
			if len(values) == 3 {
				toOrigin := paint.Affine{A: 1, D: 1, E: -values[1], F: -values[2]}
				fromOrigin := paint.Affine{A: 1, D: 1, E: values[1], F: values[2]}
				operation = Mul(fromOrigin, Mul(operation, toOrigin))
			}
		case "skewX", "skewY":
			if len(values) != 1 {
				return transform, ErrInvalid
			}
			shear := math.Tan(values[0] * math.Pi / 180)
			operation = paint.Identity
			if name == "skewX" {
				operation.C = shear
			} else {
				operation.B = shear
			}
		default:
			return transform, ErrInvalid
		}
		transform = Mul(transform, operation)
		if !finiteAffine(transform) {
			return paint.Identity, ErrInvalid
		}
	}
	return transform, nil
}

func finiteAffine(transform paint.Affine) bool {
	for _, value := range []float64{transform.A, transform.B, transform.C, transform.D, transform.E, transform.F} {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1_000_000 {
			return false
		}
	}
	return true
}

// numbers parses SVG's comma and whitespace separated number grammar.
func numbers(text string) []float64 {
	if len(text) > maxAttributeBytes {
		return nil
	}
	var out []float64
	for _, token := range tokenizePath(text) {
		if token.isCmd {
			return out
		}
		out = append(out, token.number)
	}
	return out
}

func strictNumbers(text string) ([]float64, bool) {
	if len(text) > maxAttributeBytes {
		return nil, false
	}
	tokens := tokenizePath(text)
	values := make([]float64, 0, len(tokens))
	for _, token := range tokens {
		if token.isCmd {
			return nil, false
		}
		values = append(values, token.number)
	}
	return values, true
}
