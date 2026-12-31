package paint

import (
	"context"
	"image"
	"testing"
)

// A repeated image that is made smaller averages its pixels, as one that is not
// repeated does.
func TestDrawImageTiledDownscale(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 80, 80))
	for i := range img.Pix {
		img.Pix[i] = 255
		if p := i / 4; i%4 != 3 && (p%80)%8 != 0 { // one white column in eight
			img.Pix[i] = 0
		}
	}
	s, err := NewSurface(20, 20, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DrawImageTiled(context.Background(), img, ImageRect{W: 80, H: 80}, ImageRect{W: 10, H: 10}, 10, 10, ImageRect{W: 20, H: 20}, SamplingGood); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(s.Pixels()); i += 4 {
		if c := s.Pixels()[i]; c < 31 || c > 33 {
			t.Fatalf("pixel %d is %d, want 32", i/4, c)
		}
	}
}
