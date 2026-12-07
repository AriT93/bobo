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

func TestDiffMarkersAttrsAndWhitespace(t *testing.T) {
	markup := `<pre class="bobo-diff" data-lang="plaintext"><span class="bobo-diff-line del" data-old="1" data-new="1"><span class="removed-word">x</span></span>
<span class="bobo-diff-line add" data-old="1" data-new="1"><span class="added-word">y</span></span></pre>`
	n, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatal(err)
	}
	doc := Render(n, Options{Width: 80, Document: true})
	plain := strings.Join(doc.Plain, "\n")
	if !strings.Contains(plain, "−") || !strings.Contains(plain, "+") {
		t.Fatalf("change markers missing: %q", plain)
	}
	ansi := strings.Join(doc.Lines, "\n")
	if !strings.Contains(ansi, "\x1b[9m") || !strings.Contains(ansi, "\x1b[1;4") {
		t.Fatalf("strike/underline missing with color disabled: %q", ansi)
	}
	markup = `<pre class="bobo-diff"><span class="bobo-diff-line del whitespace-only" data-old="1" data-new="1">a  b</span>
<span class="bobo-diff-line add whitespace-only" data-old="1" data-new="1">a b</span></pre>`
	n, _ = html.Parse(strings.NewReader(markup))
	hidden := Render(n, Options{Width: 80, Document: true, HideWhitespace: true})
	if strings.Contains(strings.Join(hidden.Plain, "\n"), "−") || strings.Contains(strings.Join(hidden.Plain, "\n"), "+") {
		t.Fatalf("whitespace pair markers remained: %q", hidden.Plain)
	}
}

func TestProseDiffAttributesWithoutColor(t *testing.T) {
	n, err := html.Parse(strings.NewReader(`<div class="bobo-diff-prose"><h1>Title <del>old</del> <ins>new</ins></h1><p><del>gone</del> <ins>added</ins></p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	doc := Render(n, Options{Width: 80, Document: true, Color: false})
	plain := strings.Join(doc.Plain, "\n")
	styled := strings.Join(doc.Lines, "\n")
	if !strings.Contains(plain, "old") || !strings.Contains(plain, "added") {
		t.Fatalf("prose content: %q", plain)
	}
	if !strings.Contains(styled, "\x1b[9m") || !strings.Contains(styled, "\x1b[1;4") {
		t.Fatalf("ins/del attributes absent with colors disabled: %q", styled)
	}
}

func TestProseDiffPlainTextMarkers(t *testing.T) {
	n, err := html.Parse(strings.NewReader(`<div class="bobo-diff-prose"><p>The quick <del>brown</del> → <ins>red fox</ins> jumps over the <del>lazy</del> → <ins>sleepy dog</ins>.</p><p><ins>new words</ins> and <del>old words</del></p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	doc := Render(n, Options{Width: 120, Document: true, Color: false})
	want := "The quick [-brown-] → {+red fox+} jumps over the [-lazy-] → {+sleepy dog+}.\n\n{+new words+} and [-old words-]"
	if got := strings.Join(doc.Plain, "\n"); got != want {
		t.Fatalf("plain prose diff:\n%s\nwant:\n%s", got, want)
	}
	styled := strings.Join(doc.Lines, "\n")
	if !strings.Contains(styled, "\x1b[9m") || !strings.Contains(styled, "\x1b[1;4") {
		t.Fatalf("styled prose diff lost TUI attributes: %q", styled)
	}
}

func TestDiffMissingLineNumbersAreBlank(t *testing.T) {
	markup := `<pre class="bobo-diff"><span class="bobo-diff-line add" data-old="0" data-new="8" data-pair="0">new</span>
<span class="bobo-diff-line del" data-old="4" data-new="0" data-pair="0">old</span></pre>`
	for _, split := range []bool{false, true} {
		n, err := html.Parse(strings.NewReader(markup))
		if err != nil {
			t.Fatal(err)
		}
		d := Render(n, Options{Width: 160, Document: true, DiffSplit: split})
		for _, line := range d.Plain {
			if strings.Contains(line, "0") {
				t.Fatalf("split=%v rendered missing line number: %q", split, line)
			}
		}
	}
}

func TestAnchors(t *testing.T) {
	doc := renderSource(t, "a\n"+strings.Repeat("x", 40)+"\nc\n", Options{Width: 24})
	if doc.Anchors["L1"] != 0 || doc.Anchors["L2"] != 1 || doc.Anchors["L3"] != 3 {
		t.Errorf("source anchors = %v (wrapped line 2 takes two rows)", doc.Anchors)
	}
	n, _ := html.Parse(strings.NewReader(`<p>one</p><h2 id="usage">Usage</h2><p><a name="old">two</a></p><p id="usage">dup</p>`))
	doc = Render(n, Options{Width: 40})
	if got := doc.Plain[doc.Anchors["usage"]]; !strings.Contains(got, "Usage") {
		t.Errorf("#usage line = %q, anchors %v", got, doc.Anchors)
	}
	if got := doc.Plain[doc.Anchors["old"]]; got != "two" {
		t.Errorf("#old line = %q", got)
	}
}
