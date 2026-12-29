package render

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestRender(t *testing.T) {
	cases := []struct{ name, input, want string }{
		{"headings", `<h1>One</h1><h2>Two</h2><h6>Six</h6>`, "# One\n\n## Two\n\n###### Six"},
		{"lists", `<ul><li>One</li><li>Two</li></ul><ol start="3"><li>Three</li><li>Four</li></ol>`, "• One\n• Two\n\n3. Three\n4. Four"},
		{"nested lists", `<ul><li>Parent<ul><li>Child</li></ul>After</li><li>Next</li></ul>`, "• Parent\n    • Child\n  After\n• Next"},
		{"blockquote", "<blockquote>\n<p>A blockquote.</p>\n</blockquote><p>After</p>", "│ A blockquote.\n\nAfter"},
		{"blockquote paragraphs", "<blockquote><p>One</p><p>Two</p></blockquote>", "│ One\n│\n│ Two"},
		{"pre", "<pre>\n a\t b\n  c\n</pre>", "   a     b\n    c"},
		{"permalinks", `<h2>Heading<a href="#h">¶</a><a href="#h">#</a></h2><a href="#h">Section</a>`, "## Heading\n\nSection"},
		{"table", `<table><tr><th>Name</th><th>Value</th></tr><tr><td>A</td><td>B</td></tr></table>`, "Name │ Value\n─────┼──────\nA    │ B"},
		{"hidden", `<p>Shown<span hidden>secret</span><span aria-hidden="true">secret</span><i style="display: none">secret</i><b style="visibility: hidden">secret</b></p><script>secret</script><style>secret</style><template>secret</template>`, "Shown"},
		{"marker wrapping", `<p>123456789012345 <a href="/a">word</a>!</p>`, "123456789012345\nword[1]!"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			n, err := html.Parse(strings.NewReader(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			d := Render(n, Options{Width: 20})
			if got := strings.Join(d.Plain, "\n"); got != tt.want {
				t.Errorf("got %q; want %q", got, tt.want)
			}
			if !reflect.DeepEqual(d.Plain, d.Lines) {
				t.Error("plain rendering differs")
			}
		})
	}
}

func TestLinks(t *testing.T) {
	base, _ := url.Parse("https://example.org/path/")
	n, _ := html.Parse(strings.NewReader(`<a href="next">First link</a> <a href="next">Again</a> <a href="/other">Other</a> <a href="javascript:bad()">Bad</a> <a href="data:text/plain,x">Data</a>`))
	d := Render(n, Options{Width: 20, Base: base})
	want := []Link{{N: 1, URL: "https://example.org/path/next", Text: "First link", Line: 0}, {N: 2, URL: "https://example.org/other", Text: "Other", Line: 1}}
	if !reflect.DeepEqual(d.Links, want) {
		t.Fatalf("links: %#v", d.Links)
	}
	if got := strings.Join(d.Plain, "\n"); got != "First link[1]\nAgain[1] Other[2]\nBad Data" {
		t.Fatal(got)
	}
}

func TestLinkMarkerNeedsVisibleText(t *testing.T) {
	cases := []struct{ name, input, want string }{
		{"icon link without alt", `<a href="/x"><img src="i.png"></a> <a href="/x">Title</a>`, "Title[1]"},
		{"whitespace-only anchor", `<a href="/x">  </a>Text`, "Text"},
		{"anchor with text", `<a href="/x">Go</a>`, "Go[1]"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			d := Render(parse(t, tt.input), Options{Width: 20})
			if got := strings.Join(d.Plain, "\n"); got != tt.want {
				t.Errorf("got %q; want %q", got, tt.want)
			}
		})
	}
}

func TestLinkWithoutVisibleTextKeepsLink(t *testing.T) {
	d := Render(parse(t, `<a href="/x"><img src="i.png"></a> <a href="/x">Title</a>`), Options{Width: 20})
	if len(d.Links) != 1 || d.Links[0].N != 1 || d.Links[0].Line != 0 {
		t.Fatalf("links: %#v", d.Links)
	}
}

func TestLinkedImageBlockKeepsMarker(t *testing.T) {
	img := func(string, int) ([]string, bool) { return []string{"IMG"}, true }
	base, _ := url.Parse("https://ex.test/")
	d := Render(parse(t, `<a href="/x"><img src="i.png"></a>`), Options{Width: 20, Base: base, Image: img})
	if got := strings.Join(d.Lines, "\n"); got != "IMG\n[1]" {
		t.Fatalf("got %q; want %q", got, "IMG\n[1]")
	}
}

func TestRenderKeepFiltersTextAndLinks(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	d := Render(parse(t, `<main><p>Keep <a href="/keep">this</a></p></main><aside><p>Drop <a href="/drop">that</a></p></aside>`), Options{
		Width: 40, Base: base, Keep: func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "main" },
	})
	if got := strings.Join(d.Plain, "\n"); got != "Keep this[1]" {
		t.Fatalf("plain = %q", got)
	}
	want := []Link{{N: 1, URL: "https://example.org/keep", Text: "this", Line: 0}}
	if !reflect.DeepEqual(d.Links, want) {
		t.Fatalf("links = %#v, want %#v", d.Links, want)
	}
}

func TestRenderOrgDocumentAndMarkdownLinks(t *testing.T) {
	d := Render(parse(t, `<h2>Heading</h2><p>Read <a href="https://example.org/x">this</a><br>next</p><hr>`), Options{
		Width: 40, Org: true, MarkdownLinks: map[string]int{"https://example.org/x": 7},
	})
	got := strings.Join(d.Plain, "\n")
	for _, want := range []string{"** Heading", "Read [this][7]", "next", "---"} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered %q does not contain %q", got, want)
		}
	}
}

func TestRenderKeepsSemanticHeadingsInDocumentOrder(t *testing.T) {
	doc := Render(parse(t, `<h2 id="first">First <em>section</em></h2><div id="not-heading">plain</div><h3>Second</h3>`), Options{Width: 40})
	want := []Heading{{Text: "First section", Line: 0, ID: "first"}, {Text: "Second", Line: 4}}
	if !reflect.DeepEqual(doc.Headings, want) {
		t.Fatalf("headings = %#v, want %#v", doc.Headings, want)
	}
}

func TestMarkdownInlineLinksInTablesAndCompactFences(t *testing.T) {
	const href = "https://example.org/read(a)?x=1&y=2"
	node := parse(t, `<table><tr><td><a href="https://example.org/read(a)?x=1&amp;y=2">a|b</a></td></tr></table><pre><code>x</code></pre><p>next</p>`)
	opts := Options{MarkdownLinks: map[string]int{href: 5}}
	references := strings.Join(Render(node, opts).Plain, "\n")
	if !strings.Contains(references, `[a\|b][5]`) || !strings.Contains(references, "```\n\nnext") {
		t.Fatalf("reference Markdown = %q", references)
	}
	opts.MarkdownInlineLinks = true
	opts.MarkdownCompactFences = true
	inline := strings.Join(Render(node, opts).Plain, "\n")
	if !strings.Contains(inline, `[a\|b](https://example.org/read\(a\)?x=1\&y=2)`) ||
		!strings.Contains(inline, "```\nnext") {
		t.Fatalf("inline Markdown = %q", inline)
	}
}
