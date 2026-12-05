package reader

import (
	"reflect"
	"strings"
	"testing"
)

func TestCollectionPageKeepsLinks(t *testing.T) {
	const url = "https://news.example/section"
	prose := strings.Repeat("News from the city includes updates on transportation, public parks, and local libraries. ", 8)
	body := `</head><body><div class="content"><p>` + prose + `</p></div>
		<footer><a href="/latest">Latest headlines</a></footer></body></html>`
	for _, tt := range []struct {
		name, jsonLD string
		wantMode     Mode
	}{
		{"collection", `{"@context":"https://schema.org","@type":"CollectionPage","url":"https://news.example/section"}`, Page},
		{"collection in graph", `{"@context":"https://schema.org","@graph":[{"@type":["WebPage","CollectionPage"],"url":"/section"}]}`, Page},
		{"collection in array", `[{"@type":"https://schema.org/CollectionPage","url":"/section"}]`, Page},
		{"other collection", `{"@type":"CollectionPage","url":"https://news.example/elsewhere"}`, Reader},
		{"different origin", `{"@type":"CollectionPage","url":"https://other.example/section"}`, Reader},
		{"article with related collection", `{"@type":"NewsArticle","url":"/section","isPartOf":{"@type":"CollectionPage","url":"/section"}}`, Reader},
		{"malformed JSON", `{"@type":"CollectionPage","url":"/section",}`, Reader},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Parse(`<html><head><script type="application/ld+json">`+tt.jsonLD+`</script>`+body, url, "News")
			if err != nil {
				t.Fatal(err)
			}
			got := p.Render(Reader, 80, false)
			if got.Mode != tt.wantMode {
				t.Fatalf("got mode %s, want %s", got.Mode, tt.wantMode)
			}
			if tt.wantMode == Page {
				page := p.Render(Page, 80, false)
				if len(got.Links) != 1 || got.Links[0].URL != "https://news.example/latest" {
					t.Fatalf("got links %+v", got.Links)
				}
				if !reflect.DeepEqual(got.Plain, page.Plain) || !reflect.DeepEqual(got.Links, page.Links) {
					t.Fatalf("collection fallback differs from page view")
				}
			}
		})
	}
}
