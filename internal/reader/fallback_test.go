package reader

import (
	"os"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

func renderFixture(t *testing.T, name, title string) *Result {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePage(string(b), "https://example.org/page", title, docs.Info{}, Extraction{})
	if err != nil {
		t.Fatal(err)
	}
	return p.Render(Reader, 80, false)
}

func TestDeclaredArticleIsReader(t *testing.T) {
	for _, tc := range []struct{ file, title, want string }{
		{"blog-post-bbq.html", "World Go'round - What's It Going to be then, Eh?", "World Go'round"},
		{"blog-post-short.html", "This is my new blog - What's It Going to be then, Eh?", "This is my new blog"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			res := renderFixture(t, tc.file, tc.title)
			if res.Mode != Reader {
				t.Fatalf("mode = %v, want reader", res.Mode)
			}
			if !strings.HasPrefix(res.Title, tc.want) {
				t.Errorf("title = %q, want prefix %q", res.Title, tc.want)
			}
		})
	}
}

func TestShortPageNarrowsToLandmark(t *testing.T) {
	// aboutbody: the article class once looked like an unrelated candidate
	// because the h1 ("About") is not repeated in the article text.
	for _, file := range []string{"about-page.html", "about-page-aboutbody.html"} {
		t.Run(file, func(t *testing.T) {
			res := renderFixture(t, file, "About — Writings")
			if res.Mode != Reader {
				t.Fatalf("mode = %v, want reader", res.Mode)
			}
			text := strings.Join(res.Plain, "\n")
			if strings.Contains(text, "Home Poetry Fiction") || strings.Contains(text, "Writings") {
				t.Errorf("site chrome leaked into reader text:\n%s", text)
			}
			if !strings.Contains(text, "meta-creative") {
				t.Errorf("article text missing:\n%s", text)
			}
		})
	}
}

func TestNoArticleSignalsStillFallsBack(t *testing.T) {
	prose := strings.Repeat("Fountain pens have flexible nibs, and writers enjoy comparing how smoothly they write. ", 10)
	// A results-like page: chrome around one bare article, no headline, no
	// article metadata, and a title unrelated to the text.
	index := "<header><nav><a href='/'>Home</a></nav></header><main>" +
		"<article><p>" + prose + "</p></article></main><footer>foot</footer>"
	// A page without any article element or signal.
	plain := "<header><nav><a href='/'>Home</a></nav></header><main><div><p>" + prose + "</p></div></main><footer>foot</footer>"
	for name, body := range map[string]string{"index": index, "plain": plain} {
		t.Run(name, func(t *testing.T) {
			p, err := Parse(body, "https://example.org/search", "Repairing telescopes")
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Render(Reader, 80, false).Mode; got != Page {
				t.Fatalf("mode = %v, want page", got)
			}
		})
	}
}

func TestDeclaredArticleSignals(t *testing.T) {
	prose := strings.Repeat("Fountain pens have flexible nibs, and writers enjoy comparing how smoothly they write. ", 10)
	for name, head := range map[string]string{
		"og:type":     `<meta property="og:type" content="article">`,
		"published":   `<meta property="article:published_time" content="2020-01-01T00:00:00Z">`,
		"jsonld":      `<script type="application/ld+json">{"@context":"https://schema.org","@type":"BlogPosting"}</script>`,
		"jsonld list": `<script type="application/ld+json">{"@type":["Thing","NewsArticle"]}</script>`,
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Parse(head+"<div><p>"+prose+"</p></div>", "https://example.org/x", "Repairing telescopes")
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Render(Reader, 80, false).Mode; got != Reader {
				t.Fatalf("mode = %v, want reader", got)
			}
		})
	}
}
