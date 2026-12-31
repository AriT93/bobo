package page

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
)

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
