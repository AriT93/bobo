package page

import (
	"context"
	"image/color"
	"maps"
	"math"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
)

func TestDrawCSSGradientPixels(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<style>html,body{margin:0}div{width:4px;height:2px;background:linear-gradient(to right, red, blue) no-repeat}</style><div></div>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := layout.NewView(doc, layout.Options{Width: 8, Height: 4}).DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	s, err := paint.NewSurface(8, 4, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), s, items); err != nil {
		t.Fatal(err)
	}
	// Four equal columns sample the line at 1/8, 3/8, 5/8 and 7/8.
	for x, want := range []color.NRGBA{{R: 223, B: 32, A: 255}, {R: 159, B: 96, A: 255}, {R: 96, B: 159, A: 255}, {R: 32, B: 223, A: 255}} {
		i := x * 4
		got := color.NRGBA{R: s.Pixels()[i], G: s.Pixels()[i+1], B: s.Pixels()[i+2], A: s.Pixels()[i+3]}
		if got != want {
			t.Errorf("x=%d: got %v, want %v", x, got, want)
		}
	}
}

func TestRotatedBackgroundUsesShapeAndClip(t *testing.T) {
	s, err := paint.NewSurface(8, 8, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	// (x,y) maps to (6-y,x). The 2x3 box occupies x=3..6,y=1..3;
	// its local left half is clipped, leaving x=3..6,y=1..2.
	m := &paint.Affine{B: 1, C: -1, E: 6}
	list := []layout.DisplayItem{
		{Kind: layout.DisplayPushClip, Rect: layout.Rect{X: 1, Y: 0, W: 1, H: 3}, Transform: m},
		{Kind: layout.DisplayBackground, Rect: layout.Rect{X: 1, Y: 0, W: 2, H: 3}, Color: color.NRGBA{R: 255, A: 255}, Transform: m},
		{Kind: layout.DisplayPopClip},
	}
	if err := Draw(context.Background(), s, list); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		x, y int
		red  bool
	}{{4, 1, true}, {4, 2, false}, {1, 1, false}} {
		i := (p.y*8 + p.x) * 4
		if (s.Pixels()[i+1] == 0) != p.red {
			t.Fatalf("pixel (%d,%d) = %v", p.x, p.y, s.Pixels()[i:i+4])
		}
	}
}

