package page

import (
	"context"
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
	if dark != 94 || red != 324 {
		t.Fatalf("coverage dark=%d red=%d, want 94 and 324", dark, red)
	}
	if p := s.Pixels()[(31*64+63)*4:]; p[0] != 255 || p[1] != 255 || p[2] != 255 || p[3] != 255 {
		t.Fatalf("canvas corner %v", p[:4])
	}
}
