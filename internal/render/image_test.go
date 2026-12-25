package render

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func parse(t *testing.T, s string) *html.Node {
	t.Helper()
	n, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImageRefsAndFallback(t *testing.T) {
	base, _ := url.Parse("https://ex.test/a/")
	doc := parse(t, `<p>x</p><img src="i.png" alt="cat">`+
		`<img src="data:image/gif;base64,R0lGOD" data-src="/lazy.jpg" alt="lazy">`+
		`<img src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='1' height='1'/%3E" data-src="/lazy-svg.jpg" alt="svg placeholder">`+
		`<img src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='40' height='40'/%3E" alt="inline svg">`+
		`<img srcset="/s1.png 1x, /s2.png 2x">`)
	d := Render(doc, Options{Width: 60, Base: base})
	want := []string{"https://ex.test/a/i.png", "https://ex.test/lazy.jpg", "https://ex.test/lazy-svg.jpg",
		"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='40' height='40'/%3E", "https://ex.test/s1.png"}
	if len(d.Images) != len(want) {
		t.Fatalf("images: %+v", d.Images)
	}
	for i, w := range want {
		if d.Images[i].URL != w {
			t.Errorf("image %d: %s want %s", i, d.Images[i].URL, w)
		}
	}
	if !strings.Contains(strings.Join(d.Plain, "\n"), "[img: cat]") {
		t.Error("alt text fallback missing without an ImageFunc")
	}
}

func TestImageBlock(t *testing.T) {
	doc := parse(t, `<p>before</p><img src="https://ex.test/i.png" alt="cat"><p>after</p>`)
	var gotCols int
	d := Render(doc, Options{Width: 40, Image: func(u string, maxCols int) ([]string, bool) {
		gotCols = maxCols
		return []string{"IMG0", "IMG1"}, true
	}})
	joined := strings.Join(d.Lines, "\n")
	if !strings.Contains(joined, "IMG0\nIMG1") || strings.Contains(joined, "[img: cat]") {
		t.Errorf("image lines not emitted as a block:\n%s", joined)
	}
	if gotCols != 40 {
		t.Errorf("maxCols = %d", gotCols)
	}
	if len(d.Lines) != len(d.Plain) {
		t.Errorf("Lines/Plain length mismatch %d/%d", len(d.Lines), len(d.Plain))
	}
	if !strings.Contains(strings.Join(d.Plain, "\n"), "[img: cat]") {
		t.Error("plain text should keep alt text for search")
	}
}

func TestImageFuncDeclineFallsBack(t *testing.T) {
	doc := parse(t, `<img src="https://ex.test/i.png" alt="dog">`)
	d := Render(doc, Options{Width: 40, Image: func(string, int) ([]string, bool) { return nil, false }})
	if !strings.Contains(strings.Join(d.Plain, "\n"), "[img: dog]") {
		t.Errorf("fallback missing: %q", d.Plain)
	}
}

func TestImageBlockAtEndKeepsAllRows(t *testing.T) {
	doc := parse(t, `<p>before</p><img src="https://ex.test/i.png">`)
	d := Render(doc, Options{Width: 40, Image: func(string, int) ([]string, bool) {
		return []string{"IMG0", "IMG1", "IMG2"}, true
	}})
	if got := strings.Join(d.Lines, "\n"); !strings.HasSuffix(got, "IMG0\nIMG1\nIMG2") {
		t.Errorf("trailing image rows trimmed:\n%s", got)
	}
}
