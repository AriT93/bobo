package images

import (
	"context"
	"errors"
	"testing"
)

func TestSVGSize(t *testing.T) {
	for _, tc := range []struct {
		svg  string
		w, h int
	}{
		{`<svg/>`, 1024, 1024},
		{`<svg width="80px" viewBox="0 0 4 2"/>`, 80, 40},
		{`<svg viewBox="0,0,8000,4000"/>`, 4096, 2048},
	} {
		w, h, ok := SVGSize([]byte(tc.svg))
		if !ok || w != tc.w || h != tc.h {
			t.Error(tc.svg, w, h)
		}
	}
}

func TestSVGDataURL(t *testing.T) {
	f := Fetcher{}
	src := "data:image/svg+xml,%3Csvg%20width%3D%2280%22%2F%3E"
	if _, err := f.Get(t.Context(), src, "", 80); err == nil {
		t.Fatal("expected unavailable rasterizer")
	}
	f.Rasterize = func(_ context.Context, data []byte) ([]byte, error) {
		if string(data) != `<svg width="80"/>` {
			return nil, errors.New("wrong input")
		}
		return pngBytes(t, 80, 40), nil
	}
	img, err := f.GetFit(t.Context(), src, "", 60, 20)
	if err != nil || img.W != 40 || img.H != 20 {
		t.Fatal(img, err)
	}
}
