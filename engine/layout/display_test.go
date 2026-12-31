package layout

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/dom"
)

func TestBackgroundSizeAutoPreservesRatio(t *testing.T) {
	w, h := backgroundSize(property.Value{{Kind: property.Keyword, Str: "auto"}, {Kind: property.Dimension, Str: "px", Num: 20}}, 100, 50, 80, 80)
	if w != 40 || h != 20 {
		t.Fatalf("auto 20px = %g x %g, want 40 x 20", w, h)
	}
}

func TestTransformedDisplayGeometryAndClip(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;overflow:hidden;transform:rotate(90deg);transform-origin:0 0;background:red;border:2px solid blue}span{background:green}</style><div><span>x</span></div>`, Options{Width: 80, Height: 60})
	items, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var bg, clip *DisplayItem
	for i := range items {
		it := &items[i]
		if it.Kind == DisplayBackground && it.Color.R == 255 {
			bg = it
		}
		if it.Kind == DisplayPushClip && it.Transform != nil {
			clip = it
		}
	}
	if bg == nil || clip == nil || bg.Transform == nil || bg.Transform != clip.Transform {
		t.Fatalf("background/clip transform: bg=%+v clip=%+v", bg, clip)
	}
	if bg.Rect != (Rect{W: 24, H: 14}) {
		t.Fatalf("local background = %+v", bg.Rect)
	}
}

func TestShadowDisplayOrder(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:30px;height:20px;background:red;border:2px solid blue;box-shadow:3px 0 0 green,inset 0 2px 0 yellow}span{font:12px Ahem;text-shadow:2px 0 0 black}</style><div><span>X</span></div>`, Options{Width: 80, Height: 50})
	items, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var order []DisplayKind
	for _, item := range items {
		if item.Kind == DisplayShadow || item.Kind == DisplayBackground || item.Kind == DisplayBorder || item.Kind == DisplayText {
			order = append(order, item.Kind)
		}
	}
	want := []DisplayKind{DisplayShadow, DisplayBackground, DisplayShadow, DisplayBorder, DisplayShadow, DisplayText}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("shadow paint order %v, want %v", order, want)
	}
}

func TestGradientBackgroundWithoutImageLoader(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:40px;height:20px;background:linear-gradient(to right, red, blue) no-repeat;background-size:20px 10px}</style><div></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Kind == DisplayImage && item.Gradient != nil {
			if item.Dest != (Rect{W: 20, H: 10}) || item.Gradient.X2 <= item.Gradient.X1 {
				t.Fatalf("gradient geometry: %+v", item)
			}
			return
		}
	}
	t.Fatal("missing gradient background")
}

func TestDisplayGradientKindsAndLayers(t *testing.T) {
	for _, css := range []string{
		"radial-gradient(circle closest-side at 25% 75%, red 0%, blue 100%)",
		"radial-gradient(ellipse farthest-corner, red, blue)",
		"conic-gradient(from 45deg at 25% 75%, red 0deg, blue 360deg)",
		"repeating-linear-gradient(30deg, red 0px, blue 10px)",
		"linear-gradient(to top right, red 20% 40%, 60%, blue)",
		"radial-gradient(circle closest-side at left center, red, blue)",
		"radial-gradient(ellipse 0px 10px, red, blue)",
	} {
		v, _ := view(t, `<style>html,body{margin:0}div{width:40px;height:20px;background-image:`+css+`}</style><div></div>`, Options{Width: 100, Height: 80})
		list, err := v.DisplayList()
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range list {
			if item.Kind == DisplayImage && item.Gradient != nil {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing %s", css)
		}
	}
}

func TestDisplayGradientMixedWithURLOrder(t *testing.T) {
	opts := Options{Width: 40, Height: 20, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{5, 5}, true }}
	v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;background-image:linear-gradient(red,blue),url(tile.png);background-repeat:no-repeat}</style><div></div>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var layers []bool
	for _, item := range list {
		if item.Kind == DisplayImage {
			layers = append(layers, item.Gradient != nil)
		}
	}
	if !reflect.DeepEqual(layers, []bool{false, true}) {
		t.Fatalf("layer order %v", layers)
	}
}

