package page

import (
	"context"
	"image/color"
	"maps"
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
