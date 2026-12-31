package paint

import (
	"context"
	"image/color"
	"math"
	"testing"
)

func TestBlurPathRectangleGaussianProfile(t *testing.T) {
	s, _ := NewSurface(64, 48, Limits{})
	p := NewPath(8)
	_ = p.MoveTo(20, 10)
	_ = p.LineTo(40, 10)
	_ = p.LineTo(40, 38)
	_ = p.LineTo(20, 38)
	_ = p.Close()
	if err := s.BlurPath(context.Background(), p, NonZero, color.NRGBA{A: 255, R: 255}, 4); err != nil {
		t.Fatal(err)
	}
	// A half-plane beginning at x=20, with σ=4/2, has coverage
	// Φ((x+0.5-20)/σ). The opposite edge and y edges are >4σ away.
	for x := 16; x <= 24; x++ {
		want := 255 * (1 + math.Erf((float64(x)+.5-20)/(2*math.Sqrt2))) / 2
		got := float64(s.Pixels()[(24*64+x)*4+3])
		if math.Abs(got-want) > 2 {
			t.Errorf("x=%d: alpha=%g want %.2f", x, got, want)
		}
	}
}

func TestBlurPathExcessiveRadius(t *testing.T) {
	s, _ := NewSurface(10, 10, Limits{})
	p := NewPath(8)
	_ = p.MoveTo(2, 2)
	_ = p.LineTo(8, 2)
	_ = p.LineTo(8, 8)
	_ = p.Close()
	if err := s.BlurPath(context.Background(), p, NonZero, color.NRGBA{A: 255}, 5000); err != ErrLimit {
		t.Fatalf("5000px blur: %v", err)
	}
}