func TestDisplayGradientUnsupportedInterpolationSpace(t *testing.T) {
	for _, tc := range []struct {
		css  string
		want bool
	}{{"linear-gradient(in srgb, red, blue)", true}, {"linear-gradient(in oklch, red, blue)", false}} {
		v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;background-image:`+tc.css+`}</style><div></div>`, Options{Width: 40, Height: 20})
		list, err := v.DisplayList()
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range list {
			if item.Kind == DisplayImage && item.Gradient != nil {
				found = true
			}
		}
		if found != tc.want {
			t.Errorf("%s: painted=%t, want %t", tc.css, found, tc.want)
		}
	}
}

func TestDisplayImageCoverKeepsFullSource(t *testing.T) {
	opts := Options{Width: 100, Height: 80, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{100, 50}, true }}
	v, _ := view(t, `<style>html,body{margin:0}img{display:block;width:40px;height:40px;object-fit:cover;object-position:right 10px bottom 5px}</style><img src="a.png">`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Kind == DisplayImage {
			if it.Source != (Rect{W: 100, H: 50}) || it.Dest != (Rect{X: -50, Y: -5, W: 80, H: 40}) {
				t.Fatalf("cover = source %#v, dest %#v", it.Source, it.Dest)
			}
			return
		}
	}
	t.Fatal("missing image")
}

func TestDisplayBackgroundColorContentClip(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;padding:2px;border:1px solid black;background:#112233;background-clip:content-box}</style><div></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Kind == DisplayBackground && it.Color.R == 0x11 {
			if it.Rect != (Rect{X: 3, Y: 3, W: 20, H: 10}) {
				t.Fatalf("color clip = %#v", it.Rect)
			}
			return
		}
	}
	t.Fatal("missing background")
}

func TestDisplayBackgroundSpaceAndRound(t *testing.T) {
	opts := Options{Width: 100, Height: 80, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{12, 10}, true }}
	v, _ := view(t, `<style>html,body{margin:0}div{width:50px;height:20px;background-image:url(tile.png);background-repeat:space round}</style><div></div>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Kind == DisplayImage {
			if it.TileStep.W != 38.0/3 || it.TileStep.H != 10 || it.Dest.X != 0 {
				t.Fatalf("space round = dest %#v step %#v", it.Dest, it.TileStep)
			}
			return
		}
	}
	t.Fatal("missing background")
}

func TestDisplayRootBackgroundImageCoversCanvas(t *testing.T) {
	opts := Options{Width: 100, Height: 80, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{10, 10}, true }}
	v, _ := view(t, `<style>html{background-image:url(tile.png)}body{margin:0}</style><body></body>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Kind == DisplayImage {
			if it.RepeatBox != (Rect{W: 100, H: 80}) {
				t.Fatalf("root repeat box = %#v", it.RepeatBox)
			}
			return
		}
	}
	t.Fatal("missing root background")
}

func TestDisplayBodyBackgroundImagePromotedToCanvas(t *testing.T) {
	opts := Options{Width: 100, Height: 80, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{10, 10}, true }}
	v, _ := view(t, `<style>html{background:transparent}body{background-image:url(tile.png)}</style><p>x</p>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Kind == DisplayImage {
			if it.RepeatBox != (Rect{W: 100, H: 80}) {
				t.Fatalf("body repeat box = %#v", it.RepeatBox)
			}
			return
		}
	}
	t.Fatal("missing body background")
}

func TestDisplayCanvasUsesRootPositioningWidth(t *testing.T) {
	opts := Options{Width: 100, Height: 80, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{10, 10}, true }}
	v, _ := view(t, `<style>html{width:50px;background-image:url(tile.png);background-size:50% auto}</style><p>x</p>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Kind == DisplayImage {
			if it.Dest.W != 25 || it.RepeatBox.W != 100 {
				t.Fatalf("canvas image = dest %#v, repeat %#v", it.Dest, it.RepeatBox)
			}
			return
		}
	}
	t.Fatal("missing canvas image")
}

type testPicture struct{ w, h float64 }

func (p testPicture) NaturalSize() (float64, float64) { return p.w, p.h }

func TestDisplayImageObjectFitAndBackground(t *testing.T) {
	opts := Options{Width: 100, Height: 80, Image: func(_ string, _ *dom.Node) (Picture, bool) { return testPicture{100, 50}, true }}
	v, _ := view(t, `<style>html,body{margin:0}img{display:block;width:40px;height:40px;object-fit:contain}#bg{width:20px;height:10px;background-image:url(tile.png);background-repeat:no-repeat}</style><img src="photo.png"><div id=bg></div>`, opts)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var img, bg *DisplayItem
	for i := range list {
		if list[i].Kind == DisplayImage {
			if list[i].RepeatBox.W == 40 {
				img = &list[i]
			} else if list[i].RepeatBox.W == 20 {
				bg = &list[i]
			}
		}
	}
	if img == nil || img.Dest.W != 40 || img.Dest.H != 20 || img.Dest.Y-img.RepeatBox.Y != 10 {
		t.Fatalf("object fit: %#v", img)
	}
	if bg == nil || bg.Dest.W != 100 || bg.Dest.H != 50 || bg.TileStep.W != 0 {
		t.Fatalf("background image: %#v", bg)
	}
}

