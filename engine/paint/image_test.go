package paint

import (
	"context"
	"errors"
	"image"
	"math"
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

func TestDrawImageFractionalCoverageAndClip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Pix = []byte{255, 0, 0, 255}
	s, _ := NewSurface(2, 1, Limits{})
	if err := s.PushClipRect(context.Background(), 0, 0, 0.75, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.DrawImage(context.Background(), img, ImageRect{W: 1, H: 1}, ImageRect{X: 0.25, W: 1, H: 1}, Identity, SamplingNearest); err != nil {
		t.Fatal(err)
	}
	if got := s.Pixels()[3]; got != 128 {
		t.Fatalf("alpha = %d, want 128", got)
	}
}

func TestDrawImageRejectsInvalidRectangleFields(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	for _, invalid := range []float64{math.NaN(), math.Inf(1), 1e20} {
		for field := 0; field < 8; field++ {
			src, dst := ImageRect{W: 1, H: 1}, ImageRect{W: 1, H: 1}
			fields := []*float64{&src.X, &src.Y, &src.W, &src.H, &dst.X, &dst.Y, &dst.W, &dst.H}
			*fields[field] = invalid
			s, _ := NewSurface(1, 1, Limits{})
			if err := s.DrawImage(context.Background(), img, src, dst, Identity, SamplingNearest); !errors.Is(err, ErrCoordinate) {
				t.Fatalf("field %d value %g: %v", field, invalid, err)
			}
		}
	}
}

func TestDrawImageSourceDoesNotBleed(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Pix = []byte{255, 0, 0, 255, 0, 0, 255, 255}
	s, _ := NewSurface(3, 1, Limits{})
	if err := s.DrawImage(context.Background(), img, ImageRect{W: 1, H: 1}, ImageRect{W: 3, H: 1}, Identity, SamplingGood); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if s.Pixels()[i*4+2] != 0 {
			t.Fatalf("blue bleed at %d: %v", i, s.Pixels())
		}
	}
}

func TestDrawImageTiledSubpixelAverage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Pix = []byte{255, 0, 0, 255, 0, 0, 255, 255}
	s, _ := NewSurface(1, 1, Limits{MaxWork: 100})
	err := s.DrawImageTiled(context.Background(), img, ImageRect{W: 2, H: 1}, ImageRect{W: .25, H: 1}, .25, 0, ImageRect{W: 1, H: 1}, SamplingGood)
	if err != nil {
		t.Fatal(err)
	}
	if p := s.Pixels(); p[0] != 128 || p[2] != 128 || p[3] != 255 {
		t.Fatalf("average = %v, want [128 0 128 255]", p)
	}
}

func TestDrawImageMaskCoverage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Pix = []byte{255, 0, 0, 255}
	s, _ := NewSurface(1, 1, Limits{})
	if err := s.PushClipPath(context.Background(), rectangle(t, 0, 0, .5, 1), NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if err := s.DrawImage(context.Background(), img, ImageRect{W: 1, H: 1}, ImageRect{W: 1, H: 1}, Identity, SamplingNearest); err != nil {
		t.Fatal(err)
	}
	if got := s.Pixels()[3]; got != 128 {
		t.Fatalf("mask alpha = %d, want 128", got)
	}
}

func FuzzDrawImage(f *testing.F) {
	f.Add(float64(.25), float64(2), float64(1))
	f.Fuzz(func(t *testing.T, x, w, scale float64) {
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		s, _ := NewSurface(4, 4, Limits{MaxWork: 10000})
		_ = s.DrawImage(context.Background(), img, ImageRect{W: 2, H: 2}, ImageRect{X: x, W: w, H: 2}, Affine{A: scale, D: scale}, SamplingGood)
	})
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
