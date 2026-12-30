package svg

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

func elem(name string, attrs map[string]string) *dom.Node {
	node := &dom.Node{Type: dom.ElementNode, Data: name}
	for key, value := range attrs {
		_ = node.SetAttribute(key, value)
	}
	return node
}

func shapeText(shape Shape) string {
	var commands []string
	for _, command := range shape.Path.Commands() {
		switch command.Verb {
		case paint.PathMove:
			commands = append(commands, fmt.Sprintf("M %.6g %.6g", command.Points[0], command.Points[1]))
		case paint.PathLine:
			commands = append(commands, fmt.Sprintf("L %.6g %.6g", command.Points[0], command.Points[1]))
		case paint.PathQuad:
			commands = append(commands, fmt.Sprintf("Q %.6g %.6g %.6g %.6g", command.Points[0], command.Points[1], command.Points[2], command.Points[3]))
		case paint.PathCubic:
			commands = append(commands, fmt.Sprintf("C %.6g %.6g %.6g %.6g %.6g %.6g", command.Points[0], command.Points[1], command.Points[2], command.Points[3], command.Points[4], command.Points[5]))
		case paint.PathClose:
			commands = append(commands, "Z")
		}
	}
	rule := "nonzero"
	if shape.Rule == paint.EvenOdd {
		rule = "evenodd"
	}
	transform := shape.Transform
	return fmt.Sprintf("%s | %.6g %.6g %.6g %.6g %.6g %.6g | %s", strings.Join(commands, " "), transform.A, transform.B, transform.C, transform.D, transform.E, transform.F, rule)
}
func TestShapes(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		want  string
	}{
		{"rect", map[string]string{"width": "10", "height": "5"}, "M 0 0 L 10 0 L 10 5 L 0 5 Z | 1 0 0 1 0 0 | nonzero"},
		{"circle", map[string]string{"r": "4"}, "M 4 0 C 4 2.20914 2.20914 4 0 4 C -2.20914 4 -4 2.20914 -4 0 C -4 -2.20914 -2.20914 -4 0 -4 C 2.20914 -4 4 -2.20914 4 0 Z | 1 0 0 1 0 0 | nonzero"},
		{"ellipse", map[string]string{"rx": "4", "ry": "2"}, "M 4 0 C 4 1.10457 2.20914 2 0 2 C -2.20914 2 -4 1.10457 -4 0 C -4 -1.10457 -2.20914 -2 0 -2 C 2.20914 -2 4 -1.10457 4 0 Z | 1 0 0 1 0 0 | nonzero"},
		{"line", map[string]string{"x1": "1", "y1": "2", "x2": "4", "y2": "5"}, "M 1 2 L 4 5 | 1 0 0 1 0 0 | nonzero"},
		{"polyline", map[string]string{"points": "0 0 2 2"}, "M 0 0 L 2 2 | 1 0 0 1 0 0 | nonzero"},
		{"polygon", map[string]string{"points": "0 0 2 0 1 2"}, "M 0 0 L 2 0 L 1 2 Z | 1 0 0 1 0 0 | nonzero"},
		{"path", map[string]string{"d": "M0 0h5v5z"}, "M 0 0 L 5 0 L 5 5 Z | 1 0 0 1 0 0 | nonzero"},
	}
	for _, testCase := range cases {
		node := elem(testCase.name, testCase.attrs)
		shapes, err := Shapes(node, Viewport{100, 80}, Limits{})
		if err != nil || len(shapes) != 1 {
			t.Fatalf("%s: shapes=%d err=%v", testCase.name, len(shapes), err)
		}
		if got := shapeText(shapes[0]); got != testCase.want {
			t.Fatalf("%s: got %q want %q", testCase.name, got, testCase.want)
		}
	}
}
func TestPathPrefixAndTransform(t *testing.T) {
	path, err := parsePath("M0 0 L2 2 BAD", 100)
	if err != nil || path == nil {
		t.Fatal(err)
	}
	transform, err := ParseTransform("translate(2 3) rotate(90)")
	if err != nil || transform.E != 2 || transform.F != 3 {
		t.Fatalf("%+v %v", transform, err)
	}
}

func TestPathCompactArcFlagsAndRelativeLines(t *testing.T) {
	path, err := parsePath("M10 10h5v5a2 2 0 0110 0", 64)
	if err != nil || path == nil {
		t.Fatalf("compact arc path: path=%v err=%v", path, err)
	}
}