func TestDisplayListOrder(t *testing.T) {
	for _, tc := range []struct {
		name, page string
		want       []uint8
	}{
		{"negative before block", `<style>html{background:#010000}#neg{position:absolute;z-index:-1;background:#020000;width:8px;height:8px}#block{background:#030000;width:8px;height:8px}</style><div id=neg></div><div id=block></div>`, []uint8{1, 2, 3}},
		{"float before inline", `<style>#block{background:#010000}#float{float:left;background:#020000;width:8px;height:8px}#inline{background:#030000}</style><div id=block><div id=float></div><span id=inline>x</span></div>`, []uint8{1, 2, 3}},
		{"nested contexts", `<style>#a{position:relative;z-index:1;background:#010000;height:8px}#b{position:absolute;z-index:-1;background:#020000;width:8px;height:8px}#c{position:relative;z-index:2;background:#030000}</style><div id=a><div id=b></div></div><div id=c>x</div>`, []uint8{1, 2, 3}},
		{"opacity context", `<style>#a{opacity:.5;background:#010000;height:8px}#b{position:absolute;z-index:-1;background:#020000;width:8px;height:8px}#c{background:#030000}</style><div id=a><div id=b></div></div><div id=c>x</div>`, []uint8{3, 1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, _ := view(t, tc.page, Options{Width: 100, Height: 80, Measurer: fixed{}})
			list, err := v.DisplayList()
			if err != nil {
				t.Fatal(err)
			}
			var got []uint8
			for _, it := range list {
				if it.Kind == DisplayBackground && it.Color.R != 0 {
					got = append(got, it.Color.R)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("background order %v, want %v; list %v", got, tc.want, list)
			}
		})
	}
}

func TestDisplayListCanvasAndClip(t *testing.T) {
	v, _ := view(t, `<style>html{background:transparent}body{background:#112233}#clip{overflow:hidden;width:20px;height:10px;padding:2px;border:1px solid red}#in{background:blue;width:30px;height:4px}#out{position:fixed;background:green;width:5px;height:5px;top:0;left:0}</style><div id=clip><div id=in></div><div id=out></div></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 || list[0].Kind != DisplayBackground || list[0].Rect != (Rect{W: 100, H: 80}) || list[0].Color.R != 0x11 {
		t.Fatalf("canvas: %v", list)
	}
	var clipped, escaped bool
	var inside bool
	for _, it := range list {
		switch it.Kind {
		case DisplayPushClip:
			inside = true
		case DisplayPopClip:
			inside = false
		case DisplayBackground:
			if it.Color.B == 255 {
				clipped = inside
			}
			if it.Color.G == 128 {
				escaped = !inside
			}
		}
	}
	if !clipped || !escaped {
		t.Fatalf("clip and fixed escape: %v", list)
	}
}

func TestDisplayListBordersAndVertical(t *testing.T) {
	for _, tc := range []struct {
		name, page string
		sides      int
	}{
		{"split inline", `<style>html{width:30px;font-size:10px;line-height:1}span{border:2px solid red;background:blue}</style><span>word word word</span>`, 0},
		{"vertical rl", `<style>html,body{writing-mode:vertical-rl;margin:0}div{width:20px;height:30px;border:2px solid red;background:blue}</style><div id=a></div>`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, _ := view(t, tc.page, Options{Width: 100, Height: 80, Measurer: fixed{}})
			list, err := v.DisplayList()
			if err != nil {
				t.Fatal(err)
			}
			var borders, backgrounds int
			for _, it := range list {
				if it.Kind == DisplayBorder && it.BorderColors[0].R == 255 {
					borders++
				}
				if it.Kind == DisplayBackground && it.Color.B == 255 {
					backgrounds++
				}
			}
			if backgrounds == 0 || borders < tc.sides {
				t.Fatal(fmt.Sprint(list))
			}
			if tc.name == "split inline" && (backgrounds < 2 || borders != backgrounds) {
				t.Fatalf("slice: %d backgrounds, %d borders; %v", backgrounds, borders, list)
			}
		})
	}
}

func TestDisplayListVisibilityContentsAndScroll(t *testing.T) {
	v, id := view(t, `<style>#scroll{overflow:auto;width:10px;height:10px}#child{width:20px;height:20px;background:blue;border:2px solid currentcolor;color:red}#gone{display:contents;background:lime}#hidden{visibility:hidden;background:yellow}</style><div id=scroll><div id=child></div></div><div id=gone></div><div id=hidden></div>`, Options{Width: 100, Height: 80})
	v.SetElementScroll(id("scroll"), 3, 4)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var bg *DisplayItem
	var borders, clips int
	for i := range list {
		it := &list[i]
		if it.Kind == DisplayBackground {
			if it.Color.G != 0 {
				t.Fatalf("hidden or contents background: %v", it)
			}
			if it.Color.B == 255 {
				bg = it
			}
		}
		if it.Kind == DisplayBorder && it.BorderColors[0].R == 255 {
			borders++
		}
		if it.Kind == DisplayPushClip {
			clips++
		}
	}
	if bg == nil || bg.Rect.X != -3 || bg.Rect.Y != -4 || borders != 1 || clips == 0 {
		t.Fatalf("scroll, border, clip: %v", list)
	}
}