func TestDrawOpacityGroupOverlap(t *testing.T) {
	s, err := paint.NewSurface(4, 1, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r := layout.Rect{X: 1, W: 2, H: 1}
	list := []layout.DisplayItem{
		{Kind: layout.DisplayPushGroup, Opacity: .5},
		{Kind: layout.DisplayBackground, Rect: r, Color: color.NRGBA{R: 255, A: 255}},
		{Kind: layout.DisplayBackground, Rect: r, Color: color.NRGBA{B: 255, A: 255}},
		{Kind: layout.DisplayPopGroup},
	}
	if err := Draw(context.Background(), s, list); err != nil {
		t.Fatal(err)
	}
	// The blue child fully covers red before the group is halved over white.
	for x, want := range [4][4]byte{{255, 255, 255, 255}, {127, 127, 255, 255}, {127, 127, 255, 255}, {255, 255, 255, 255}} {
		got := s.Pixels()[x*4 : x*4+4]
		for k := range want {
			if got[k] != want[k] {
				t.Fatalf("x=%d got %v want %v", x, got, want)
			}
		}
	}
}

func TestGroupChildEscapesAncestorClip(t *testing.T) {
	s, err := paint.NewSurface(4, 1, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	clip := layout.Rect{W: 2, H: 1}
	list := []layout.DisplayItem{
		{Kind: layout.DisplayPushClip, Rect: clip},
		{Kind: layout.DisplayPushGroup, Opacity: .5},
		{Kind: layout.DisplayBackground, Rect: layout.Rect{W: 2, H: 1}, Color: color.NRGBA{R: 255, A: 255}},
		{Kind: layout.DisplayPopClip},
		{Kind: layout.DisplayBackground, Rect: layout.Rect{X: 2, W: 2, H: 1}, Color: color.NRGBA{B: 255, A: 255}},
		{Kind: layout.DisplayPushClip, Rect: clip},
		{Kind: layout.DisplayPopGroup},
		{Kind: layout.DisplayPopClip},
	}
	if err := Draw(context.Background(), s, list); err != nil {
		t.Fatal(err)
	}
	got := s.Pixels()[2*4 : 3*4]
	if got[0] != 127 || got[1] != 127 || got[2] != 255 {
		t.Fatalf("escaped pixel %v", got)
	}
}

func TestBoxShadowOutsideTranslucentBox(t *testing.T) {
	s, err := paint.NewSurface(32, 24, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	box := layout.Rect{X: 10, Y: 5, W: 10, H: 10}
	list := []layout.DisplayItem{
		{Kind: layout.DisplayShadow, Rect: box, Shadow: &layout.Shadow{X: 5, Color: color.NRGBA{R: 255, A: 255}}},
		{Kind: layout.DisplayBackground, Rect: box, Color: color.NRGBA{B: 255, A: 128}},
	}
	if err := Draw(context.Background(), s, list); err != nil {
		t.Fatal(err)
	}
	at := func(x, y int) []byte { return s.Pixels()[(y*32+x)*4 : (y*32+x)*4+4] }
	// The shifted 10px shadow covers x=15..25, but is cut from x=10..20.
	if p := at(22, 10); p[0] != 255 || p[1] != 0 || p[2] != 0 {
		t.Errorf("outside pixel %v", p)
	}
	if p := at(18, 10); p[0] < 126 || p[0] > 128 || p[1] < 126 || p[1] > 128 || p[2] != 255 {
		t.Errorf("translucent interior %v", p)
	}
}

// Too many or too large shadows are left out; the page is still painted.
func TestManyShadows(t *testing.T) {
	const work = 20_000_000
	s, err := paint.NewSurface(200, 150, paint.Limits{MaxWork: work})
	if err != nil {
		t.Fatal(err)
	}
	box := layout.Rect{W: 180, H: 120}
	var items []layout.DisplayItem
	for i := range 5000 {
		blur := []float64{4, 40, 5000, 1e300, math.NaN()}[i%5]
		items = append(items, layout.DisplayItem{Kind: layout.DisplayShadow, Rect: box, Shadow: &layout.Shadow{X: 3, Blur: blur, Color: color.NRGBA{A: 9}}})
	}
	items = append(items, layout.DisplayItem{Kind: layout.DisplayBackground, Rect: box, Color: red})
	if err := Draw(context.Background(), s, items); err != nil {
		t.Fatal(err)
	}
	if left := s.RemainingWork(); left < work/3 || left > work/2 {
		t.Errorf("%d of %d work left", left, work)
	}
	if s.Pixels()[0] != 255 || s.Pixels()[1] != 0 {
		t.Error("the box is missing")
	}
}

func TestShadowShapes(t *testing.T) {
	// The shadow of a bar that goes past the window does not fade at its ends.
	at := drawHTML(t, 60, 40, `<style>body{margin:0}div{width:200px;margin-left:-70px;height:10px;box-shadow:0 4px 12px black}</style><div></div>`)
	if got, want := at(0, 14), at(30, 14); got != want || want == white {
		t.Errorf("bar: end %v, middle %v", got, want)
	}
	// A transparent text still has a shadow.
	at = drawHTML(t, 60, 40, `<style>body{margin:0;font:30px sans-serif;color:transparent;text-shadow:0 0 0 red}</style>HH`)
	seen := false
	for y := range 40 {
		for x := range 60 {
			seen = seen || at(x, y) == red
		}
	}
	if !seen {
		t.Error("no shadow of transparent text")
	}
	// Inset, 3px from the left: columns 5 to 7 behind the 5px border.
	at = drawHTML(t, 60, 40, `<style>body{margin:0}div{width:40px;height:20px;border:5px solid blue;box-shadow:inset 3px 0 red}</style><div></div>`)
	for x, want := range map[int]color.NRGBA{4: blue, 5: red, 7: red, 8: white, 44: white, 45: blue} {
		if got := at(x, 15); got != want {
			t.Errorf("inset, x=%d: %v, want %v", x, got, want)
		}
	}
	// CSS Backgrounds 3 §6.2: a radius of 0 stays square, and a small one
	// grows by less than the spread.
	r := shadowRadii(radii{{0, 0}, {5, 5}, {20, 20}, {8, 8}}, 10)
	if r[0][0] != 0 || math.Abs(r[1][0]-(5+10*(1-.125))) > 1e-9 || r[2][0] != 30 {
		t.Errorf("radii with spread: %v", r)
	}
	if r = shadowRadii(radii{{5, 5}, {20, 20}}, -10); r[0][0] != 0 || r[1][0] != 10 {
		t.Errorf("radii with negative spread: %v", r)
	}
}

func TestDrawRepeatingGradientTile(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<style>html,body{margin:0}div{width:6px;height:2px;background:linear-gradient(to right, red, blue);background-size:2px 2px}</style><div></div>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := layout.NewView(doc, layout.Options{Width: 6, Height: 2}).DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	s, err := paint.NewSurface(6, 2, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), s, items); err != nil {
		t.Fatal(err)
	}
	// Each two-pixel tile repeats at x=2 and x=4.
	for _, x := range []int{2, 4} {
		for c := 0; c < 4; c++ {
			if s.Pixels()[x*4+c] != s.Pixels()[c] {
				t.Fatalf("tile at x=%d differs: %v", x, s.Pixels()[:24])
			}
		}
	}
}

func TestDrawTextPageCoverage(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<style>html,body{margin:0}body{font:20px/1 sans-serif;color:#000}span{background:#ff0000}</style><span>Hi</span>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	v := layout.NewView(doc, layout.Options{Width: 64, Height: 32})
	items, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	s, err := paint.NewSurface(64, 32, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), s, items); err != nil {
		t.Fatal(err)
	}
	var dark, red int
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			i := (y*64 + x) * 4
			p := s.Pixels()[i : i+4]
			if p[0] < 128 && p[1] < 128 && p[2] < 128 {
				dark++
			}
			if p[0] > 128 && p[1] < 128 && p[2] < 128 {
				red++
			}
		}
	}
	if dark != 91 || red != 327 {
		t.Fatalf("coverage dark=%d red=%d, want 91 and 327", dark, red)
	}
	if p := s.Pixels()[(31*64+63)*4:]; p[0] != 255 || p[1] != 255 || p[2] != 255 || p[3] != 255 {
		t.Fatalf("canvas corner %v", p[:4])
	}
}

