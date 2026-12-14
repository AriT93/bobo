package reader

import (
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

func TestParsePageExtractionOnlyForHTML(t *testing.T) {
	sel, err := CompileSelector(".ad")
	if err != nil {
		t.Fatal(err)
	}
	ex := Extraction{Strip: []Selector{sel}}
	const doc = `<html><body><p>keep this text</p><p class="ad">advert</p></body></html>`
	html, err := ParsePage(doc, "https://e.test/", "T", docs.Info{}, ex)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(html.Render(Page, 80, false).Plain, "\n"); strings.Contains(got, "advert") {
		t.Errorf("HTML page kept stripped element: %q", got)
	}
	md, err := ParsePage(doc, "https://e.test/a.md", "T", docs.Info{Kind: docs.Markdown, Source: "src"}, ex)
	if err != nil {
		t.Fatal(err)
	}
	res := md.Render(Reader, 80, false)
	if got := strings.Join(res.Plain, "\n"); !strings.Contains(got, "advert") || res.DocType != docs.Markdown {
		t.Errorf("document was filtered by a site rule: %q", got)
	}
}
