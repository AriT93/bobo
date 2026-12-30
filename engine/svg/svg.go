// Package svg converts SVG geometry attributes in a DOM subtree to paint paths.
package svg

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

// ErrInvalid reports malformed SVG geometry or transforms.
var ErrInvalid = errors.New("svg: invalid geometry")

// ErrLimit reports a configured complexity limit being exceeded.
var ErrLimit = errors.New("svg: complexity limit exceeded")

// Shape is one geometry path together with its transform and fill rule.
type Shape struct {
	Path      *paint.Path
	Transform paint.Affine
	Rule      paint.FillRule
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
		return nil, ErrInvalid
	}
	lim = normalizedLimits(lim)
	var out []Shape
	points := 0
	var walk func(*dom.Node, paint.Affine, int, Viewport) error
	walk = func(node *dom.Node, parentTransform paint.Affine, depth int, viewport Viewport) error {
		if depth > lim.MaxDepth {
			return ErrLimit
		}
		if node == nil || node.Type != dom.ElementNode {
			return nil
		}
		name := node.LocalName()
		if name != "svg" && name != "g" && name != "rect" && name != "circle" && name != "ellipse" && name != "line" && name != "polyline" && name != "polygon" && name != "path" {
			return nil
		}
		transform := parentTransform
		if transformText, ok := node.GetAttribute("transform"); ok {
			localTransform, err := ParseTransform(transformText)
			if err != nil {
				return err
			}
			transform = Mul(transform, localTransform)
		}
		if name == "svg" {
			transform, viewport = svgViewport(node, transform, viewport)
		}
		if name != "svg" && name != "g" {
			path, err := geometry(node, viewport, lim.MaxPoints-points)
			if err != nil {
				return err
			}
			if path != nil {
				points += geometryCost(node)
				if points > lim.MaxPoints {
					return ErrLimit
				}
				rule := paint.NonZero
				if fillRule, ok := node.GetAttribute("fill-rule"); ok && strings.TrimSpace(fillRule) == "evenodd" {
					rule = paint.EvenOdd
				}
				out = append(out, Shape{path, transform, rule})
				if len(out) > lim.MaxShapes {
					return ErrLimit
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == dom.ElementNode {
				if err := walk(child, transform, depth+1, viewport); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, paint.Identity, 0, vp); err != nil {
		return nil, err
	}
	return out, nil
}
func geometryCost(node *dom.Node) int {
	switch node.LocalName() {
	case "rect":
		return 8
	case "circle", "ellipse":
		return 9
	case "line":
		return 2
	case "polyline", "polygon":
		return len(numbers(attribute(node, "points"))) / 2
	case "path":
		return len(attribute(node, "d")) / 2
	}
	return 0
}

func attribute(node *dom.Node, name string) string {
	value, _ := node.GetAttribute(name)
	return value
}
func length(s string, base float64) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	unit := ""
	for _, u := range []string{"px", "pt", "pc", "mm", "cm", "in", "em", "ex", "%"} {
		if strings.HasSuffix(s, u) {
			unit = u
			s = strings.TrimSpace(strings.TrimSuffix(s, u))
			break
		}
	}
	x, e := strconv.ParseFloat(s, 64)
	if e != nil || math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, ErrInvalid
	}
	switch unit {
	case "%":
		x = x * base / 100
	case "in":
		x *= 96
	case "cm":
		x *= 96 / 2.54
	case "mm":
		x *= 96 / 25.4
	case "pt":
		x *= 4.0 / 3
	case "pc":
		x *= 16
	case "em":
		x *= 16
	case "ex":
		x *= 8
	}
	return x, nil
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
		values := numbers(viewBox)
		if len(values) == 4 && values[2] > 0 && values[3] > 0 {
			scaleX, scaleY := w/values[2], h/values[3]
			preserve := strings.TrimSpace(attribute(node, "preserveAspectRatio"))
			if !strings.Contains(preserve, "none") {
				// SVG's default meet behavior centers unused viewport space.
				scale := math.Min(scaleX, scaleY)
				if strings.Contains(preserve, "slice") {
					scale = math.Max(scaleX, scaleY)
				}
				scaleX, scaleY = scale, scale
				deltaX, deltaY := w-values[2]*scale, h-values[3]*scale
				if strings.Contains(preserve, "xMin") {
					deltaX = 0
				} else if strings.Contains(preserve, "xMid") {
					deltaX /= 2
				}
				if strings.Contains(preserve, "YMin") {
					deltaY = 0
				} else if strings.Contains(preserve, "YMid") {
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
		radiusX, _ := getLength(node, "rx", viewport.Width)
		radiusY, _ := getLength(node, "ry", viewport.Height)
		if attribute(node, "rx") == "" {
			radiusX = radiusY
		}
		if attribute(node, "ry") == "" {
			radiusY = radiusX
		}
		radiusX = math.Min(math.Abs(radiusX), width/2)
		radiusY = math.Min(math.Abs(radiusY), height/2)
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
		endX, _ := getLength(node, "x2", viewport.Width)
		endY, _ := getLength(node, "y2", viewport.Height)
		err = path.MoveTo(x, y)
		if err == nil {
			err = path.LineTo(endX, endY)
		}
	case "polyline", "polygon":
		coordinates := numbers(attribute(node, "points"))
		if len(coordinates) < 4 || len(coordinates)%2 != 0 {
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
		return parsePath(attribute(node, "d"), maxPoints)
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
	return paint.Affine{A: float64(a.A*b.A) + float64(a.C*b.B), B: float64(a.B*b.A) + float64(a.D*b.B), C: float64(a.A*b.C) + float64(a.C*b.D), D: float64(a.B*b.C) + float64(a.D*b.D), E: float64(a.A*b.E) + float64(a.C*b.F) + a.E, F: float64(a.B*b.E) + float64(a.D*b.F) + a.F}
}

// ParseTransform parses the SVG transform list in its written order.
func ParseTransform(text string) (paint.Affine, error) {
	if len(text) > maxAttributeBytes {
		return paint.Identity, ErrLimit
	}
	transform := paint.Identity
	for offset := 0; offset < len(text); {
		for offset < len(text) && (unicode.IsSpace(rune(text[offset])) || text[offset] == ',') {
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
		for offset < len(text) && unicode.IsSpace(rune(text[offset])) {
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
		values := numbers(text[offset : offset+closeOffset])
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
	for offset := 0; offset < len(text); {
		for offset < len(text) && (unicode.IsSpace(rune(text[offset])) || text[offset] == ',') {
			offset++
		}
		if offset == len(text) {
			break
		}
		start := offset
		if text[offset] == '+' || text[offset] == '-' {
			offset++
		}
		hasDigits := false
		for offset < len(text) && isDigit(text[offset]) {
			offset++
			hasDigits = true
		}
		if offset < len(text) && text[offset] == '.' {
			offset++
			for offset < len(text) && isDigit(text[offset]) {
				offset++
				hasDigits = true
			}
		}
		if !hasDigits {
			return nil
		}
		if offset < len(text) && (text[offset] == 'e' || text[offset] == 'E') {
			offset++
			if offset < len(text) && (text[offset] == '+' || text[offset] == '-') {
				offset++
			}
			exponentStart := offset
			for offset < len(text) && isDigit(text[offset]) {
				offset++
			}
			if exponentStart == offset {
				return nil
			}
		}
		value, err := strconv.ParseFloat(text[start:offset], 64)
		if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
			return nil
		}
		out = append(out, value)
	}
	return out
}