func TestPathCommandsAndPrefixRules(t *testing.T) {
	cases := []struct {
		name      string
		data      string
		wantVerbs []paint.PathVerb
	}{
		{"absolute", "M0 0L1 1H2V3C4 5 6 7 8 9S10 11 12 13Q14 15 16 17T18 19A2 2 0 0 1 20 21Z", []paint.PathVerb{paint.PathMove, paint.PathLine, paint.PathLine, paint.PathLine, paint.PathCubic, paint.PathCubic, paint.PathQuad, paint.PathQuad, paint.PathCubic, paint.PathClose}},
		{"relative", "m1 2l3 4h5v6c1 2 3 4 5 6s7 8 9 10q1 2 3 4t5 6a2 2 0 01 7 8z", []paint.PathVerb{paint.PathMove, paint.PathLine, paint.PathLine, paint.PathLine, paint.PathCubic, paint.PathCubic, paint.PathQuad, paint.PathQuad, paint.PathCubic, paint.PathCubic, paint.PathClose}},
		{"implicit lines after move", "M1 2 3 4 5 6", []paint.PathVerb{paint.PathMove, paint.PathLine, paint.PathLine}},
		{"compact numbers", "M1.5.5-3 4", []paint.PathVerb{paint.PathMove, paint.PathLine}},
		{"arc zero radius", "M0 0A0 3 0 0 1 10 0", []paint.PathVerb{paint.PathMove, paint.PathLine}},
		{"arc corrected radii", "M0 0A1 1 0 0 1 100 0", []paint.PathVerb{paint.PathMove, paint.PathCubic, paint.PathCubic}},
		{"error keeps prefix", "M0 0L1 1L2 nope 3", []paint.PathVerb{paint.PathMove, paint.PathLine}},
		{"non move first command", "L1 1", nil},
		{"close then relative", "M2 3L4 5Zl1 2", []paint.PathVerb{paint.PathMove, paint.PathLine, paint.PathClose, paint.PathLine}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			path, err := parsePath(testCase.data, 256)
			if err != nil {
				t.Fatal(err)
			}
			commands := path.Commands()
			if len(commands) != len(testCase.wantVerbs) {
				t.Fatalf("%s: %d commands, want %d", shapeText(Shape{Path: path, Transform: paint.Identity}), len(commands), len(testCase.wantVerbs))
			}
			for index, want := range testCase.wantVerbs {
				if commands[index].Verb != want {
					t.Fatalf("command %d has verb %v, want %v", index, commands[index].Verb, want)
				}
			}
		})
	}
	closed, _ := parsePath("M2 3L4 5Zl1 2", 64)
	lastCommand := closed.Commands()[3]
	if lastCommand.Points[0] != 3 || lastCommand.Points[1] != 5 {
		t.Fatalf("relative command after Z started at (%v,%v), want (3,5)", lastCommand.Points[0], lastCommand.Points[1])
	}
}

func TestSmoothControlRules(t *testing.T) {
	path, err := parsePath("M0 0L10 0S20 10 30 0Q40 10 50 0T70 0L80 0T90 0", 64)
	if err != nil {
		t.Fatal(err)
	}
	commands := path.Commands()
	if commands[2].Points[0] != 10 || commands[2].Points[1] != 0 {
		t.Fatalf("S after line reflected an unrelated control point: %+v", commands[2])
	}
	if commands[4].Points[0] != 60 || commands[4].Points[1] != -10 {
		t.Fatalf("T after Q did not reflect the quadratic control: %+v", commands[4])
	}
	if commands[6].Points[0] != 80 || commands[6].Points[1] != 0 {
		t.Fatalf("T after line reflected an unrelated control point: %+v", commands[6])
	}
}