// A box that covers another one of the same place leaves no line of it, also
// when both start between two pixels. The same is true of text. Thin borders do not vanish.
func TestDrawSnapsBoxes(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<style>html,body{margin:0}#a{margin:3.4px 0 0 2.6px;width:10px;height:10px;background:#f00}#b{width:10px;height:10px;background:#008000}#t{font:10px/1 Ahem;color:#ff0;margin-top:1.3px}#c{margin:2.3px 0 0;width:9px;border-top:1px solid #00f}</style><div id=a><div id=b></div></div><div id=t>X</div><div id=c></div>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := layout.NewView(doc, layout.Options{Width: 32, Height: 32}).DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	s, err := paint.NewSurface(32, 32, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), s, items); err != nil {
		t.Fatal(err)
	}
	counts := map[[4]byte]int{}
	for i := 0; i < len(s.Pixels()); i += 4 {
		counts[[4]byte(s.Pixels()[i:i+4])]++
	}
	want := map[[4]byte]int{{255, 255, 255, 255}: 32*32 - 209, {0, 128, 0, 255}: 100, {0, 0, 255, 255}: 9, {255, 255, 0, 255}: 100}
	if !maps.Equal(counts, want) {
		t.Fatalf("colors %v, want %v", counts, want)
	}
}

