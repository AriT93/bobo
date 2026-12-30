package web

import (
	"bytes"
	"encoding/binary"
	stdimage "image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/css/sheet"
)

func TestImageHeader(t *testing.T) {
	comments := strings.Repeat("/*x*/", 200_000)
	if got := sourceSize("30px"+comments, sheet.Environment{Width: 1000}, nil); got != 30 {
		t.Fatalf("large sizes value: %g", got)
	}
	for _, encode := range []func(io.Writer, stdimage.Image) error{png.Encode, func(w io.Writer, i stdimage.Image) error { return jpeg.Encode(w, i, nil) }, func(w io.Writer, i stdimage.Image) error { return gif.Encode(w, i, nil) }} {
		var b bytes.Buffer
		if err := encode(&b, stdimage.NewRGBA(stdimage.Rect(0, 0, 12, 7))); err != nil {
			t.Fatal(err)
		}
		if x, y := imageHeader(b.Bytes(), ""); x != 12 || y != 7 {
			t.Fatal(x, y)
		}
	}
	for _, tc := range []struct {
		s      string
		width  int
		height int
	}{
		{`<svg width="12px" height="7"/>`, 12, 7},
		{`<svg width="1in" height="2.54cm"/>`, 96, 96},
		{`<svg width="25.4mm" height="101.6Q"/>`, 96, 96},
		{`<svg width="72pt" height="6pc"/>`, 96, 96},
		{`<svg width="1e2PX" height="1E2px"/>`, 100, 100},
		{`<svg viewBox="0 0 12 7"/>`, 257, 150},
		{`<svg height="7" viewBox="0,0,24,14"/>`, 12, 7},
		{`<svg width="0" height="50" viewBox="0 0 600 200"/>`, 0, 50},
		{`<svg width="0" viewBox="0 0 600 200"/>`, 0, 0},
	} {
		if x, y := imageHeader([]byte(tc.s), "image/svg+xml"); x != tc.width || y != tc.height {
			t.Fatalf("%q: %d %d", tc.s, x, y)
		}
	}
	for _, s := range []string{`<svg>`, `<!DOCTYPE svg [<!ENTITY a "abc">]><svg>&a;</svg>`, "<svg>" + strings.Repeat("<g>", 100) + strings.Repeat("</g>", 100) + "</svg>", "GIF89a", "\x89PNG\r\n\x1a\n\xff\xff\xff\xffIHDR", "RIFF\xff\xff\xff\xffWEBPVP8L\xff\xff\xff\xff12345"} {
		if x, y := imageHeader([]byte(s), "image/svg+xml"); x != 0 || y != 0 {
			t.Fatal(x, y)
		}
	}
	for _, s := range []string{`10em`, `10rem`, `10ex`, `10vw`} {
		if _, ok := svgIntrinsicLength(s); ok {
			t.Fatal("accepted non-intrinsic SVG length", s)
		}
	}
	for _, s := range []string{`1em`, `0x10`, `inf`, `nan`} {
		if _, ok := svgIntrinsicLength(s); ok {
			t.Fatal("accepted malformed or non-intrinsic SVG length", s)
		}
	}
	if got, ok := svgIntrinsicLength(`1e2px`); !ok || got != 100 {
		t.Fatal("exponent SVG length", got, ok)
	}
	if _, ok := svgIntrinsicLength(strings.Repeat("1", 1<<20)); ok {
		t.Fatal("accepted oversized SVG length")
	}
	if x, y := imageHeader([]byte(`<svg width="99999999"/>`), "image/svg+xml"); x != 0 || y != 0 {
		t.Fatal("accepted oversized SVG intrinsic dimension", x, y)
	}
	bmp := make([]byte, 64)
	copy(bmp, "BM")
	le := binary.LittleEndian
	le.PutUint32(bmp[2:], 64)
	le.PutUint32(bmp[10:], 54)
	le.PutUint32(bmp[14:], 40)
	le.PutUint32(bmp[18:], 12)
	le.PutUint32(bmp[22:], 7)
	bmp[26] = 1
	ico := make([]byte, 62)
	copy(ico, []byte{0, 0, 1, 0, 1, 0, 12, 7})
	ico[14], ico[18] = 40, 22
	ico[22], ico[26], ico[30], ico[34] = 40, 12, 14, 1
	webp := []byte("RIFF\x11\x00\x00\x00WEBPVP8L\x05\x00\x00\x00\x2f1234")
	le.PutUint32(webp[21:], 11|6<<14)
	for _, b := range [][]byte{bmp, ico, webp} {
		if x, y := imageHeader(b, ""); x != 12 || y != 7 {
			t.Fatal(x, y)
		}
		if x, y := imageHeader(b[:len(b)-1], ""); x != 0 || y != 0 {
			t.Fatal(x, y)
		}
	}
}

func FuzzImageHeader(f *testing.F) {
	for _, s := range []string{"BM", "GIF89a", "\xff\xd8", "\x89PNG\r\n\x1a\n", "\x00\x00\x01\x00", "RIFF0000WEBPVP8L", "<svg width='2'/>"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		w, h := imageHeader(b, "image/svg+xml")
		if w < 0 || h < 0 || w > 65535 || h > 65535 || (w == 0) != (h == 0) {
			t.Fatal(w, h)
		}
	})
}
