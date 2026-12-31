package paint

import (
	"context"
	"image/color"
	"math"
	"testing"
)

func blurred(t *testing.T, w, h int, r [4]float64, radius float64) *Surface {
	t.Helper()
	s, err := NewSurface(w, h, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BlurPath(context.Background(), rectangle(t, r[0], r[1], r[2], r[3]), NonZero, color.NRGBA{A: 255}, radius, Identity); err != nil {
		t.Fatal(err)
	}
	return s
}

// A blurred rectangle is the product of two differences of the Gaussian's
// integral: Φ((x-x0)/σ) - Φ((x-x1)/σ), and the same for y.
func TestBlurPathMatchesGaussian(t *testing.T) {
	phi := func(x, sigma float64) float64 { return (1 + math.Erf(x/(sigma*math.Sqrt2))) / 2 }
	for _, radius := range []float64{2, 4, 7, 9, 13, 30, 61, 200} {
		// partly off the surface: what is outside counts
		r := [4]float64{-40, 20, 90, 160}
		s := blurred(t, 200, 200, r, radius)
		worst := 0.0
		for y := range 200 {
			for x := range 200 {
				fx, fy, sigma := float64(x)+.5, float64(y)+.5, radius/2
				want := 255 * (phi(fx-r[0], sigma) - phi(fx-r[2], sigma)) * (phi(fy-r[1], sigma) - phi(fy-r[3], sigma))
				worst = max(worst, math.Abs(float64(s.Pixels()[(y*200+x)*4+3])-want))
			}
		}
		t.Logf("radius %v: off by %.2f", radius, worst)
		if worst > 2 {
			t.Errorf("radius %v: off by %.2f of 255", radius, worst)
		}
	}
}

func TestBlurPathHugeRadius(t *testing.T) {
	s := blurred(t, 1000, 1000, [4]float64{0, 0, 1000, 1000}, 5000)
	// σ = 2500 over 1000px: (2Φ(0.2)-1)² = 2.5% of 255 in the middle
	if a := s.Pixels()[(500*1000+500)*4+3]; a < 5 || a > 8 {
		t.Errorf("alpha %d", a)
	}
	if used := defaultMaxWork - s.RemainingWork(); used > 10_000_000 {
		t.Errorf("used %d work for a million pixels", used)
	}
	for _, radius := range []float64{math.NaN(), math.Inf(1), -1, 1e9} {
		if err := s.BlurPath(context.Background(), rectangle(t, 0, 0, 9, 9), NonZero, color.NRGBA{A: 255}, radius, Identity); err != ErrCoordinate {
			t.Errorf("radius %v: %v", radius, err)
		}
	}
}
