package reader

import (
	"strings"
	"testing"
)

const selectFixture = `<html><head><title>Docs</title></head><body>
<nav><a href="/home">Home</a> <a href="/docs">Docs</a></nav>
<main>
<h1>Guide</h1>
<h2>Install</h2>
<p>Run <a href="/dl">the installer</a> first.</p>
<p>Unrelated <a href="/other">other</a> text.</p>
<h2>Usage</h2>
<p>Use <a href="/dl">the installer</a> and <a href="/man">the manual</a>.</p>
<p>Closing remarks.</p>
</main>
<footer><a href="/legal">Legal</a></footer>
</body></html>`

func parseFixture(t *testing.T) *Parsed {
	t.Helper()
	p, err := Parse(selectFixture, "https://example.org/g/", "Docs")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCompileSelectorRejectsInvalid(t *testing.T) {
	for _, bad := range []string{"", "h2 >", "a[", "::"} {
		if _, err := CompileSelector(bad); err == nil {
			t.Errorf("CompileSelector(%q) = nil error", bad)
		}
	}
}

func TestRenderSelectOnlyMatchingText(t *testing.T) {
	p := parseFixture(t)
	sel, err := CompileSelector("main h2, main h2 + p")
	if err != nil {
		t.Fatal(err)
	}
	res := p.RenderSelect(sel, 80, false)
	text := strings.Join(res.Plain, "\n")
	for _, want := range []string{"Install", "Run the installer", "Usage", "Use the installer"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	for _, bad := range []string{"Home", "Guide", "Unrelated", "Closing", "Legal"} {
		if strings.Contains(text, bad) {
			t.Errorf("unexpected %q in %q", bad, text)
		}
	}
	if res.Mode != Page {
		t.Errorf("mode = %v, want page", res.Mode)
	}
}

func TestRenderSelectKeepsFullPageLinkNumbers(t *testing.T) {
	p := parseFixture(t)
	full := map[string]int{}
	for _, l := range p.Render(Page, 80, false).Links {
		full[l.URL] = l.N
	}
	sel, _ := CompileSelector("main h2 + p")
	res := p.RenderSelect(sel, 80, false)
	var urls []string
	for _, l := range res.Links {
		urls = append(urls, l.URL)
		if full[l.URL] != l.N {
			t.Errorf("%s numbered %d, full page %d", l.URL, l.N, full[l.URL])
		}
	}
	got := strings.Join(urls, " ")
	if got != "https://example.org/dl https://example.org/man" {
		t.Errorf("links = %q", got)
	}
	if res.Links[0].N == 1 {
		t.Error("first selected link renumbered to 1; numbering must match the full page")
	}
	if !strings.Contains(strings.Join(res.Plain, "\n"), "[3]") {
		t.Errorf("text lacks marker [3]: %q", res.Plain)
	}
}

func TestRenderSelectNoMatch(t *testing.T) {
	p := parseFixture(t)
	sel, _ := CompileSelector(".nothing-here")
	res := p.RenderSelect(sel, 80, false)
	if len(res.Plain) != 0 || len(res.Links) != 0 {
		t.Errorf("got %q %v", res.Plain, res.Links)
	}
}

func TestRenderWithoutKeepUnchanged(t *testing.T) {
	p := parseFixture(t)
	res := p.Render(Page, 80, false)
	for i, l := range res.Links {
		if l.N != i+1 {
			t.Fatalf("link %d numbered %d", i, l.N)
		}
	}
	if len(res.Links) != 6 {
		t.Errorf("links = %d, want 6", len(res.Links))
	}
}
