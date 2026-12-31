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

func TestCSSBackgroundImagesRequestedOnlyForPaintedBoxes(t *testing.T) {
	src := `<style>html{background-image:url(root.png)}body{margin:0}div::before{content:"x";background-image:url(pseudo.png)}.hidden{display:none;background-image:url(hidden.png)}</style><div></div><div class="hidden"></div>`
	files := map[string]string{}
	for _, name := range []string{"root.png", "pseudo.png", "hidden.png"} {
		files[imageBase+name] = imageFile(t)
	}
	h := &host{files: files}
	o := laidOut
	o.heavy = true
	o.paintImages = true
	o.url = imageBase + "page.html"
	p := open(t, h, src, o).settle()
	h.mu.Lock()
	before := len(h.asks)
	h.mu.Unlock()
	if before != 0 {
		t.Fatalf("text-only load made %d requests", before)
	}
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error { _, err := p.DisplayList(); done <- err; return nil })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	p.settle()
	p.Loop.Post(js.SourceUser, func() error {
		list, err := p.DisplayList()
		if err == nil {
			pictures := 0
			for _, item := range list {
				if item.Kind == layout.DisplayImage && item.Picture != nil {
					pictures++
				}
			}
			if pictures != 2 {
				err = fmt.Errorf("painted CSS pictures = %d, want 2", pictures)
			}
		}
		done <- err
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	asks := append([]Request(nil), h.asks...)
	h.mu.Unlock()
	if len(asks) != 2 {
		t.Fatalf("requests = %+v, want root and pseudo", asks)
	}
	for _, req := range asks {
		if req.Mode != "no-cors" || req.Destination != "image" || req.Credentials != "include" || req.URL == imageBase+"hidden.png" {
			t.Fatalf("CSS image request = %+v", req)
		}
	}
}

func TestCSSImageAddresses(t *testing.T) {
	h := &host{files: map[string]string{
		imageBase + "css/a.css":      `@import "deep/b.css"; #a{background-image:url(a.png)} #i{--p:url(v.png)} #v{background-image:url(v.png)}`,
		imageBase + "css/deep/b.css": `#b{background-image:url("../b.png")}`,
	}}
	want := map[string]bool{}
	for _, name := range []string{"css/a.png", "css/b.png", "css/v.png", "c.png", "d.png"} {
		h.files[imageBase+name] = imageFile(t)
		want[imageBase+name] = true
	}
	o := laidOut
	o.heavy, o.paintImages, o.url = true, true, imageBase+"page.html"
	p := open(t, h, `<link rel=stylesheet href="css/a.css"><style>div{height:5px}#c{background-image:url(c.png)}</style>
<div id=a></div><div id=b></div><div id=c></div><div id=v></div><div style="background-image:url(d.png)"></div><img src="broken.png">`, o).settle()
	draw := func() (pending bool) {
		done := make(chan error, 1)
		p.Loop.Post(js.SourceUser, func() error {
			_, err := p.DisplayList()
			pending = p.PaintPending()
			done <- err
			return nil
		})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		return pending
	}
	if !draw() {
		t.Error("no pictures on their way")
	}
	p.settle()
	if draw() {
		t.Error("pictures still on their way")
	}
	p.settle()
	h.mu.Lock()
	defer h.mu.Unlock()
	broken := 0
	for _, r := range h.asks {
		if r.URL == imageBase+"broken.png" {
			broken++
		}
		delete(want, r.URL)
	}
	if len(want) != 0 || broken != 1 {
		t.Errorf("not requested: %v; the img was requested %d times", want, broken)
	}
}