func TestArcCircleMatchesCircleWithinTwoLevels(t *testing.T) {
	circle := elem("circle", map[string]string{"cx": "20", "cy": "20", "r": "10"})
	arcs := elem("path", map[string]string{"d": "M30 20A10 10 0 0 1 10 20A10 10 0 0 1 30 20Z"})
	circleShapes, err := Shapes(circle, Viewport{40, 40}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	arcShapes, err := Shapes(arcs, Viewport{40, 40}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	circleSurface, _ := paint.NewSurface(40, 40, paint.Limits{})
	arcSurface, _ := paint.NewSurface(40, 40, paint.Limits{})
	color := color.NRGBA{R: 255, A: 255}
	if err := circleSurface.Fill(context.Background(), circleShapes[0].Path, color, circleShapes[0].Rule, circleShapes[0].Transform); err != nil {
		t.Fatal(err)
	}
	if err := arcSurface.Fill(context.Background(), arcShapes[0].Path, color, arcShapes[0].Rule, arcShapes[0].Transform); err != nil {
		t.Fatal(err)
	}
	for index, channel := range circleSurface.Pixels() {
		if difference := math.Abs(float64(channel) - float64(arcSurface.Pixels()[index])); difference > 2 {
			t.Fatalf("pixel channel %d differs by %v", index, difference)
		}
	}
}

func TestViewBoxAlignment(t *testing.T) {
	node := elem("svg", map[string]string{
		"width":               "200",
		"height":              "100",
		"viewBox":             "0 0 100 100",
		"preserveAspectRatio": "xMaxYMin meet",
	})
	transform, viewport := svgViewport(node, paint.Identity, Viewport{200, 100})
	if transform.E != 100 || transform.F != 0 || viewport.Width != 100 {
		t.Fatalf("transform=%+v viewport=%+v", transform, viewport)
	}
}

func TestGradientResolutionTable(t *testing.T) {
	for _, tc := range []struct {
		name     string
		gradient *dom.Node
		want     color.RGBA
		bad      bool
	}{
		{"linear object box", elem("linearGradient", map[string]string{"id": "g", "x1": "0%", "x2": "100%"}), color.RGBA{159, 159, 159, 255}, false},
		{"radial pad", elem("radialGradient", map[string]string{"id": "g", "cx": "50%", "cy": "50%", "r": "50%"}), color.RGBA{143, 143, 143, 255}, false},
		{"cyclic href", elem("linearGradient", map[string]string{"id": "g", "href": "#loop"}), color.RGBA{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := elem("svg", nil)
			defs := elem("defs", nil)
			if tc.bad {
				_ = tc.gradient.SetAttribute("href", "#g")
			} else {
				_ = tc.gradient.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "black"}))
				_ = tc.gradient.AppendChild(elem("stop", map[string]string{"offset": "1", "stop-color": "white"}))
			}
			_ = defs.AppendChild(tc.gradient)
			_ = root.AppendChild(defs)
			_ = root.AppendChild(elem("rect", map[string]string{"width": "4", "height": "2", "fill": "url(#g)"}))
			shapes, err := Shapes(root, Viewport{4, 2}, Limits{})
			if tc.bad {
				if err != nil || len(shapes) != 1 || shapes[0].Fill.Source != nil {
					t.Fatalf("broken gradient reference shapes=%d err=%v", len(shapes), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(shapes) != 1 || shapes[0].Fill.Source == nil {
				t.Fatalf("gradient missing: %+v", shapes)
			}
			s, _ := paint.NewSurface(4, 2, paint.Limits{})
			if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
				t.Fatal(err)
			}
			if got := pixelAt(s, 2, 0); got != tc.want {
				t.Fatalf("pixel=%v want=%v", got, tc.want)
			}
		})
	}
}

func pixelAt(s *paint.Surface, x, y int) color.RGBA {
	i := (y*s.Width() + x) * 4
	p := s.Pixels()
	return color.RGBA{p[i], p[i+1], p[i+2], p[i+3]}
}

func TestUseSymbolExpansionTable(t *testing.T) {
	for _, tc := range []struct {
		name         string
		root         *dom.Node
		count        int
		wantE, wantA float64
		wantErr      error
	}{
		{"use translation", func() *dom.Node {
			r := elem("svg", nil)
			d := elem("defs", nil)
			_ = d.AppendChild(elem("rect", map[string]string{"id": "box", "width": "2", "height": "2"}))
			_ = r.AppendChild(d)
			_ = r.AppendChild(elem("use", map[string]string{"href": "#box", "x": "3"}))
			return r
		}(), 1, 3, 1, nil},
		{"symbol viewBox", func() *dom.Node {
			r := elem("svg", nil)
			d := elem("defs", nil)
			s := elem("symbol", map[string]string{"id": "icon", "viewBox": "0 0 10 10"})
			_ = s.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10"}))
			_ = d.AppendChild(s)
			_ = r.AppendChild(d)
			_ = r.AppendChild(elem("use", map[string]string{"href": "#icon", "width": "20", "height": "20"}))
			return r
		}(), 1, 0, 2, nil},
		{"use cycle", func() *dom.Node {
			r := elem("svg", nil)
			d := elem("defs", nil)
			_ = d.AppendChild(elem("use", map[string]string{"id": "a", "href": "#b"}))
			_ = d.AppendChild(elem("use", map[string]string{"id": "b", "href": "#a"}))
			_ = r.AppendChild(d)
			_ = r.AppendChild(elem("use", map[string]string{"href": "#a"}))
			return r
		}(), 0, 0, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shapes, err := Shapes(tc.root, Viewport{20, 20}, Limits{})
			if tc.wantErr != nil {
				if err != tc.wantErr {
					t.Fatalf("err=%v want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || len(shapes) != tc.count {
				t.Fatalf("shapes=%d err=%v", len(shapes), err)
			}
			if len(shapes) == 0 {
				return
			}
			if shapes[0].Transform.E != tc.wantE || shapes[0].Transform.A != tc.wantA {
				t.Fatalf("transform=%+v", shapes[0].Transform)
			}
		})
	}
}

func TestClipPathUnitsAndNestedReferences(t *testing.T) {
	for _, tc := range []struct {
		name, units    string
		width          float64
		nested         bool
		wantRightAlpha uint8
	}{
		{"user space", "userSpaceOnUse", 5, false, 0},
		{"object bounding box", "objectBoundingBox", .5, false, 0},
		{"nested intersection", "userSpaceOnUse", 8, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := elem("svg", nil)
			defs := elem("defs", nil)
			clip := elem("clipPath", map[string]string{"id": "c", "clipPathUnits": tc.units})
			clipWidth := strconv.FormatFloat(tc.width, 'f', -1, 64)
			if tc.units == "objectBoundingBox" {
				_ = clip.AppendChild(elem("rect", map[string]string{"width": clipWidth, "height": "1"}))
			} else {
				_ = clip.AppendChild(elem("rect", map[string]string{"width": clipWidth, "height": "10"}))
			}
			if tc.nested {
				inner := elem("clipPath", map[string]string{"id": "inner", "clipPathUnits": "userSpaceOnUse"})
				_ = inner.AppendChild(elem("rect", map[string]string{"width": "5", "height": "10"}))
				_ = clip.SetAttribute("clip-path", "url(#inner)")
				_ = defs.AppendChild(inner)
			}
			_ = defs.AppendChild(clip)
			_ = root.AppendChild(defs)
			_ = root.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "red", "clip-path": "url(#c)"}))
			shapes, err := Shapes(root, Viewport{10, 10}, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			s, _ := paint.NewSurface(10, 10, paint.Limits{})
			if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
				t.Fatal(err)
			}
			if got := pixelAt(s, 7, 5).A; got != tc.wantRightAlpha {
				t.Fatalf("right alpha=%d want=%d", got, tc.wantRightAlpha)
			}
			if got := pixelAt(s, 2, 5).A; got == 0 {
				t.Fatal("clip removed its interior")
			}
		})
	}
}

