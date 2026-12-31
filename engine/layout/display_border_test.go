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
