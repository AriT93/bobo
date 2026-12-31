package paint

import (
	"context"
	"image"
	"testing"
)

func TestDrawImageNearestClipAndAlpha(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Pix = []byte{64, 0, 0, 128, 0, 0, 0, 0}
	s, err := NewSurface(2, 1, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.PushClipRect(context.Background(), 0, 0, 1, 1); err != nil {
		t.Fatal(err)
	}
	err = s.DrawImage(context.Background(), img, ImageRect{0, 0, 2, 1}, ImageRect{0, 0, 2, 1}, Identity, SamplingNearest)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Pixels()
	if got[0] != 64 || got[3] != 128 || got[4] != 0 || got[7] != 0 {
		t.Fatalf("pixels %v", got)
	}
}

func TestDrawImageBoxMinificationStaysOpaque(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+3] = 255, 255
	}
	s, _ := NewSurface(1, 1, Limits{})
	if err := s.DrawImage(context.Background(), img, ImageRect{0, 0, 8, 8}, ImageRect{0, 0, 1, 1}, Identity, SamplingGood); err != nil {
		t.Fatal(err)
	}
	if p := s.Pixels(); p[0] != 255 || p[3] != 255 {
		t.Fatalf("pixel %v", p)
	}
}
