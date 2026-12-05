package reader

import (
	"strings"
	"testing"
)

func TestPagination(t *testing.T) {
	for _, tt := range []struct {
		name, markup, next, prev string
	}{
		{"head", `<head><base href="/book/"><link rel="alternate NEXT" href="two"><link rel="prev" href="zero"></head>
			<body><a rel="next" href="/ignored">Next</a></body>`, "https://example.test/book/two", "https://example.test/book/zero"},
		{"anchor rel", `<a rel="nofollow next" href="/two">Continue</a><a rel="PREV" href="/zero">Back</a>
			<a class="pagination-next" href="/ignored">Next</a>`, "https://example.test/two", "https://example.test/zero"},
		{"class and id", `<a class="pagination-next" href="/two">More</a><a id="go-PREVIOUS" href="/zero">Back</a>
			<a href="/ignored">Next</a>`, "https://example.test/two", "https://example.test/zero"},
		{"text", `<a href="/two"> NEXT <b>Page</b> </a><a href="/zero"><span>«</span></a>`, "https://example.test/two", "https://example.test/zero"},
		{"same origin", `<a rel="next" href="https://example.test:8443/other">More</a>
			<a rel="next" href="https://EXAMPLE.test:443/two">More</a><a rel="prev" href="https://elsewhere.test/zero">Back</a>`,
			"https://EXAMPLE.test:443/two", "https://elsewhere.test/zero"},
		{"invalid and hidden", `<head><link rel="next" href="javascript:next()"><link rel="prev" href="#top"></head>
			<body><div hidden><a href="/hidden">Next</a></div><a href="/wrong"><span hidden>Next</span>Other</a>
			<a href="/two">Older</a><a href="/zero">Newer</a></body>`, "https://example.test/two", "https://example.test/zero"},
		{"none", `<body><link rel="next" href="/body"><a href="/chapter">The next chapter</a><a href="/one">Next</a></body>`, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Parse(tt.markup, "https://example.test/one", "")
			if err != nil {
				t.Fatal(err)
			}
			res := p.Render(Page, 80, false)
			if res.NextURL != tt.next || res.PrevURL != tt.prev {
				t.Fatalf("pagination = %q, %q; want %q, %q", res.NextURL, res.PrevURL, tt.next, tt.prev)
			}
		})
	}
}

func TestPaginationOutsideReaderArticle(t *testing.T) {
	raw := `<html><head><title>Chapter One</title></head><body><article><h1>Chapter One</h1><p>` +
		strings.Repeat("The first chapter describes how to assemble the telescope and focus it on a distant star. ", 12) +
		`</p></article><nav><a rel="next" href="/two">Next</a></nav></body></html>`
	p, err := Parse(raw, "https://example.test/one", "Chapter One")
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(Reader, 80, false)
	if res.Mode != Reader || len(res.Links) != 0 || res.NextURL != "https://example.test/two" {
		t.Fatalf("mode=%v links=%v next=%q", res.Mode, res.Links, res.NextURL)
	}
}
