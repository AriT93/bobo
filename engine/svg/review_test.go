package svg

import (
	"context"
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

func drawReview(t *testing.T, rootName string, build func(*domReview)) *paint.Surface {
	t.Helper()
	r := &domReview{root: elem(rootName, map[string]string{"width": "100", "height": "100", "viewBox": "0 0 10 10"})}
	build(r)
	shapes, err := Shapes(r.root, Viewport{100, 100}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := paint.NewSurface(100, 100, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), s, shapes, paint.Identity); err != nil {
		t.Fatal(err)
	}
	return s
}

type domReview struct{ root *dom.Node }

func (r *domReview) defs() *dom.Node { d := elem("defs", nil); _ = r.root.AppendChild(d); return d }
func (r *domReview) add(n *dom.Node) { _ = r.root.AppendChild(n) }

func TestReviewNestedClipPixels(t *testing.T) {
	s := drawReview(t, "svg", func(r *domReview) {
		d := r.defs()
		last := elem("clipPath", map[string]string{"id": "last"})
		_ = last.AppendChild(elem("rect", map[string]string{"x": "2", "width": "2", "height": "10"}))
		_ = d.AppendChild(last)
		middle := elem("clipPath", map[string]string{"id": "middle", "clip-path": "url(#last)"})
		_ = middle.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10"}))
		_ = d.AppendChild(middle)
		outer := elem("clipPath", map[string]string{"id": "outer"})
		_ = outer.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "clip-path": "url(#middle)"}))
		_ = d.AppendChild(outer)
		r.add(elem("rect", map[string]string{"width": "10", "height": "10", "clip-path": "url(#outer)", "fill": "red"}))
	})
	if pixelAt(s, 25, 50).A == 0 || pixelAt(s, 55, 50).A != 0 {
		t.Fatalf("nested clip: inside=%v outside=%v", pixelAt(s, 25, 50), pixelAt(s, 55, 50))
	}
}

func TestReviewClipPathTransformAppliedOnce(t *testing.T) {
	s := drawReview(t, "svg", func(r *domReview) {
		d := r.defs()
		inner := elem("clipPath", map[string]string{"id": "inner"})
		_ = inner.AppendChild(elem("rect", map[string]string{"x": "2", "width": "2", "height": "10"}))
		_ = d.AppendChild(inner)
		outer := elem("clipPath", map[string]string{"id": "outer", "clip-path": "url(#inner)"})
		_ = outer.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10"}))
		_ = d.AppendChild(outer)
		g := elem("g", map[string]string{"transform": "translate(1)", "clip-path": "url(#outer)"})
		_ = g.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "red"}))
		r.add(g)
	})
	if pixelAt(s, 35, 50).A == 0 || pixelAt(s, 55, 50).A != 0 {
		t.Fatalf("clip CTM twice: x35=%v x55=%v", pixelAt(s, 35, 50), pixelAt(s, 55, 50))
	}
}

func TestReviewUseClipTransformPixels(t *testing.T) {
	s := drawReview(t, "svg", func(r *domReview) {
		d := r.defs()
		_ = d.AppendChild(elem("rect", map[string]string{"id": "target", "width": "1", "height": "10", "transform": "scale(2)"}))
		c := elem("clipPath", map[string]string{"id": "c"})
		_ = c.AppendChild(elem("use", map[string]string{"href": "#target", "x": "3"}))
		_ = d.AppendChild(c)
		r.add(elem("rect", map[string]string{"width": "10", "height": "10", "clip-path": "url(#c)", "fill": "red"}))
	})
	if pixelAt(s, 35, 5).A == 0 || pixelAt(s, 65, 5).A != 0 {
		t.Fatalf("use transform: x35=%v x65=%v", pixelAt(s, 35, 5), pixelAt(s, 65, 5))
	}
}

func TestReviewOpacityAndClipRulePixels(t *testing.T) {
	s := drawReview(t, "svg", func(r *domReview) {
		d := r.defs()
		c := elem("clipPath", map[string]string{"id": "c", "clip-rule": "evenodd"})
		child := elem("path", map[string]string{"d": "M0 0H10V10H0Z M2 2H8V8H2Z"})
		_ = c.AppendChild(child)
		if child.Parent != c {
			t.Fatal("no parent")
		}
		_ = d.AppendChild(c)
		defs := map[string]*dom.Node{"c": c}
		budget := 1000
		clip, err := resolveClipPath("c", defs, [4]float64{}, Viewport{10, 10}, paint.Identity, 64, 1000, &budget)
		if err != nil || clip.Shapes[0].Rule != paint.EvenOdd {
			t.Fatalf("rule=%v err=%v", clip.Shapes[0].Rule, err)
		}
		g := elem("g", map[string]string{"opacity": "0.5"})
		_ = g.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "opacity": "0.5", "clip-path": "url(#c)", "fill": "red"}))
		r.add(g)
	})
	if a := pixelAt(s, 50, 50).A; a != 0 {
		t.Fatalf("clip rule hole alpha=%d", a)
	}
	if a := pixelAt(s, 5, 50).A; a < 60 || a > 67 {
		t.Fatalf("opacity alpha=%d", a)
	}
}

