package docs

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/url"
	"strings"
	"testing"
)

func TestImageDetection(t *testing.T) {
	for _, ext := range []string{"png", "jpg", "jpeg", "gif", "webp", "svg", "avif", "tiff"} {
		name := "photo." + strings.ToUpper(ext)
		if !ReadableFilename(name) || Detect("https://example.org/"+name+"?a", "application/octet-stream") != Image {
			t.Error(name)
		}
	}
	for _, media := range []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml; charset=utf-8", "image/heic"} {
		if Detect("https://example.org/a", media) != Image {
			t.Error(media)
		}
	}
}

func TestImageDocument(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var pngData, jpegData, gifData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegData, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifData, img, nil); err != nil {
		t.Fatal(err)
	}
	// A single black pixel encoded with cwebp -lossless.
	webp, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA4AAAAvAAAAAAcQEf0PRET/Aw==")
	if err != nil {
		t.Fatal(err)
	}
	for format, data := range map[string][]byte{"PNG": pngData.Bytes(), "JPEG": jpegData.Bytes(), "GIF": gifData.Bytes(), "WEBP": webp} {
		html, info, err := Load(Image, data, &url.URL{Scheme: "file", Path: "/a&b.png"})
		if err != nil || info.Meta.Picture == nil || !strings.Contains(html, "a&amp;b.png · "+format+" · 1 × 1 px") || strings.Contains(html, string(data)) {
			t.Errorf("%s: %s %v", format, html, err)
		}
	}
	html, meta, err := ImageDocument([]byte("unknown"), nil, "image/avif")
	if err != nil || meta.Picture != nil || !strings.Contains(html, "AVIF · 7 bytes") {
		t.Fatal(html, err)
	}
}