func TestClipPathTransformAndGroupObjectBox(t *testing.T) {
	root := elem("svg", nil)
	defs := elem("defs", nil)
	user := elem("clipPath", map[string]string{"id": "u", "clipPathUnits": "userSpaceOnUse"})
	_ = user.AppendChild(elem("rect", map[string]string{"width": "5", "height": "10"}))
	box := elem("clipPath", map[string]string{"id": "b", "clipPathUnits": "objectBoundingBox"})
	_ = box.AppendChild(elem("rect", map[string]string{"width": ".5", "height": "1"}))
	_ = defs.AppendChild(user)
	_ = defs.AppendChild(box)
	_ = root.AppendChild(defs)
	g := elem("g", map[string]string{"transform": "translate(2 0)", "clip-path": "url(#u)"})
	_ = g.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "red"}))
	_ = root.AppendChild(g)
	shapes, err := Shapes(root, Viewport{12, 10}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := paint.NewSurface(12, 10, paint.Limits{})
	if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if pixelAt(s, 1, 5).A != 0 || pixelAt(s, 3, 5).A == 0 || pixelAt(s, 8, 5).A != 0 {
		t.Fatalf("clip transform pixels: x1=%d x3=%d x8=%d", pixelAt(s, 1, 5).A, pixelAt(s, 3, 5).A, pixelAt(s, 8, 5).A)
	}

	root = elem("svg", nil)
	defs = elem("defs", nil)
	_ = defs.AppendChild(box)
	_ = root.AppendChild(defs)
	g = elem("g", map[string]string{"clip-path": "url(#b)"})
	_ = g.AppendChild(elem("rect", map[string]string{"x": "2", "width": "2", "height": "2", "fill": "red"}))
	_ = g.AppendChild(elem("rect", map[string]string{"x": "6", "width": "2", "height": "2", "fill": "red"}))
	_ = root.AppendChild(g)
	shapes, err = Shapes(root, Viewport{10, 4}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	s, _ = paint.NewSurface(10, 4, paint.Limits{})
	if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if pixelAt(s, 2, 1).A == 0 || pixelAt(s, 6, 1).A != 0 {
		t.Fatalf("group object box used per-shape bounds: x2=%d x6=%d", pixelAt(s, 2, 1).A, pixelAt(s, 6, 1).A)
	}
}

func TestBrokenReferenceCyclesDoNotAbortPicture(t *testing.T) {
	root := elem("svg", nil)
	defs := elem("defs", nil)
	_ = defs.AppendChild(elem("linearGradient", map[string]string{"id": "a", "href": "#a"}))
	_ = defs.AppendChild(elem("clipPath", map[string]string{"id": "c", "clip-path": "url(#c)"}))
	_ = defs.AppendChild(elem("use", map[string]string{"id": "u", "href": "#u"}))
	_ = root.AppendChild(defs)
	_ = root.AppendChild(elem("rect", map[string]string{"width": "2", "height": "2", "fill": "url(#a)"}))
	_ = root.AppendChild(elem("rect", map[string]string{"x": "2", "width": "2", "height": "2", "fill": "red", "clip-path": "url(#c)"}))
	_ = root.AppendChild(elem("use", map[string]string{"href": "#u"}))
	_ = root.AppendChild(elem("rect", map[string]string{"x": "4", "width": "2", "height": "2", "fill": "green"}))
	shapes, err := Shapes(root, Viewport{6, 2}, Limits{})
	if err != nil {
		t.Fatalf("broken reference stopped picture: %v", err)
	}
	s, _ := paint.NewSurface(6, 2, paint.Limits{})
	if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if pixelAt(s, 4, 0).G == 0 {
		t.Fatal("picture after broken references was not drawn")
	}
}

func TestGradientOpacityAndQuotedReferenceFallback(t *testing.T) {
	root := elem("svg", nil)
	defs := elem("defs", nil)
	gradient := elem("linearGradient", map[string]string{"id": "g", "x2": "100%"})
	_ = gradient.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "red"}))
	_ = gradient.AppendChild(elem("stop", map[string]string{"offset": "1", "stop-color": "blue"}))
	_ = defs.AppendChild(gradient)
	_ = root.AppendChild(defs)
	_ = root.AppendChild(elem("rect", map[string]string{"width": "4", "height": "2", "fill": "url(\"#g\")", "fill-opacity": ".5"}))
	_ = root.AppendChild(elem("rect", map[string]string{"x": "4", "width": "2", "height": "2", "fill": "url('#missing') green"}))
	shapes, err := Shapes(root, Viewport{6, 2}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := paint.NewSurface(6, 2, paint.Limits{})
	if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixelAt(s, 2, 0).A; got < 127 || got > 128 {
		t.Fatalf("gradient fill-opacity alpha=%d", got)
	}
	if got := pixelAt(s, 4, 0); got != (color.RGBA{0, 128, 0, 255}) {
		t.Fatalf("fallback pixel=%v", got)
	}
}

