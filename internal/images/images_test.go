package images

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, 0, color.RGBA{255, 0, 0, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGetDataURLScales(t *testing.T) {
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(t, 400, 200))
	img, err := (&Fetcher{}).Get(context.Background(), src, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if img.W != 100 || img.H != 50 {
		t.Errorf("scaled to %dx%d", img.W, img.H)
	}
	if _, err := png.Decode(bytes.NewReader(img.PNG)); err != nil {
		t.Errorf("output is not PNG: %v", err)
	}
}

func TestTinyImagesSkipped(t *testing.T) {
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(t, 1, 1))
	if _, err := (&Fetcher{}).Get(context.Background(), src, "", 100); err != ErrTooSmall {
		t.Errorf("want ErrTooSmall, got %v", err)
	}
}
