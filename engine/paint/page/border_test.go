package page

import (
	"context"
	"image/color"
	"math"
	"testing"
	"time"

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

func drawBox(t *testing.T, size int, item layout.DisplayItem) func(x, y int) color.NRGBA {
	t.Helper()
	s, err := paint.NewSurface(size, size, paint.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	item.Kind = layout.DisplayBorder
	if err := Draw(context.Background(), s, []layout.DisplayItem{item}); err != nil {
		t.Fatal(err)
	}
	return func(x, y int) color.NRGBA {
		p := s.Pixels()[(y*size+x)*4:]
		return color.NRGBA{R: p[0], G: p[1], B: p[2], A: p[3]}
	}
}

func fourSides[T any](v T) [4]T { return [4]T{v, v, v, v} }

var (
	white = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	red   = color.NRGBA{R: 255, A: 255}
	blue  = color.NRGBA{B: 255, A: 255}
)

// The ring of radius 30 and width 4 passes (9,9) to (11,11), inside the
// square inner box that starts at (4,4). Both sides reach there.
func TestRoundedSidesLeaveNoHole(t *testing.T) {
	at := drawBox(t, 100, layout.DisplayItem{Rect: layout.Rect{W: 100, H: 100}, Radii: fourSides([2]float64{30, 30}),
		BorderWidths: fourSides(4.0), BorderStyles: fourSides("solid"), BorderColors: [4]color.NRGBA{red, blue, red, blue}})
	if got := at(12, 8); got != red {
		t.Errorf("top part of the corner = %v", got)
	}
	if got := at(8, 12); got != blue {
		t.Errorf("left part of the corner = %v", got)
	}
}

// Dashes of two colors follow the curve too: the outer corner stays empty.
func TestDashedSidesFollowTheCurve(t *testing.T) {
	at := drawBox(t, 100, layout.DisplayItem{Rect: layout.Rect{W: 100, H: 100}, Radii: fourSides([2]float64{40, 40}),
		BorderWidths: [4]float64{4, 6, 4, 6}, BorderStyles: fourSides("dashed"), BorderColors: [4]color.NRGBA{red, blue, red, blue}})
	seen := map[color.NRGBA]bool{}
	for y := range 100 {
		for x := range 100 {
			if x+y < 20 && at(x, y) != white { // the curve passes (12,12)
				t.Fatalf("mark outside the curve at %d,%d", x, y)
			}
			seen[at(x, y)] = true
		}
	}
	if !seen[red] || !seen[blue] {
		t.Error("a color is missing")
	}
}

// Sides that look alike meet without a seam: the diagonal pixels are full.
func TestBorderJoinsHaveNoSeam(t *testing.T) {
	for _, style := range []string{"double", "inset", "outset", "groove", "ridge"} {
		at := drawBox(t, 60, layout.DisplayItem{Rect: layout.Rect{W: 60, H: 60}, BorderWidths: fourSides(9.0), BorderStyles: fourSides(style), BorderColors: fourSides(red)})
		// top left and bottom right corners: one shade each; the outer 3px
		// belong to one stripe in every style
		for i := range 3 {
			if got, want := at(i, i), at(i, 0+i+20); got != want {
				t.Errorf("%s: corner pixel %d = %v, side %v", style, i, got, want)
			}
		}
	}
}

// A 3px dashed border of a 60px box has dashes of 6px: each corner is filled,
// and the pattern is the same from both ends.
func TestDashesFillCorners(t *testing.T) {
	for _, style := range []string{"dashed", "dotted"} {
		at := drawBox(t, 60, layout.DisplayItem{Rect: layout.Rect{W: 60, H: 60}, BorderWidths: fourSides(3.0), BorderStyles: fourSides(style), BorderColors: fourSides(color.NRGBA{R: 255, A: 128})})
		gaps := 0
		for i := range 60 {
			if !near(at(i, 1), at(59-i, 1)) || !near(at(i, 1), at(1, i)) || !near(at(i, 1), at(i, 58)) {
				t.Errorf("%s: pixel %d is not symmetric", style, i)
			}
			if at(i, 1) == white {
				gaps++
			}
		}
		// The mark in the corner is drawn once: half red on white.
		if got := at(1, 1); got.R != 255 || got.G < 126 || got.G > 128 {
			t.Errorf("%s: corner = %v", style, got)
		}
		if gaps < 10 || gaps > 30 {
			t.Errorf("%s: %d empty pixels", style, gaps)
		}
	}
}

// near allows for the rounding of partly covered pixels.
func near(a, b color.NRGBA) bool {
	return max(a.G, b.G)-min(a.G, b.G) <= 2 && max(a.B, b.B)-min(a.B, b.B) <= 2
}

func TestHostileBorders(t *testing.T) {
	for _, style := range []string{"dashed", "dotted", "double", "groove"} {
		for _, width := range []float64{0.001, 1, 5, 1e9, math.Inf(1), math.NaN()} {
			for _, radius := range []float64{0, 1e-9, 5e5} {
				s, err := paint.NewSurface(50, 50, paint.Limits{})
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				_ = Draw(context.Background(), s, []layout.DisplayItem{{Kind: layout.DisplayBorder, Rect: layout.Rect{W: 9e5, H: 9e5}, Radii: fourSides([2]float64{radius, radius}),
					BorderWidths: [4]float64{width, 2, width, width}, BorderStyles: fourSides(style), BorderColors: fourSides(red)}})
				if d := time.Since(start); d > 2*time.Second {
					t.Errorf("%s %v %v took %v", style, width, radius, d)
				}
			}
		}
	}
}
