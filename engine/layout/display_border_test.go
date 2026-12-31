package layout

import "testing"

func TestDisplayRoundedBoxModel(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;padding:2px;border:3px dashed rgba(255,0,0,.5);border-radius:50% / 12px;background:blue;background-clip:content-box;overflow:hidden}</style><div><span>x</span></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var borders, backgrounds, clips int
	for _, item := range list {
		switch item.Kind {
		case DisplayBorder:
			borders++
			if item.Rect != (Rect{W: 30, H: 20}) || item.BorderWidths != ([4]float64{3, 3, 3, 3}) || item.BorderStyles[0] != "dashed" || item.Radii[0] != ([2]float64{12.5, 10}) {
				t.Errorf("border: %+v", item)
			}
		case DisplayBackground:
			if item.Color.B == 255 {
				backgrounds++
				if item.Rect != (Rect{X: 5, Y: 5, W: 20, H: 10}) || item.Radii[0] != ([2]float64{7.5, 5}) {
					t.Errorf("background: %+v", item)
				}
			}
		case DisplayPushClip:
			if item.Rect == (Rect{X: 3, Y: 3, W: 24, H: 14}) {
				clips++
				if item.Radii[0] != ([2]float64{9.5, 7}) {
					t.Errorf("clip: %+v", item)
				}
			}
		}
	}
	if borders != 1 || backgrounds != 1 || clips != 1 {
		t.Fatalf("counts: border %d background %d clip %d", borders, backgrounds, clips)
	}
}

func TestDisplayOutlineOnTop(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;background:blue;outline:3px dashed red;outline-offset:2px}</style><div></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		t.Fatal("empty list")
	}
	item := list[len(list)-1]
	if item.Kind != DisplayBorder || item.Rect != (Rect{X: -5, Y: -5, W: 30, H: 20}) || item.BorderStyles[0] != "dashed" || item.BorderWidths[0] != 3 {
		t.Fatalf("outline: %+v", item)
	}
}

func TestDisplayOutlineRadiusUsesBorderBox(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}div{width:20px;height:10px;border-radius:10px / 5px;outline:2px solid red;outline-offset:3px}</style><div></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	item := list[len(list)-1]
	// The 20x10 border box resolves 10x5 radii; the outline grows by 5px.
	if item.Radii[0] != ([2]float64{15, 10}) {
		t.Fatalf("outline radius: %v", item.Radii[0])
	}
}

func TestDisplayRadiusVerticalPhysicalCorner(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0;writing-mode:vertical-rl}div{width:20px;height:30px;border:2px solid red;border-top-left-radius:8px 4px}</style><div></div>`, Options{Width: 100, Height: 80})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Kind == DisplayBorder && item.BorderWidths[0] == 2 {
			if item.Radii != ([4][2]float64{{8, 4}}) {
				t.Fatalf("physical radii: %v", item.Radii)
			}
			return
		}
	}
	t.Fatal("missing border")
}

func displayItems(t *testing.T, html string, kind DisplayKind) (out []DisplayItem) {
	t.Helper()
	v, _ := view(t, html, Options{Width: 200, Height: 100})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Kind == kind {
			out = append(out, item)
		}
	}
	return out
}

func TestDisplaySquareOutlineStaysSquare(t *testing.T) {
	got := displayItems(t, `<style>div{width:20px;height:10px;outline:2px solid red;outline-offset:3px}</style><div></div>`, DisplayBorder)
	if len(got) != 1 || got[0].Radii != ([4][2]float64{}) {
		t.Fatalf("outline: %+v", got)
	}
}

// Only the real start and end of a split inline box are rounded.
func TestDisplaySplitInlineRadius(t *testing.T) {
	got := displayItems(t, `<style>span{border:1px solid red;border-radius:4px}</style><span>a<br>b<br>c</span>`, DisplayBorder)
	if len(got) != 3 {
		t.Fatalf("%d borders, want 3", len(got))
	}
	r := [2]float64{4, 4}
	for i, want := range [3][4][2]float64{{topLeft: r, bottomLeft: r}, {}, {topRight: r, bottomRight: r}} {
		if got[i].Radii != want {
			t.Errorf("part %d: %v, want %v", i, got[i].Radii, want)
		}
	}
}

// Square clips become one; a rounded one stays apart, and a clip that two
// boxes share is not repeated.
func TestDisplayNestedClips(t *testing.T) {
	const style = `<style>html,body{margin:0}div{overflow:hidden}#a{width:50px}#b{width:80px}#r{width:40px;height:20px;border-radius:5px}#s{width:30px}</style>`
	got := displayItems(t, style+`<div id=a><div id=b>x</div></div>`, DisplayPushClip)
	if len(got) != 1 || got[0].Rect.W != 50 {
		t.Errorf("square: %+v", got)
	}
	got = displayItems(t, style+`<div id=a><div id=r>x<div id=s>y</div></div></div>`, DisplayPushClip)
	if len(got) != 3 || got[0].Radii != ([4][2]float64{}) || got[1].Radii[0] != ([2]float64{5, 5}) || got[2].Rect.W != 30 {
		t.Errorf("rounded: %+v", got)
	}
}
