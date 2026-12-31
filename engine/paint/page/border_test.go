package page

import (
	"context"
	"image/color"
	"testing"

	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
)

func TestRoundedBorderPixels(t *testing.T) {
	s, err := paint.NewSurface(30, 30, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	red := color.NRGBA{R: 255, A: 255}
	border := layout.DisplayItem{Kind: layout.DisplayBorder, Rect: layout.Rect{X: 5, Y: 5, W: 20, H: 20}, BorderWidths: [4]float64{3, 3, 3, 3}, BorderStyles: [4]string{"solid", "solid", "solid", "solid"}, BorderColors: [4]color.NRGBA{red, red, red, red}, Radii: [4][2]float64{{8, 8}, {8, 8}, {8, 8}, {8, 8}}}
	if err := Draw(context.Background(), s, []layout.DisplayItem{border}); err != nil {
		t.Fatal(err)
	}
	check := func(x, y int, want [4]byte) {
		t.Helper()
		i := (y*30 + x) * 4
		if got := [4]byte(s.Pixels()[i : i+4]); got != want {
			t.Errorf("pixel (%d,%d) = %v, want %v", x, y, got, want)
		}
	}
	// Radius 8 leaves the 5,5 corner clear; the 3px ring covers top center,
	// while the 14px inner box leaves the center white.
	check(5, 5, [4]byte{255, 255, 255, 255})
	check(15, 5, [4]byte{255, 0, 0, 255})
	check(15, 15, [4]byte{255, 255, 255, 255})
}

func TestBorderShade(t *testing.T) {
	if got := shadeBorder(color.NRGBA{R: 0, G: 0, B: 0, A: 255}, false); got != (color.NRGBA{R: 84, G: 84, B: 84, A: 255}) {
		t.Fatalf("light black %v", got)
	}
	if got := shadeBorder(color.NRGBA{R: 255, G: 255, B: 255, A: 255}, true); got != (color.NRGBA{R: 171, G: 171, B: 171, A: 255}) {
		t.Fatalf("dark white %v", got)
	}
}
