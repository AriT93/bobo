package paint

import (
	"context"
	"image/color"
	"testing"
)

func TestGroupCompositesOverlappingChildrenOnce(t *testing.T) {
	s, err := NewSurface(2, 1, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.PushGroup(.5); err != nil {
		t.Fatal(err)
	}
	p := NewPath(4)
	_ = p.MoveTo(0, 0)
	_ = p.LineTo(2, 0)
	_ = p.LineTo(2, 1)
	_ = p.LineTo(0, 1)
	_ = p.Close()
	for _, c := range []color.NRGBA{{R: 255, A: 255}, {B: 255, A: 255}} {
		if err := s.Fill(ctx, p, c, NonZero, Identity); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PopGroup(); err != nil {
		t.Fatal(err)
	}
	got := s.Pixels()
	if got[0] != 0 || got[2] != 128 || got[3] != 128 {
		t.Fatalf("overlap pixel = %v", got[:4])
	}
}

func TestGroupBoundsAndLimit(t *testing.T) {
	s, err := NewSurface(2048, 2048, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if err := s.PushGroup(.5, ImageRect{X: 1, Y: 1, W: 2, H: 2}); err != nil {
			t.Fatalf("push %d: %v", i, err)
		}
	}
	if err := s.PushGroup(.5); err != ErrLimit {
		t.Fatalf("depth limit: %v", err)
	}
	for i := 0; i < 1000; i++ {
		if err := s.PopGroup(); err != nil {
			t.Fatalf("pop %d: %v", i, err)
		}
	}
	for i := 0; i < 4; i++ {
		if err := s.PushGroup(.5); err != nil {
			t.Fatalf("large push %d: %v", i, err)
		}
	}
	if err := s.PushGroup(.5); err != ErrLimit {
		t.Fatalf("full layer limit: %v", err)
	}
}