func TestReviewGroupClipShared(t *testing.T) {
	for _, kind := range []string{"rect", "circle"} {
		t.Run(kind, func(t *testing.T) {
			start := time.Now()
			r := elem("svg", map[string]string{"width": "1000", "height": "1000"})
			d := elem("defs", nil)
			_ = r.AppendChild(d)
			c := elem("clipPath", map[string]string{"id": "c"})
			clip := elem("rect", map[string]string{"width": "1000", "height": "1000"})
			if kind == "circle" {
				clip = elem("circle", map[string]string{"cx": "500", "cy": "500", "r": "500"})
			}
			_ = c.AppendChild(clip)
			_ = d.AppendChild(c)
			g := elem("g", map[string]string{"clip-path": "url(#c)"})
			_ = r.AppendChild(g)
			for i := 0; i < 2000; i++ {
				_ = g.AppendChild(elem("rect", map[string]string{"x": fmt.Sprint(i % 100), "y": fmt.Sprint(i / 100), "width": "1", "height": "1"}))
			}
			shapes, err := Shapes(r, Viewport{1000, 1000}, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if len(shapes) != 2000 || len(shapes[0].Clips) == 0 || shapes[0].Clips[0] != shapes[1].Clips[0] {
				t.Fatal("group clip not shared")
			}
			s, err := paint.NewSurface(1000, 1000, paint.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if err = Draw(context.Background(), s, shapes, paint.Identity); err != nil {
				t.Fatal(err)
			}
			t.Logf("2000 rects with %s clip: %s", kind, time.Since(start))
		})
	}
}

func TestReviewGroupBoundsIncludeHiddenUseAndSVG(t *testing.T) {
	for _, kind := range []string{"hidden", "use", "svg"} {
		t.Run(kind, func(t *testing.T) {
			r := elem("svg", map[string]string{"width": "20", "height": "10"})
			d := elem("defs", nil)
			_ = r.AppendChild(d)
			clip := elem("clipPath", map[string]string{"id": "clip", "clipPathUnits": "objectBoundingBox"})
			_ = clip.AppendChild(elem("rect", map[string]string{"width": "0.5", "height": "1"}))
			_ = d.AppendChild(clip)
			g := elem("g", map[string]string{"clip-path": "url(#clip)"})
			_ = r.AppendChild(g)
			_ = g.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "red"}))
			switch kind {
			case "hidden":
				_ = g.AppendChild(elem("rect", map[string]string{"x": "10", "width": "10", "height": "10", "visibility": "hidden"}))
			case "use":
				_ = d.AppendChild(elem("rect", map[string]string{"id": "target", "width": "10", "height": "10"}))
				_ = g.AppendChild(elem("use", map[string]string{"href": "#target", "x": "10", "visibility": "hidden"}))
			case "svg":
				n := elem("svg", map[string]string{"x": "10", "width": "10", "height": "10", "visibility": "hidden"})
				_ = n.AppendChild(elem("rect", map[string]string{"width": "10", "height": "10"}))
				_ = g.AppendChild(n)
			}
			shapes, err := Shapes(r, Viewport{20, 10}, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			s, err := paint.NewSurface(20, 10, paint.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if err = Draw(context.Background(), s, shapes, paint.Identity); err != nil {
				t.Fatal(err)
			}
			if pixelAt(s, 7, 5).A == 0 {
				t.Fatalf("group bounds omitted %s", kind)
			}
		})
	}
}

func TestReviewGradientCacheViewportStopsAndFailures(t *testing.T) {
	defs := map[string]*dom.Node{}
	base := elem("linearGradient", map[string]string{"id": "base", "gradientUnits": "userSpaceOnUse", "x2": "100%"})
	_ = base.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "red"}))
	_ = base.AppendChild(elem("stop", map[string]string{"offset": "1", "stop-color": "blue"}))
	defs["base"] = base
	for i := 0; i < 20; i++ {
		id := fmt.Sprint("g", i)
		defs[id] = elem("linearGradient", map[string]string{"id": id, "href": "#base"})
	}
	path, _ := parsePath("M0 0H10V10H0Z", 100)
	cache := newGradientCache()
	for i := 0; i < 20; i++ {
		source, ok, err := cachedGradient("url(#"+fmt.Sprint("g", i)+")", defs, path, Viewport{10, 10}, 64, cache)
		if err != nil || !ok || source.X2 != 10 {
			t.Fatalf("gradient %d: %+v %v", i, source, err)
		}
		if &source.Stops[0] != &cache.stops[base].stops[0] {
			t.Fatal("stops copied")
		}
	}
	source, ok, err := cachedGradient("url(#g0)", defs, path, Viewport{20, 10}, 64, cache)
	if err != nil || !ok || source.X2 != 20 {
		t.Fatalf("viewport cache: %+v %v", source, err)
	}
	for i := 0; i < 2; i++ {
		_, ok, err := cachedGradient("url(#missing)", defs, path, Viewport{10, 10}, 64, cache)
		if err != nil || ok {
			t.Fatalf("missing gradient: %v %v", ok, err)
		}
	}
	if len(cache.definitions) != 21 {
		t.Fatalf("cached definitions=%d", len(cache.definitions))
	}
	if len(cache.stops) != 21 {
		t.Fatalf("cached stops=%d", len(cache.stops))
	}
}

