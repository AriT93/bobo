package render

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/net/html"
)

func renderSource(t *testing.T, src string, opts Options) *Doc {
	t.Helper()
	n, err := html.Parse(strings.NewReader(`<pre class="bobo-source" data-lang="Go"><code class="language-go">` +
		html.EscapeString(src) + `</code></pre>`))
	if err != nil {
		t.Fatal(err)
	}
	opts.Document = true
	return Render(n, opts)
}

func TestSourceListingGutterAndWrap(t *testing.T) {
	src := "package main\n\n// " + strings.Repeat("x", 30) + "\n\tfunc f() {}\n" +
		strings.Repeat("\n", 7) + "var z = 1\n"
	doc := renderSource(t, src, Options{Width: 24})
	want := []string{
		" 1 │ package main",
		" 2 │",
		" 3 │ // xxxxxxxxxxxxxxxx",
		"   ┆ xxxxxxxxxxxxxx",
		" 4 │     func f() {}",
	}
	for i, w := range want {
		if doc.Plain[i] != w {
			t.Errorf("line %d = %q, want %q", i, doc.Plain[i], w)
		}
	}
	if last := doc.Plain[len(doc.Plain)-1]; last != "12 │ var z = 1" {
		t.Errorf("last line = %q", last)
	}
}

func TestSourceListingColor(t *testing.T) {
	doc := renderSource(t, "package main\nfunc main() {}\n", Options{Width: 40, Color: true, Profile: colorprofile.TrueColor})
	if len(doc.Lines) < 2 || !strings.Contains(doc.Lines[0], "\x1b[") {
		t.Fatalf("want ANSI color, got %q", doc.Lines)
	}
	for i, line := range doc.Lines {
		if got := ansi.Strip(line); got != doc.Plain[i] {
			t.Errorf("styled line %d strips to %q, plain is %q", i, got, doc.Plain[i])
		}
	}
}