func TestPathBoundsUseCurveExtrema(t *testing.T) {
	p := paint.NewPath(8)
	_ = p.MoveTo(10, 10)
	_ = p.QuadTo(0, 0, 10, 0)
	if box := pathBounds(p); box != ([4]float64{5, 0, 10, 10}) {
		t.Fatalf("quad bounds=%v", box)
	}
	p = paint.NewPath(8)
	_ = p.MoveTo(0, 0)
	_ = p.CubicTo(0, 10, 10, 10, 10, 0)
	if box := pathBounds(p); box != ([4]float64{0, 0, 10, 7.5}) {
		t.Fatalf("cubic bounds=%v", box)
	}
}

func TestClipChildrenAreLocalAndVisibilityAware(t *testing.T) {
	root := elem("svg", nil)
	defs := elem("defs", nil)
	inner := elem("clipPath", map[string]string{"id": "inner"})
	_ = inner.AppendChild(elem("rect", map[string]string{"width": "2", "height": "2"}))
	_ = defs.AppendChild(inner)
	clip := elem("clipPath", map[string]string{"id": "outer"})
	_ = clip.AppendChild(elem("rect", map[string]string{"width": "2", "height": "2", "clip-path": "url(#inner)"}))
	_ = clip.AppendChild(elem("rect", map[string]string{"x": "4", "width": "2", "height": "2"}))
	_ = clip.AppendChild(elem("rect", map[string]string{"x": "8", "width": "2", "height": "2", "display": "none"}))
	_ = defs.AppendChild(clip)
	_ = root.AppendChild(defs)
	_ = root.AppendChild(elem("rect", map[string]string{"width": "10", "height": "2", "fill": "red", "clip-path": "url(#outer)"}))
	shapes, err := Shapes(root, Viewport{10, 2}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := paint.NewSurface(10, 2, paint.Limits{})
	if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if pixelAt(s, 1, 0).A == 0 || pixelAt(s, 4, 0).A == 0 || pixelAt(s, 8, 0).A != 0 {
		t.Fatalf("clip children did not stay local/skip hidden: %d %d %d", pixelAt(s, 1, 0).A, pixelAt(s, 4, 0).A, pixelAt(s, 8, 0).A)
	}
}

func TestViewBoxPreserveAspectRatioAllAlignments(t *testing.T) {
	alignments := []struct {
		name       string
		alignX     string
		alignY     string
		wantMeetX  float64
		wantMeetY  float64
		wantSliceX float64
		wantSliceY float64
	}{
		{"xMinYMin", "xMin", "YMin", 0, 0, 0, 0},
		{"xMinYMid", "xMin", "YMid", 0, 0, 0, -50},
		{"xMinYMax", "xMin", "YMax", 0, 0, 0, -100},
		{"xMidYMin", "xMid", "YMin", 50, 0, 0, 0},
		{"xMidYMid", "xMid", "YMid", 50, 0, 0, -50},
		{"xMidYMax", "xMid", "YMax", 50, 0, 0, -100},
		{"xMaxYMin", "xMax", "YMin", 100, 0, 0, 0},
		{"xMaxYMid", "xMax", "YMid", 100, 0, 0, -50},
		{"xMaxYMax", "xMax", "YMax", 100, 0, 0, -100},
	}
	for _, alignment := range alignments {
		for _, mode := range []struct {
			name string
			word string
			x, y float64
		}{{"meet", "meet", alignment.wantMeetX, alignment.wantMeetY}, {"slice", "slice", alignment.wantSliceX, alignment.wantSliceY}} {
			t.Run(alignment.name+"/"+mode.name, func(t *testing.T) {
				node := elem("svg", map[string]string{
					"width": "200", "height": "100", "viewBox": "0 0 100 100",
					"preserveAspectRatio": alignment.alignX + alignment.alignY + " " + mode.word,
				})
				transform, _ := svgViewport(node, paint.Identity, Viewport{200, 100})
				if transform.E != mode.x || transform.F != mode.y {
					t.Fatalf("got offsets (%v,%v), want (%v,%v)", transform.E, transform.F, mode.x, mode.y)
				}
			})
		}
	}
	for _, preserve := range []string{"", "not-a-value"} {
		node := elem("svg", map[string]string{"width": "200", "height": "100", "viewBox": "0 0 100 100"})
		if preserve != "" {
			_ = node.SetAttribute("preserveAspectRatio", preserve)
		}
		transform, _ := svgViewport(node, paint.Identity, Viewport{200, 100})
		if transform.E != 50 || transform.F != 0 {
			t.Fatalf("preserve %q got default offsets (%v,%v)", preserve, transform.E, transform.F)
		}
	}
	node := elem("svg", map[string]string{"width": "200", "height": "100", "viewBox": "0 0 100 100", "preserveAspectRatio": "none"})
	transform, _ := svgViewport(node, paint.Identity, Viewport{200, 100})
	if transform.A != 2 || transform.D != 1 {
		t.Fatalf("none got scales (%v,%v)", transform.A, transform.D)
	}
}

func TestLineUsesFirstPointAttributes(t *testing.T) {
	line := elem("line", map[string]string{"x1": "11", "y1": "13", "x2": "17", "y2": "19"})
	shapes, err := Shapes(line, Viewport{100, 100}, Limits{})
	if err != nil || len(shapes) != 1 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
	if got := shapeText(shapes[0]); got != "M 11 13 L 17 19 | 1 0 0 1 0 0 | nonzero" {
		t.Fatalf("line: %s", got)
	}
}

func TestInvalidAttributesDoNotStopPicture(t *testing.T) {
	root := elem("svg", map[string]string{"width": "not-a-length", "height": "bad"})
	_ = root.SetAttribute("transform", "rotate(nope)")
	child := elem("rect", map[string]string{"width": "100%", "height": "100%", "rx": "-4", "ry": "2"})
	_ = root.AppendChild(child)
	shapes, err := Shapes(root, Viewport{80, 60}, Limits{})
	if err != nil || len(shapes) != 1 {
		t.Fatalf("invalid attributes stopped picture: shapes=%d err=%v", len(shapes), err)
	}
	if shapes[0].Transform != paint.Identity {
		t.Fatalf("invalid transform was not ignored: %+v", shapes[0].Transform)
	}
	withNegativeRadius := elem("rect", map[string]string{"width": "10", "height": "6", "rx": "-3", "ry": "2"})
	withMissingRadius := elem("rect", map[string]string{"width": "10", "height": "6", "ry": "2"})
	negativeShapes, _ := Shapes(withNegativeRadius, Viewport{100, 100}, Limits{})
	missingShapes, _ := Shapes(withMissingRadius, Viewport{100, 100}, Limits{})
	if shapeText(negativeShapes[0]) != shapeText(missingShapes[0]) {
		t.Fatalf("negative rx was not treated as missing: %s / %s", shapeText(negativeShapes[0]), shapeText(missingShapes[0]))
	}
}

func TestOnlyComplexityLimitStopsPicture(t *testing.T) {
	root := elem("svg", nil)
	_ = root.AppendChild(elem("path", map[string]string{"d": "M0 0L1 1"}))
	_ = root.AppendChild(elem("path", map[string]string{"d": "M2 2L3 3"}))
	if _, err := Shapes(root, Viewport{100, 100}, Limits{MaxPoints: 2}); err != ErrLimit {
		t.Fatalf("got %v, want ErrLimit", err)
	}
	invalidRoot := &dom.Node{Type: dom.TextNode, Data: "ignored"}
	if shapes, err := Shapes(invalidRoot, Viewport{100, 100}, Limits{}); err != nil || len(shapes) != 0 {
		t.Fatalf("invalid root stopped picture: shapes=%d err=%v", len(shapes), err)
	}
}

func TestPointListKeepsPairsBeforeFirstError(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		input      string
		wantPoints int
	}{{"polyline", "0 0 10 0 5 nope 6 6", 2}, {"polygon", "0 0 10 0 5 5 7", 3}} {
		shape := elem(testCase.name, map[string]string{"points": testCase.input})
		shapes, err := Shapes(shape, Viewport{100, 100}, Limits{})
		if err != nil || len(shapes) != 1 {
			t.Fatalf("points %q: shapes=%d err=%v", testCase.input, len(shapes), err)
		}
		if got := shapes[0].Path.PointCount(); got != testCase.wantPoints {
			t.Fatalf("points %q: got %d path points, want %d", testCase.input, got, testCase.wantPoints)
		}
	}
}

