package web

import (
	"bytes"
	"fmt"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
	stdimage "image"
	"image/color"
	"image/png"
	"testing"
)

func TestDecodePaintImageBoundsAndPixels(t *testing.T) {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.NRGBA{R: 255, A: 128})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	used := int64(0)
	p, ok := decodePaintImage(b.Bytes(), "image/png", &used)
	if !ok || p.RGBA().Pix[0] != 128 || used != 8 {
		t.Fatalf("decode = %v, %v, used %d", p, ok, used)
	}
	if _, ok := decodePaintImage(b.Bytes()[:len(b.Bytes())-1], "image/png", &used); ok {
		t.Fatal("accepted truncated PNG")
	}
	used = 64 << 20
	if _, ok := decodePaintImage(b.Bytes(), "image/png", &used); ok {
		t.Fatal("exceeded page pixel budget")
	}
	used = -1
	if _, ok := decodePaintImage(b.Bytes(), "image/png", &used); ok {
		t.Fatal("accepted negative page pixel budget")
	}
}

func TestPaintImageCacheByURL(t *testing.T) {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, 1, 1))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	w := &Window{paintBytes: map[string]paintEncoded{"https://example.test/a.png": {data: b.Bytes(), mime: "image/png"}}}
	a, ok := w.paintImage("https://example.test/a.png", nil)
	if !ok {
		t.Fatal("missing loaded image")
	}
	c, ok := w.paintImage("https://example.test/a.png", nil)
	if !ok || a != c || w.paintUsed != 4 {
		t.Fatalf("cache: %v %v used %d", a, c, w.paintUsed)
	}
}

func FuzzDecodePaintImage(f *testing.F) {
	f.Add([]byte("not an image"))
	f.Fuzz(func(t *testing.T, b []byte) {
		used := int64(0)
		_, _ = decodePaintImage(b, "image/png", &used)
		if used < 0 || used > 64<<20 {
			t.Fatalf("decoded budget = %d", used)
		}
	})
}

func TestPageDisplayListUsesSelectedLoadedImage(t *testing.T) {
	h := &host{files: map[string]string{imageBase + "a.png": imageFile(t)}}
	o := laidOut
	o.heavy = true
	o.paintImages = true
	p := open(t, h, `<style>body{margin:0}img{width:20px;height:10px}</style><picture><source srcset="a.png"><img src="missing.png"></picture>`, o).settle()
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		list, err := p.DisplayList()
		if err != nil {
			done <- err
			return nil
		}
		found := false
		for _, it := range list {
			if it.Kind == layout.DisplayImage && it.Picture != nil {
				found = true
			}
		}
		if !found {
			done <- fmt.Errorf("selected image absent from display list")
		} else {
			done <- nil
		}
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	count := len(h.asks)
	h.mu.Unlock()
	if count != 1 {
		t.Fatalf("display list made %d image requests, want 1 existing request", count)
	}
}
