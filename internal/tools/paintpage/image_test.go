package main

import (
	"github.com/AriT93/bobo/engine/web"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestImageRefStaysBelowHTMLDirectory(t *testing.T) {
	base := "/tmp/eng/343/site"
	for _, tc := range []struct {
		ref  string
		css  bool
		want string
	}{
		{"images/a.png", false, "images/a.png"},
		{"../secret.png", false, ""},
		{"/tmp/eng/343/site/a.png", false, ""},
		{"https://example.test/a.png", false, ""},
		{"file:///tmp/eng/343/site/a.png", true, "a.png"},
		{"file:///tmp/eng/343/other/a.png", true, ""},
	} {
		if got := localImageRef(base, tc.ref, tc.css); got != tc.want {
			t.Errorf("%q css=%v => %q, want %q", tc.ref, tc.css, got, tc.want)
		}
	}
}

func TestLocalImagesRejectSymlinkEscape(t *testing.T) {
	base, err := os.MkdirTemp("/tmp/eng/343", "paintpage-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	outside := filepath.Join(base, "outside.png")
	f, err := os.Create(outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(base, "site")
	if err := os.Mkdir(site, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(site, "escape.png")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "inside.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(site)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	images := localImages{root: root, base: site, cache: make(map[string]*web.PaintPicture)}
	if _, ok := images.picture("escape.png", nil); ok {
		t.Fatal("followed symlink outside HTML directory")
	}
	p, ok := images.picture("inside.png", nil)
	if !ok {
		t.Fatal("failed to load image inside HTML directory")
	}
	w, h := p.NaturalSize()
	if w != 1 || h != 1 {
		t.Fatalf("size = %g x %g", w, h)
	}
}
