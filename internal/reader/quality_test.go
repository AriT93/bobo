package reader

import (
	"strings"
	"testing"
)

func TestArticleQuality(t *testing.T) {
	prose := strings.Repeat("Fountain pens have flexible nibs, and writers enjoy comparing how smoothly they write. ", 10)
	for _, tc := range []struct {
		name, title, body string
		mode              Mode
	}{
		{"article", "Fountain pens | Stationery Shop", "<article><p>" + prose + "</p></article>", Reader},
		{"unrelated candidate", "Repairing telescopes", "<article><p>" + prose + "</p></article>", Page},
		{"short links", "Fountain pens", "<article><ul>" + strings.Repeat("<li><a href='/recent'>Fountain pens: latest activity from our members today</a></li>", 20) + "</ul></article>", Page},
		{"no meaningful title", "The", "<article><p>" + prose + "</p></article>", Reader},
		{"site name ignored", "Repairing telescopes | Fountain", "<meta property='og:site_name' content='Fountain'><article><p>" + prose + "</p></article>", Page},
		{"h1 preferred", "Stationery Shop", "<h1>Fountain pens</h1><article><p>" + prose + "</p></article>", Reader},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(tc.body, "https://example.org/", tc.title)
			if err != nil {
				t.Fatal(err)
			}
			got := p.Render(Reader, 80, false)
			if got.Mode != tc.mode {
				t.Fatalf("mode = %v, want %v", got.Mode, tc.mode)
			}
			if len(got.Plain) == 0 {
				t.Fatal("lost page content")
			}
		})
	}
}
