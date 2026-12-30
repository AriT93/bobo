package svg

import (
	"context"
	"fmt"
	"testing"

	"github.com/AriT93/bobo/engine/paint"
)

func styleText(shape Shape) string {
	return fmt.Sprintf("fill=%d,%d,%d,%d none=%t stroke=%d,%d,%d,%d none=%t width=%.3g cap=%d join=%d miter=%.3g dashes=%v offset=%.3g visible=%t scale=%t rule=%d",
		shape.Fill.Color.R, shape.Fill.Color.G, shape.Fill.Color.B, shape.Fill.Color.A, shape.Fill.None,
		shape.Stroke.Color.R, shape.Stroke.Color.G, shape.Stroke.Color.B, shape.Stroke.Color.A, shape.Stroke.None,
		shape.StrokeStyle.Width, shape.StrokeStyle.Cap, shape.StrokeStyle.Join, shape.StrokeStyle.MiterLimit,
		shape.StrokeStyle.Dashes, shape.StrokeStyle.DashOffset, shape.Visible, shape.NonScalingStroke, shape.Rule)
}

func TestShapeStyleText(t *testing.T) {
	root := elem("svg", map[string]string{"color": "red", "fill": "currentColor", "stroke": "#00f", "stroke-width": "10%", "stroke-linecap": "round", "stroke-linejoin": "bevel", "stroke-miterlimit": "7", "stroke-dasharray": "2,3", "stroke-dashoffset": "-1", "fill-rule": "evenodd"})
	child := elem("rect", map[string]string{"width": "10", "height": "10", "fill-opacity": "0.5", "style": "fill: lime; stroke: currentColor; stroke-opacity: .25; vector-effect: non-scaling-stroke"})
	root.AppendChild(child)
	shapes, err := Shapes(root, Viewport{100, 100}, Limits{})
	if err != nil || len(shapes) != 1 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
	want := "fill=0,255,0,128 none=false stroke=255,0,0,64 none=false width=10 cap=1 join=2 miter=7 dashes=[2 3] offset=-1 visible=true scale=true rule=1"
	if got := styleText(shapes[0]); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestInvalidInlineStyleKeepsLastValidPaint(t *testing.T) {
	rect := elem("rect", map[string]string{"width": "4", "height": "4", "fill": "blue", "style": "fill: lime; fill: nonsense; stroke: url(#missing) red"})
	shapes, err := Shapes(rect, Viewport{8, 8}, Limits{})
	if err != nil || len(shapes) != 1 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
	if fill := shapes[0].Fill; fill.None || fill.Color.G != 255 {
		t.Fatalf("fill=%+v", fill)
	}
	if stroke := shapes[0].Stroke; stroke.None || stroke.Color.R != 255 {
		t.Fatalf("stroke=%+v", stroke)
	}
}

func TestDrawLineAndVisibility(t *testing.T) {
	line := elem("line", map[string]string{"x1": "4", "y1": "8", "x2": "20", "y2": "8", "fill": "red", "stroke": "blue", "stroke-width": "4"})
	shapes, err := Shapes(line, Viewport{32, 32}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	surface, err := paint.NewSurface(32, 32, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), surface, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	blue := surface.Pixels()[(8*32+10)*4:][:4]
	if blue[0] != 0 || blue[2] != 255 || blue[3] != 255 {
		t.Fatalf("line pixel=%v", blue)
	}
	if surface.Pixels()[(12*32+10)*4+3] != 0 {
		t.Fatal("line fill leaked")
	}
	hidden := elem("rect", map[string]string{"width": "32", "height": "32", "visibility": "hidden"})
	hiddenShapes, _ := Shapes(hidden, Viewport{32, 32}, Limits{})
	if err := Draw(context.Background(), surface, hiddenShapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	if surface.Pixels()[(12*32+10)*4+3] != 0 {
		t.Fatal("hidden shape painted")
	}
}

func TestNonScalingStroke(t *testing.T) {
	for _, test := range []struct {
		name, vectorEffect string
		filledAtY          int
	}{
		{"scaled", "none", 8},
		{"non-scaling", "non-scaling-stroke", 9},
	} {
		t.Run(test.name, func(t *testing.T) {
			line := elem("line", map[string]string{"x1": "4", "y1": "5", "x2": "12", "y2": "5", "transform": "scale(2)", "stroke": "red", "stroke-width": "2", "vector-effect": test.vectorEffect})
			shapes, err := Shapes(line, Viewport{32, 32}, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			surface, _ := paint.NewSurface(32, 32, paint.Limits{})
			if err := Draw(context.Background(), surface, shapes, paint.Identity); err != nil {
				t.Fatal(err)
			}
			if alpha := surface.Pixels()[(test.filledAtY*32+16)*4+3]; alpha != 255 {
				t.Fatalf("y=%d alpha=%d", test.filledAtY, alpha)
			}
			if test.vectorEffect == "non-scaling-stroke" && surface.Pixels()[(8*32+16)*4+3] != 0 {
				t.Fatal("non-scaling stroke grew with transform")
			}
		})
	}
}

func TestInlineStyleSyntax(t *testing.T) {
	root := elem("svg", nil)
	root.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "blue", "style": "fill: lime !important; /* fill: red; */ fill: red"}))
	shapes, err := Shapes(root, Viewport{100, 100}, Limits{})
	if err != nil || len(shapes) != 1 {
		t.Fatalf("shapes=%d err=%v", len(shapes), err)
	}
	if c := shapes[0].Fill.Color; c.R != 0 || c.G != 255 || c.B != 0 {
		t.Errorf("fill %v, want lime", c)
	}
}