func TestContainerTraversalAndExcludedDefinitions(t *testing.T) {
	root := elem("svg", nil)
	anchor := elem("a", nil)
	_ = anchor.AppendChild(elem("circle", map[string]string{"r": "2"}))
	_ = root.AppendChild(anchor)
	switchNode := elem("switch", nil)
	_ = switchNode.AppendChild(elem("g", map[string]string{"requiredExtensions": "unsupported"}))
	_ = switchNode.AppendChild(elem("g", map[string]string{"systemLanguage": "en"}))
	_ = switchNode.AppendChild(elem("rect", map[string]string{"width": "3", "height": "4"}))
	_ = root.AppendChild(switchNode)
	for _, excluded := range []string{"defs", "symbol", "clipPath", "mask", "marker", "pattern"} {
		wrapper := elem(excluded, nil)
		_ = wrapper.AppendChild(elem("circle", map[string]string{"r": "5"}))
		_ = root.AppendChild(wrapper)
	}
	shapes, err := Shapes(root, Viewport{100, 100}, Limits{})
	if err != nil || len(shapes) != 2 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
}
func FuzzPath(fuzzer *testing.F) {
	for _, seed := range []string{"M0 0L1 1", "M.5.5a2 2 0 011 1", "bad", ""} {
		fuzzer.Add(seed)
	}
	fuzzer.Fuzz(func(t *testing.T, data string) {
		path, _ := parsePath(data, 4096)
		if path.PointCount() > 4096 {
			t.Fatalf("path has %d points", path.PointCount())
		}
		for _, command := range path.Commands() {
			for _, coordinate := range command.Points {
				if math.IsNaN(coordinate) || math.IsInf(coordinate, 0) || math.Abs(coordinate) > 1_000_000 {
					t.Fatalf("invalid path coordinate %v", coordinate)
				}
			}
		}
	})
}
func FuzzTransform(fuzzer *testing.F) {
	for _, seed := range []string{"translate(1,2)", "matrix(1 0 0 1 0 0)", "scale(.5)", "bad"} {
		fuzzer.Add(seed)
	}
	fuzzer.Fuzz(func(t *testing.T, data string) {
		transform, err := ParseTransform(data)
		if err == nil && !finiteAffine(transform) {
			t.Fatalf("invalid transform: %+v", transform)
		}
	})
}

