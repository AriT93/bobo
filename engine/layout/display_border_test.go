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
