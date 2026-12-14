package reader

import (
	"net/url"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

func TestSourceIsCapturedDOM(t *testing.T) {
	p, err := Parse(`<html><head><title>T</title></head><body><main><p id="x">made by <b>script</b></p><a href="/a" data-bobo-link-label="A">a</a></main></body></html>`, "https://example.com/", "T")
	if err != nil {
		t.Fatal(err)
	}
	p.Render(Reader, 80, false) // rendering must not change the source
	got := p.Source()
	want := `<html><head><title>T</title></head><body><main><p id="x">made by <b>script</b></p><a href="/a">a</a></main></body></html>` + "\n"
	if got != want {
		t.Errorf("Source() =\n%q\nwant\n%q", got, want)
	}
}

func TestCRLFDiffRenderHasNoExtraRows(t *testing.T) {
	docs.SetDiffProse(false)
	t.Cleanup(func() { docs.SetDiffProse(true) })
	body := []byte("diff --git a/a.go b/a.go\r\n--- a/a.go\r\n+++ b/a.go\r\n@@ -1,2 +1,2 @@\r\n package x\r\n-ONE\r\n+two\r\n")
	htmlDoc, info, err := docs.Load(docs.Diff, body, &url.URL{Path: "change.diff"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseDocument(htmlDoc, "file:///change.diff", info.Meta.Title, info)
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.Join(p.Render(Reader, 100, false).Plain, "\n")
	if strings.Count(plain, "ONE") != 1 || strings.Count(plain, "two") != 1 {
		t.Fatalf("diff rows duplicated or split: %q", plain)
	}
}

func TestSourceSelectOutermostMatches(t *testing.T) {
	p, _ := Parse(`<body><div class="c"><p>one <span class="c">inner</span></p></div><p class="c">two</p><p>three</p></body>`, "https://example.com/", "")
	sel, _ := CompileSelector(".c")
	got := p.SourceSelect(sel)
	want := `<div class="c"><p>one <span class="c">inner</span></p></div>` + "\n" + `<p class="c">two</p>` + "\n"
	if got != want {
		t.Errorf("SourceSelect =\n%q\nwant\n%q", got, want)
	}
	none, _ := CompileSelector("h9")
	if got := p.SourceSelect(none); got != "" {
		t.Errorf("no match = %q, want empty", got)
	}
}

func TestRenderSourceSanitizes(t *testing.T) {
	// Escape sequences and C0/C1 controls in text and attributes must not
	// reach the terminal.
	p, _ := Parse("<body><p title=\"a\x1b]0;pwn\x07b\">x\x1b[31mred\x1b[0m\u009b2Jy\x07z\tq</p></body>", "https://example.com/", "")
	res := p.RenderSource(Page, 200)
	all := strings.Join(res.Lines, "\n")
	for _, r := range all {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			t.Fatalf("control %U in source view: %q", r, all)
		}
	}
	if !strings.Contains(all, "xredyz    q") {
		t.Errorf("text lost: %q", all)
	}
	if strings.Join(res.Plain, "\n") != all || len(res.Links) != 0 {
		t.Errorf("Plain must equal Lines and there are no links")
	}
}

func TestRenderSourceWraps(t *testing.T) {
	p, _ := Parse("<body><p>"+strings.Repeat("x", 50)+"世界</p></body>", "https://example.com/", "")
	for _, l := range p.RenderSource(Page, 20).Lines {
		if w := len([]rune(l)); w > 20 {
			t.Errorf("line %q is %d runes wide", l, w)
		}
	}
}

func TestRenderSourceWrapsAtTags(t *testing.T) {
	p, _ := Parse(`<body><p class="lede">Hello <a href="/x">link</a></p><div id="evil">abc</div></body>`, "https://example.com/", "")
	lines := p.RenderSource(Page, 80).Lines
	found := false
	for _, l := range lines {
		found = found || strings.Contains(l, `<div id="evil">`)
	}
	if !found || strings.Join(lines, "") != strings.TrimSuffix(p.Source(), "\n") {
		t.Errorf("wrap split a tag or lost text: %q", lines)
	}
}