func FuzzSVGReferences(fuzzer *testing.F) {
	fuzzer.Add([]byte{0, 1, 2, 3})
	fuzzer.Add([]byte{255, 255, 0, 1, 2, 3, 4, 5})
	fuzzer.Fuzz(func(t *testing.T, data []byte) {
		root := elem("svg", nil)
		defs := elem("defs", nil)
		count := len(data)
		if count > 16 {
			count = 16
		}
		for i := 0; i < count; i++ {
			id := fmt.Sprintf("n%d", i)
			next := fmt.Sprintf("n%d", int(data[i])%(count+1))
			kind := data[i] % 4
			node := elem("linearGradient", map[string]string{"id": id, "href": "#" + next})
			switch kind {
			case 1:
				node = elem("radialGradient", map[string]string{"id": id, "href": "#" + next, "fx": "25%", "fy": "75%", "fr": "5%"})
				_ = node.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "red"}))
			case 2:
				node = elem("symbol", map[string]string{"id": id, "viewBox": "0 0 10 10"})
				_ = node.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "url(#" + next + ")"}))
			case 3:
				node = elem("clipPath", map[string]string{"id": id, "clip-path": "url(#" + next + ")"})
				_ = node.AppendChild(elem("rect", map[string]string{"width": "8", "height": "8", "clip-path": "url(#" + next + ")"}))
			default:
				_ = node.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "red"}))
				_ = node.AppendChild(elem("stop", map[string]string{"offset": "1", "stop-color": "blue"}))
			}
			_ = defs.AppendChild(node)
		}
		focal := elem("radialGradient", map[string]string{"id": "fixedFocal", "cx": "50%", "fx": "20%", "fy": "40%", "r": "50%"})
		_ = focal.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "red"}))
		_ = focal.AppendChild(elem("stop", map[string]string{"offset": "1", "stop-color": "blue"}))
		_ = defs.AppendChild(focal)
		inner := elem("clipPath", map[string]string{"id": "fixedInner"})
		_ = inner.AppendChild(elem("rect", map[string]string{"width": "6", "height": "6"}))
		_ = defs.AppendChild(inner)
		outer := elem("clipPath", map[string]string{"id": "fixedOuter"})
		_ = outer.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "clip-path": "url(#fixedInner)"}))
		_ = defs.AppendChild(outer)
		_ = root.AppendChild(defs)
		_ = root.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "url(#fixedFocal)", "clip-path": "url(#fixedOuter)", "opacity": "0.4"}))
		if count > 0 {
			_ = root.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "url(#n0) red", "clip-path": "url(#n1)", "opacity": "0.4"}))
			_ = root.AppendChild(elem("use", map[string]string{"href": "#n2", "width": "10", "height": "10"}))
		}
		shapes, err := Shapes(root, Viewport{10, 10}, Limits{MaxDepth: 16, MaxShapes: 32, MaxPoints: 128})
		if err == nil {
			surface, createErr := paint.NewSurface(10, 10, paint.Limits{MaxPoints: 128, MaxWork: 100_000, MaxMaskBytes: 4096})
			if createErr == nil {
				_ = Draw(context.Background(), surface, shapes, paint.Identity)
			}
		}
	})
}