func TestReviewZeroGradientOpacity(t *testing.T) {
	s := drawReview(t, "svg", func(r *domReview) {
		d := r.defs()
		g := elem("linearGradient", map[string]string{"id": "g"})
		_ = g.AppendChild(elem("stop", map[string]string{"offset": "0", "stop-color": "red"}))
		_ = g.AppendChild(elem("stop", map[string]string{"offset": "1", "stop-color": "blue"}))
		_ = d.AppendChild(g)
		r.add(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "url(#g)", "fill-opacity": "0"}))
	})
	if a := pixelAt(s, 50, 50).A; a != 0 {
		t.Fatalf("zero gradient opacity=%d", a)
	}
}

func TestReviewClipStylePriorityPixels(t *testing.T) {
	s := drawReview(t, "svg", func(r *domReview) {
		d := r.defs()
		inner := elem("clipPath", map[string]string{"id": "inner"})
		_ = inner.AppendChild(elem("rect", map[string]string{"width": "5", "height": "10"}))
		_ = d.AppendChild(inner)
		outer := elem("clipPath", map[string]string{"id": "outer", "clip-rule": "nonzero"})
		_ = outer.AppendChild(elem("path", map[string]string{"d": "M0 0H10V10H0Z M2 2H8V8H2Z", "clip-rule": "nonzero", "style": "clip-rule:evenodd;clip-path:url(#inner)"}))
		_ = d.AppendChild(outer)
		r.add(elem("rect", map[string]string{"width": "10", "height": "10", "fill": "red", "style": "clip-path:url(#outer)"}))
	})
	if pixelAt(s, 10, 50).A == 0 || pixelAt(s, 35, 50).A != 0 || pixelAt(s, 75, 50).A != 0 {
		t.Fatalf("clip style pixels: %v %v %v", pixelAt(s, 10, 50), pixelAt(s, 35, 50), pixelAt(s, 75, 50))
	}
}

func TestReviewInvisibleShapeDoesNotPushClip(t *testing.T) {
	s, err := paint.NewSurface(10, 10, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := parsePath("M0 0L10 0L5 10Z", 100)
	shape := Shape{Path: p, Visible: false, Clips: []*ClipPath{{Shapes: []ClipShape{{Path: p, Rule: paint.FillRule(255)}}}}}
	if err := Draw(context.Background(), s, []Shape{shape}, paint.Identity); err != nil {
		t.Fatal(err)
	}
}

func TestReviewDrawPopsSharedClipsAfterError(t *testing.T) {
	s, err := paint.NewSurface(10, 10, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := parsePath("M0 0H10V10H0Z", 100)
	clip := &ClipPath{Shapes: []ClipShape{{Path: p}}}
	shapes := []Shape{{Path: p, Visible: true, Fill: Paint{Color: color.NRGBA{R: 255, A: 255}}, Clips: []*ClipPath{clip}}, {Path: p, Visible: true, Rule: paint.FillRule(255), Fill: Paint{Color: color.NRGBA{B: 255, A: 255}}, Clips: []*ClipPath{clip}}}
	if err := Draw(context.Background(), s, shapes, paint.Identity); err == nil {
		t.Fatal("expected invalid fill rule")
	}
	if err := s.PopClip(); err != paint.ErrClipUnderflow {
		t.Fatalf("clip remained after error: %v", err)
	}
	if err := Draw(context.Background(), s, shapes[:1], paint.Identity); err != nil {
		t.Fatal(err)
	}
	if err := s.PopClip(); err != paint.ErrClipUnderflow {
		t.Fatalf("clip remained after success: %v", err)
	}
}
