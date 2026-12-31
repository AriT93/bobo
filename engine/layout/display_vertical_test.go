package layout

import (
	"testing"

	"github.com/AriT93/bobo/engine/dom"
)

// Pictures keep their physical size and direction in vertical writing modes.
func TestDisplayImageVertical(t *testing.T) {
	opts := Options{Width: 200, Height: 100, Image: func(string, *dom.Node) (Picture, bool) { return testPicture{40, 10}, true }}
	for _, mode := range []string{"horizontal-tb", "vertical-rl", "vertical-lr"} {
		t.Run(mode, func(t *testing.T) {
			v, _ := view(t, `<style>html,body{margin:0}html{writing-mode:`+mode+`}img{display:block;width:60px;height:60px;object-fit:contain;object-position:0 100%}div{width:80px;height:50px;border-left:4px solid red;background:url(a.png) right 5px top 3px/auto repeat-x}</style><img src=a.png><div></div>`, opts)
			list, err := v.DisplayList()
			if err != nil {
				t.Fatal(err)
			}
			var n int
			for _, it := range list {
				if it.Kind != DisplayImage {
					continue
				}
				n++
				x, y := it.Dest.X-it.RepeatBox.X, it.Dest.Y-it.RepeatBox.Y
				if it.RepeatBox.W == 60 {
					if it.Dest.W != 60 || it.Dest.H != 15 || x != 0 || y != 45 {
						t.Errorf("img: %+v", it)
					}
				} else if it.Dest.W != 40 || it.Dest.H != 10 || x != 39 || y != 3 || it.TileStep.W != 40 || it.TileStep.H != 0 {
					t.Errorf("background: %+v", it)
				}
			}
			if n != 2 {
				t.Fatalf("%d images", n)
			}
		})
	}
}

// The background of the body goes to the canvas and starts at the root's edges.
// A picture of double density has half its pixels as its size.
func TestDisplayImageCanvasAndDensity(t *testing.T) {
	opts := Options{Width: 200, Height: 100, Image: func(string, *dom.Node) (Picture, bool) { return testPicture{40, 20}, true },
		ImageSize: func(*dom.Node) (float64, float64, bool) { return 20, 10, true }}
	v, _ := view(t, `<style>html{margin:0;border:3px solid red}body{margin:0;border:9px solid red;background:url(a.png)}img{display:block;width:60px;height:60px;object-fit:none;object-position:0 0}</style><picture><source srcset="a.png 2x"><img></picture>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var got []DisplayItem
	for _, it := range list {
		if it.Kind == DisplayImage {
			got = append(got, it)
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d images", len(got))
	}
	if bg := got[0]; bg.Dest.X != 3 || bg.Dest.Y != 3 || bg.RepeatBox != (Rect{W: 200, H: 100}) {
		t.Errorf("canvas: %+v", bg)
	}
	if im := got[1]; im.Dest.W != 20 || im.Dest.H != 10 || im.Source != (Rect{W: 40, H: 20}) {
		t.Errorf("density: %+v", im)
	}
}
