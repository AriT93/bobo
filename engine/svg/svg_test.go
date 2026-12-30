package svg

import (
	"testing"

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
func TestShapes(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
	}{{"rect", map[string]string{"width": "10", "height": "5", "rx": "1"}}, {"circle", map[string]string{"r": "4"}}, {"ellipse", map[string]string{"rx": "4", "ry": "2"}}, {"line", map[string]string{"x2": "4", "y2": "5"}}, {"polyline", map[string]string{"points": "0 0 2 2"}}, {"polygon", map[string]string{"points": "0 0 2 0 1 2"}}, {"path", map[string]string{"d": "M0 0h5v5z"}}}
	for _, testCase := range cases {
		node := elem(testCase.name, testCase.attrs)
		shapes, err := Shapes(node, Viewport{100, 80}, Limits{})
		if err != nil || len(shapes) != 1 {
			t.Fatalf("%s: shapes=%d err=%v", testCase.name, len(shapes), err)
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
func FuzzPath(fuzzer *testing.F) {
	for _, seed := range []string{"M0 0L1 1", "M.5.5a2 2 0 011 1", "bad", ""} {
		fuzzer.Add(seed)
	}
	fuzzer.Fuzz(func(t *testing.T, data string) { _, _ = parsePath(data, 4096) })
}
func FuzzTransform(fuzzer *testing.F) {
	for _, seed := range []string{"translate(1,2)", "matrix(1 0 0 1 0 0)", "scale(.5)", "bad"} {
		fuzzer.Add(seed)
	}
	fuzzer.Fuzz(func(t *testing.T, data string) { _, _ = ParseTransform(data) })
}