func TestHostileClipReferenceBudgets(t *testing.T) {
	t.Run("branching references", func(t *testing.T) {
		root, defs := elem("svg", nil), elem("defs", nil)
		for level := 0; level < 8; level++ {
			clip := elem("clipPath", map[string]string{"id": fmt.Sprintf("c%d", level)})
			for child := 0; child < 10; child++ {
				attrs := map[string]string{"width": "10", "height": "10"}
				if level < 7 {
					attrs["clip-path"] = fmt.Sprintf("url(#c%d)", level+1)
				}
				_ = clip.AppendChild(elem("rect", attrs))
			}
			_ = defs.AppendChild(clip)
		}
		_ = root.AppendChild(defs)
		_ = root.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "clip-path": "url(#c0)"}))
		started := time.Now()
		_, err := Shapes(root, Viewport{10, 10}, Limits{MaxShapes: 8, MaxPoints: 65536})
		if err != ErrLimit {
			t.Fatalf("err=%v, want complexity limit", err)
		}
		if elapsed := time.Since(started); elapsed >= 100*time.Millisecond {
			t.Fatalf("branching clip references took %s", elapsed)
		}
	})
	t.Run("many large clip references", func(t *testing.T) {
		root, defs := elem("svg", nil), elem("defs", nil)
		var path strings.Builder
		path.WriteString("M0 0")
		for i := 1; i < 16000; i++ {
			fmt.Fprintf(&path, " L%d %d", i%10, (i/10)%10)
		}
		clip := elem("clipPath", map[string]string{"id": "large"})
		_ = clip.AppendChild(elem("path", map[string]string{"d": path.String()}))
		_ = defs.AppendChild(clip)
		_ = root.AppendChild(defs)
		for i := 0; i < 4096; i++ {
			_ = root.AppendChild(elem("rect", map[string]string{"x": strconv.Itoa(i % 10), "width": "1", "height": "1", "clip-path": "url(#large)"}))
		}
		started := time.Now()
		_, err := Shapes(root, Viewport{10, 10}, Limits{MaxShapes: 4096, MaxPoints: 65536})
		if err != ErrLimit {
			t.Fatalf("err=%v, want complexity limit", err)
		}
		if elapsed := time.Since(started); elapsed >= 100*time.Millisecond {
			t.Fatalf("large clip references took %s", elapsed)
		}
	})
}

func TestUseSVGViewportUsesUseDimensions(t *testing.T) {
	root, defs := elem("svg", nil), elem("defs", nil)
	nested := elem("svg", map[string]string{"id": "nested", "viewBox": "0 0 10 5"})
	_ = nested.AppendChild(elem("rect", map[string]string{"width": "10", "height": "5"}))
	_ = defs.AppendChild(nested)
	_ = root.AppendChild(defs)
	_ = root.AppendChild(elem("use", map[string]string{"href": "#nested", "width": "20", "height": "10"}))
	shapes, err := Shapes(root, Viewport{40, 40}, Limits{})
	if err != nil || len(shapes) != 1 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
	if shapes[0].Transform.A != 2 || shapes[0].Transform.D != 2 {
		t.Fatalf("transform=%+v", shapes[0].Transform)
	}
}

func TestClipPathAllowsDirectShapeUse(t *testing.T) {
	root, defs := elem("svg", nil), elem("defs", nil)
	_ = defs.AppendChild(elem("rect", map[string]string{"id": "clip-shape", "width": "2", "height": "2"}))
	clip := elem("clipPath", map[string]string{"id": "c"})
	_ = clip.AppendChild(elem("use", map[string]string{"href": "#clip-shape", "x": "1"}))
	_ = defs.AppendChild(clip)
	_ = root.AppendChild(defs)
	_ = root.AppendChild(elem("rect", map[string]string{"width": "4", "height": "2", "clip-path": "url(#c)"}))
	shapes, err := Shapes(root, Viewport{4, 2}, Limits{})
	if err != nil || len(shapes) != 1 || len(shapes[0].Clips) != 1 || len(shapes[0].Clips[0].Shapes) != 1 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
	if bounds := pathBounds(shapes[0].Clips[0].Shapes[0].Path); bounds[0] != 0 || shapes[0].Clips[0].Shapes[0].Transform.E != 1 {
		t.Fatalf("bounds=%v transform=%+v", bounds, shapes[0].Clips[0].Shapes[0].Transform)
	}
}

func TestHostileGradientStopSampling(t *testing.T) {
	root, defs := elem("svg", nil), elem("defs", nil)
	gradient := elem("linearGradient", map[string]string{"id": "g"})
	for i := 0; i < 4096; i++ {
		_ = gradient.AppendChild(elem("stop", map[string]string{"offset": strconv.FormatFloat(float64(i)/4095, 'f', 6, 64), "stop-color": "#386ca0"}))
	}
	_ = defs.AppendChild(gradient)
	_ = root.AppendChild(defs)
	for i := 0; i < 32; i++ {
		_ = root.AppendChild(elem("rect", map[string]string{"x": strconv.Itoa(i), "width": "16", "height": "512", "fill": "url(#g)"}))
	}
	started := time.Now()
	shapes, err := Shapes(root, Viewport{512, 512}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	surface, err := paint.NewSurface(512, 512, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), surface, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed >= 100*time.Millisecond {
		t.Fatalf("4096-stop gradient took %s", elapsed)
	}
}