func drawHTML(t *testing.T, w, h int, source string) func(x, y int) color.NRGBA {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(source), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := layout.NewView(doc, layout.Options{Width: float64(w), Height: float64(h)}).DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	s, err := paint.NewSurface(w, h, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Draw(context.Background(), s, items); err != nil {
		t.Fatal(err)
	}
	return func(x, y int) color.NRGBA {
		p := s.Pixels()[(y*w+x)*4:]
		return color.NRGBA{R: p[0], G: p[1], B: p[2], A: p[3]}
	}
}

func TestDrawGradientEdges(t *testing.T) {
	// two halves
	at := drawHTML(t, 40, 10, `<style>body{margin:0}div{height:10px;background:linear-gradient(to right,red 50%,blue 50%)}</style><div></div>`)
	if at(19, 5) != red || at(20, 5) != blue {
		t.Errorf("hard edge: %v %v", at(19, 5), at(20, 5))
	}
	// A page far taller than the largest surface: the top is still red.
	at = drawHTML(t, 40, 10, `<style>body{margin:0}div{height:200000px;background:linear-gradient(red,blue)}</style><div></div>`)
	if got := at(5, 5); got != red {
		t.Errorf("tall page: %v", got)
	}
	// Tiles of 4px, more than are filled one by one: red left halves.
	at = drawHTML(t, 400, 4, `<style>body{margin:0}div{height:4px;background:linear-gradient(to right,red 50%,blue 50%) 0 0/4px 4px}</style><div></div>`)
	for x := range 400 {
		want := red
		if x%4 >= 2 {
			want = blue
		}
		if at(x, 2) != want {
			t.Fatalf("tile pixel %d: %v", x, at(x, 2))
		}
	}
	// -webkit- angles count counterclockwise from the right: 90deg is up.
	at = drawHTML(t, 10, 40, `<style>body{margin:0}div{height:40px;background:-webkit-linear-gradient(90deg,red 50%,blue 50%)}</style><div></div>`)
	if at(5, 5) != blue || at(5, 35) != red {
		t.Errorf("-webkit- angle: %v %v", at(5, 5), at(5, 35))
	}
}

func TestOpacityLayers(t *testing.T) {
	// The second child escapes the clip and the third sets it again inside
	// the 10px high layer; what comes after the layer is not cut to it.
	at := drawHTML(t, 60, 60, `<style>body{margin:0}#c{overflow:hidden;width:60px;height:40px}#g{opacity:.5;height:10px}
#g div{height:5px;background:red}#e{position:absolute;top:0;left:0;width:5px}#z{height:30px;background:blue;position:relative}</style>
<div id=c><div id=g><div></div><div id=e></div><div style="position:relative"></div></div><div id=z></div></div>`)
	if got := at(30, 25); got != blue {
		t.Errorf("after the layer: %v", got)
	}
	if got := at(30, 2); got.R != 255 || got.G < 126 || got.G > 128 {
		t.Errorf("half red: %v", got)
	}
	// A clip that goes on after a transparent layer still applies.
	at = drawHTML(t, 60, 60, `<style>body{margin:0}#c{overflow:hidden;width:30px;height:40px}#g{opacity:0;height:10px;background:red}#z{height:30px;width:60px;background:blue;position:relative}</style>
<div id=c><div id=g>x</div><div id=z></div></div>`)
	if at(5, 5) != white || at(5, 20) != blue || at(40, 20) != white {
		t.Errorf("transparent layer: %v %v %v", at(5, 5), at(5, 20), at(40, 20))
	}
}

func TestManyLayers(t *testing.T) {
	// 900 layers inside each other, each as large as the page:
	// 108 MB, more than the limit
	at := drawHTML(t, 200, 150, `<style>body{margin:0}div{opacity:.999;height:150px;background:red}</style>`+strings.Repeat("<div>", 900))
	if got := at(100, 70); got.R != 255 || got.G > 60 {
		t.Errorf("nested layers: %v", got)
	}
}

func TestRotatedDetails(t *testing.T) {
	// Tiles of one color join without seams.
	at := drawHTML(t, 100, 100, `<style>body{margin:0}#a{margin:20px;width:60px;height:60px;transform:rotate(20deg);background:linear-gradient(red,red) 0 0/7px 7px}</style><div id=a></div>`)
	for y := 35; y < 65; y++ {
		for x := 35; x < 65; x++ {
			if got := at(x, y); got != red {
				t.Fatalf("seam at %d,%d: %v", x, y, got)
			}
		}
	}
	// The shadow of text turns with it: right becomes down.
	at = drawHTML(t, 100, 100, `<style>body{margin:0}#a{font:20px/20px Ahem;width:20px;height:20px;margin:20px;transform:rotate(90deg);text-shadow:30px 0 red}</style><div id=a>X</div>`)
	if at(30, 60) != red || at(60, 30) != white {
		t.Errorf("text shadow: %v %v", at(30, 60), at(60, 30))
	}
}

func TestVerticalTextPlace(t *testing.T) {
	// Ahem's É lies on the baseline: 16px of the 20px line, on the side
	// that is up. The box begins between pixels, and the text goes with it.
	for _, tc := range []struct {
		mode  string
		blank int // x that the letter leaves free
	}{{"vertical-rl", 1}, {"vertical-lr", 1}, {"sideways-lr", 18}} {
		at := drawHTML(t, 60, 80, `<style>body{margin:0}#s{height:10.4px}#a{font:20px/20px Ahem;width:20px;height:40px;color:red;writing-mode:`+tc.mode+`}</style><div id=s></div><div id=a>É</div>`)
		top := 10
		if tc.mode == "sideways-lr" {
			top = 30 // from the bottom up
		}
		if got := at(tc.blank, top+10); got != white {
			t.Errorf("%s: below the baseline: %v", tc.mode, got)
		}
		if a, b := at(10, top), at(10, top+19); a != red || b != red {
			t.Errorf("%s: edges of the letter: %v %v", tc.mode, a, b)
		}
		if a, b := at(10, top-1), at(10, top+20); a != white || b != white {
			t.Errorf("%s: outside the letter: %v %v", tc.mode, a, b)
		}
	}
}
