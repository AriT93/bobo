package svg

import (
	"context"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

type svgStyle struct {
	fill, stroke                     Paint
	fillText, strokeText, colorText  string
	fillOpacity, strokeOpacity       float64
	opacity                          float64
	strokeStyle                      paint.StrokeStyle
	rule                             paint.FillRule
	visible, displayNone, nonScaling bool
}

func defaultStyle() svgStyle {
	return svgStyle{fillText: "black", strokeText: "none", colorText: "black", fillOpacity: 1, strokeOpacity: 1, opacity: 1, strokeStyle: paint.StrokeStyle{Width: 1, MiterLimit: 4}, visible: true}
}

func cssColor(text string) (color.NRGBA, bool) {
	p := property.Lookup("color")
	d, ok := p.Parse(syntax.ParseValues(text), property.Options{})
	if !ok || len(d) != 1 || len(d[0].Value) != 1 || d[0].Value[0].Kind != property.ColorValue {
		return color.NRGBA{}, false
	}
	c := d[0].Value[0].Color
	if c == nil {
		return color.NRGBA{}, false
	}
	r, g, b, a := c.SRGB()
	return color.NRGBA{R: uint8(math.Round(r)), G: uint8(math.Round(g)), B: uint8(math.Round(b)), A: uint8(math.Round(a * 255))}, true
}

func resolvePaint(text, current string, opacity float64) (Paint, bool) {
	text = strings.TrimSpace(text)
	if text == "none" {
		return Paint{None: true}, true
	}
	if strings.HasPrefix(text, "url(") {
		i := strings.IndexByte(text, ')')
		if i < 0 {
			return Paint{}, false
		}
		reference := strings.Trim(strings.TrimSpace(text[4:i]), "\"'")
		if !strings.HasPrefix(reference, "#") || len(reference) == 1 {
			return Paint{}, false
		}
		text = strings.TrimSpace(text[i+1:])
		if text == "" || text == "none" {
			return Paint{None: true}, true
		}
	}
	if strings.EqualFold(text, "currentColor") {
		text = current
	}
	c, ok := cssColor(text)
	if !ok {
		return Paint{}, false
	}
	c.A = uint8(math.Round(float64(c.A) * opacity))
	return Paint{Color: c}, true
}

func resolveStyle(node *dom.Node, parent svgStyle, vp Viewport) svgStyle {
	s := parent
	s.displayNone = false
	s.nonScaling = false
	for _, name := range []string{"color", "fill", "stroke", "fill-opacity", "stroke-opacity", "opacity", "fill-rule", "stroke-width", "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset", "visibility", "display", "vector-effect"} {
		value, ok := node.GetAttribute(name)
		if ok && strings.TrimSpace(value) != "inherit" {
			applyStyleProperty(&s, name, strings.TrimSpace(value), vp)
		}
	}
	applyInlineStyle(&s, attribute(node, "style"), vp)
	if styleAttribute(node, "opacity") != "" && strings.TrimSpace(styleAttribute(node, "opacity")) != "inherit" {
		s.opacity *= parent.opacity
	}
	s.fill, _ = resolvePaint(s.fillText, s.colorText, s.fillOpacity*s.opacity)
	s.stroke, _ = resolvePaint(s.strokeText, s.colorText, s.strokeOpacity*s.opacity)
	return s
}

func applyInlineStyle(style *svgStyle, source string, vp Viewport) {
	if len(source) > maxAttributeBytes {
		return
	}
	items := syntax.ParseBlockContents(source)
	for _, important := range []bool{false, true} {
		for _, item := range items {
			d := item.Decl
			if d != nil && d.Important == important && !strings.EqualFold(d.Text, "inherit") {
				applyStyleProperty(style, d.Name, d.Text, vp)
			}
		}
	}
}

func applyStyleProperty(s *svgStyle, name, value string, vp Viewport) {
	if len(value) > maxAttributeBytes {
		return
	}
	base := math.Hypot(vp.Width, vp.Height) / math.Sqrt2
	switch name {
	case "color":
		if _, ok := cssColor(value); ok {
			s.colorText = value
		}
	case "fill":
		if _, ok := resolvePaint(value, s.colorText, 1); ok {
			s.fillText = value
		}
	case "stroke":
		if _, ok := resolvePaint(value, s.colorText, 1); ok {
			s.strokeText = value
		}
	case "fill-opacity":
		if n, ok := unitOpacity(value); ok {
			s.fillOpacity = n
		}
	case "stroke-opacity":
		if n, ok := unitOpacity(value); ok {
			s.strokeOpacity = n
		}
	case "opacity":
		if n, ok := unitOpacity(value); ok {
			s.opacity = n
		}
	case "fill-rule":
		if value == "evenodd" {
			s.rule = paint.EvenOdd
		} else if value == "nonzero" {
			s.rule = paint.NonZero
		}
	case "stroke-width":
		if n, err := length(value, base); value != "" && err == nil && n >= 0 && n <= 1e6 {
			s.strokeStyle.Width = n
		}
	case "stroke-linecap":
		switch value {
		case "butt":
			s.strokeStyle.Cap = paint.ButtCap
		case "round":
			s.strokeStyle.Cap = paint.RoundCap
		case "square":
			s.strokeStyle.Cap = paint.SquareCap
		}
	case "stroke-linejoin":
		switch value {
		case "miter":
			s.strokeStyle.Join = paint.MiterJoin
		case "round":
			s.strokeStyle.Join = paint.RoundJoin
		case "bevel":
			s.strokeStyle.Join = paint.BevelJoin
		}
	case "stroke-miterlimit":
		if n, err := strconv.ParseFloat(value, 64); err == nil && n >= 1 && !math.IsInf(n, 0) {
			s.strokeStyle.MiterLimit = n
		}
	case "stroke-dasharray":
		if dashes, ok := parseDashes(value, base); ok {
			s.strokeStyle.Dashes = dashes
		}
	case "stroke-dashoffset":
		if n, err := length(value, base); value != "" && err == nil && !math.IsInf(n, 0) {
			s.strokeStyle.DashOffset = n
		}
	case "visibility":
		if value == "hidden" || value == "collapse" {
			s.visible = false
		} else if value == "visible" {
			s.visible = true
		}
	case "display":
		s.displayNone = value == "none"
	case "vector-effect":
		if value == "non-scaling-stroke" {
			s.nonScaling = true
		} else if value == "none" {
			s.nonScaling = false
		}
	}
}

func parseDashes(value string, base float64) ([]float64, bool) {
	if value == "none" {
		return nil, true
	}
	fields := strings.Fields(strings.ReplaceAll(value, ",", " "))
	if len(fields) == 0 || len(fields) > 16384 {
		return nil, false
	}
	dashes := make([]float64, 0, len(fields))
	for _, field := range fields {
		length, err := length(field, base)
		if err != nil || length < 0 || math.IsInf(length, 0) {
			return nil, false
		}
		dashes = append(dashes, length)
	}
	return dashes, true
}

func unitOpacity(v string) (float64, bool) {
	percent := strings.HasSuffix(v, "%")
	if percent {
		v = strings.TrimSpace(strings.TrimSuffix(v, "%"))
	}
	n, e := strconv.ParseFloat(v, 64)
	if e != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	if percent {
		n /= 100
	}
	return math.Max(0, math.Min(1, n)), true
}

// Draw fills and strokes shapes in document order.
func Draw(ctx context.Context, surface *paint.Surface, shapes []Shape, transform paint.Affine) error {
	var previous []*ClipPath
	var depths []int
	defer func() {
		for i := len(depths) - 1; i >= 0; i-- {
			popShapeClips(surface, depths[i])
		}
	}()
	for _, shape := range shapes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !shape.Visible || shape.Path == nil {
			continue
		}
		common := 0
		for common < len(previous) && common < len(shape.Clips) && previous[common] == shape.Clips[common] {
			common++
		}
		for i := len(depths) - 1; i >= common; i-- {
			popShapeClips(surface, depths[i])
		}
		depths = depths[:common]
		previous = shape.Clips
		for _, clip := range shape.Clips[common:] {
			pushed, err := pushClip(ctx, surface, *clip, transform)
			if err != nil {
				return err
			}
			depths = append(depths, pushed)
		}
		tr := Mul(transform, shape.Transform)
		if !shape.Fill.None && !shape.NoFill {
			var err error
			if shape.Fill.Source != nil {
				err = surface.FillSource(ctx, shape.Path, *shape.Fill.Source, shape.Rule, tr)
			} else {
				err = surface.Fill(ctx, shape.Path, shape.Fill.Color, shape.Rule, tr)
			}
			if err != nil {
				return err
			}
		}
		if !shape.Stroke.None && shape.StrokeStyle.Width > 0 {
			path := shape.Path
			strokeTr := tr
			if shape.NonScalingStroke {
				var err error
				path, err = transformPath(path, tr)
				if err != nil {
					return err
				}
				strokeTr = paint.Identity
			}
			outline, err := paint.Stroke(ctx, path, shape.StrokeStyle, strokeTr, 0)
			if err != nil {
				return err
			}
			if shape.Stroke.Source != nil {
				source := *shape.Stroke.Source
				source.Transform = Mul(tr, source.Transform)
				err = surface.FillSource(ctx, outline, source, paint.NonZero, paint.Identity)
			} else {
				err = surface.Fill(ctx, outline, shape.Stroke.Color, paint.NonZero, paint.Identity)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// pushClip pushes a clip and those on it, and returns how many.
func pushClip(ctx context.Context, surface *paint.Surface, clip ClipPath, draw paint.Affine) (int, error) {
	var err error
	if r, ok := clipRect(clip, draw); ok {
		err = surface.PushClipRect(ctx, r[0], r[1], r[2], r[3])
	} else {
		err = surface.PushClip(ctx, clipPaintShapes(clip, draw))
	}
	if err != nil {
		return 0, err
	}
	pushed := 1
	for _, nested := range clip.Nested {
		n, err := pushClip(ctx, surface, nested, draw)
		if err != nil {
			popShapeClips(surface, pushed)
			return 0, err
		}
		pushed += n
	}
	return pushed, nil
}

func clipRect(clip ClipPath, parent paint.Affine) ([4]float64, bool) {
	if len(clip.Shapes) != 1 || len(clip.Shapes[0].Nested) != 0 {
		return [4]float64{}, false
	}
	s := clip.Shapes[0]
	tr := Mul(Mul(parent, clip.Transform), s.Transform)
	if tr.B != 0 || tr.C != 0 || s.Path == nil {
		return [4]float64{}, false
	}
	c := s.Path.Commands()
	if len(c) != 5 || c[0].Verb != paint.PathMove || c[1].Verb != paint.PathLine || c[2].Verb != paint.PathLine || c[3].Verb != paint.PathLine || c[4].Verb != paint.PathClose {
		return [4]float64{}, false
	}
	x0, y0, x1, y1 := c[0].Points[0], c[0].Points[1], c[2].Points[0], c[2].Points[1]
	if c[1].Points[1] != y0 || c[1].Points[0] != x1 || c[3].Points[0] != x0 || c[3].Points[1] != y1 {
		return [4]float64{}, false
	}
	a, b := tr.A*x0+tr.E, tr.A*x1+tr.E
	d, e := tr.D*y0+tr.F, tr.D*y1+tr.F
	return [4]float64{math.Min(a, b), math.Min(d, e), math.Max(a, b), math.Max(d, e)}, true
}

func clipPaintShapes(clip ClipPath, parent paint.Affine) []paint.ClipPathShape {
	base := Mul(parent, clip.Transform)
	out := make([]paint.ClipPathShape, 0, len(clip.Shapes))
	for _, s := range clip.Shapes {
		p := paint.ClipPathShape{Path: s.Path, Rule: s.Rule, Transform: Mul(base, s.Transform)}
		for _, nested := range s.Nested {
			p.Nested = appendClip(p.Nested, nested, parent)
		}
		out = append(out, p)
	}
	return out
}

// appendClip adds a clip and those on it. They all limit the same region, so
// they go side by side: under each shape of the clip they would be copied
// again for every level.
func appendClip(out [][]paint.ClipPathShape, clip ClipPath, parent paint.Affine) [][]paint.ClipPathShape {
	out = append(out, clipPaintShapes(clip, parent))
	for _, nested := range clip.Nested {
		out = appendClip(out, nested, parent)
	}
	return out
}

func popShapeClips(surface *paint.Surface, count int) {
	for i := 0; i < count; i++ {
		_ = surface.PopClip()
	}
}

func transformPath(src *paint.Path, tr paint.Affine) (*paint.Path, error) {
	out := paint.NewPath(src.PointCount())
	for _, c := range src.Commands() {
		var xy [6]float64
		for i := 0; i < 3; i++ {
			x, y := c.Points[2*i], c.Points[2*i+1]
			xy[2*i] = float64(tr.A*x) + float64(tr.C*y) + tr.E
			xy[2*i+1] = float64(tr.B*x) + float64(tr.D*y) + tr.F
		}
		var err error
		switch c.Verb {
		case paint.PathMove:
			err = out.MoveTo(xy[0], xy[1])
		case paint.PathLine:
			err = out.LineTo(xy[0], xy[1])
		case paint.PathQuad:
			err = out.QuadTo(xy[0], xy[1], xy[2], xy[3])
		case paint.PathCubic:
			err = out.CubicTo(xy[0], xy[1], xy[2], xy[3], xy[4], xy[5])
		case paint.PathClose:
			err = out.Close()
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
