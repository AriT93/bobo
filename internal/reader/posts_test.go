package reader

import (
	"fmt"
	"strings"
	"testing"
)

func TestThreadPosts(t *testing.T) {
	for _, tc := range []struct {
		name, open, close string
		count             int
	}{
		{"Discourse", `<article><span class="username">Author%d</span><time>2026-11-27</time>`, `</article>`, 3},
		{"Invision", `<div class="comment"><span class="author">Author%d</span><time>2026-11-27</time><div data-role="commentContent">`, `</div></div>`, 3},
		{"StackExchange", `<div class="post"><span itemprop="author">Author%d</span><time>2026-11-27</time><div itemprop="text">`, `</div></div>`, 2},
		{"Comment microdata", `<div itemtype="https://schema.org/Comment"><span class="author">Author%d</span><time>2026-11-27</time><div itemprop="text">`, `</div></div>`, 3},
		{"phpBB", `<div class="post bg%d"><span class="author">Writer</span><time>2026-11-27</time>`, `</div>`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body strings.Builder
			body.WriteString(`<h1>Telescopes</h1><nav>Navigation clutter</nav><main>`)
			for i := 0; i < tc.count; i++ {
				fmt.Fprintf(&body, tc.open, i)
				prose := strings.Repeat("The lenses focus distant light, and careful adjustment makes the image much clearer. ", 4)
				if i == 1 && tc.count == 3 {
					prose = "A short but useful reply."
				}
				fmt.Fprintf(&body, `<p>POST%d: %s <a href="/reference%d">Reference</a></p>`, i, prose, i)
				body.WriteString(tc.close)
			}
			body.WriteString(`</main><aside><article>` + strings.Repeat("Sidebar clutter ", 40) + `</article></aside>`)
			p, err := Parse(body.String(), "https://example.org/thread", "Telescopes")
			if err != nil {
				t.Fatal(err)
			}
			before := strings.Join(p.Render(Page, 100, false).Plain, "\n")
			for _, res := range []*Result{p.Render(Reader, 100, false), p.Render(Reader, 60, false), p.RenderOrg(Reader)} {
				text := strings.Join(res.Plain, "\n")
				if res.Mode != Reader {
					t.Fatalf("mode=%v", res.Mode)
				}
				last := -1
				for i := 0; i < tc.count; i++ {
					pos := strings.Index(text, fmt.Sprintf("POST%d", i))
					if pos <= last || strings.Count(text, fmt.Sprintf("POST%d", i)) != 1 {
						t.Fatalf("missing, duplicated or unordered post %d: %s", i, text)
					}
					last = pos
				}
				if strings.Contains(text, "clutter") {
					t.Fatalf("included navigation/sidebar: %s", text)
				}
				if !strings.Contains(text, "2026-11-27") || (!strings.Contains(text, "Author0") && !strings.Contains(text, "Writer")) {
					t.Fatalf("missing metadata: %s", text)
				}
				if !strings.Contains(text, "────") && !strings.Contains(text, "-----") {
					t.Fatalf("missing separators: %s", text)
				}
			}
			res := p.Render(Reader, 100, false)
			if len(res.Links) != tc.count || res.Links[0].URL != "https://example.org/reference0" {
				t.Fatalf("links=%v", res.Links)
			}
			if after := strings.Join(p.Render(Page, 100, false).Plain, "\n"); before != after {
				t.Fatal("reader extraction mutated page DOM")
			}
		})
	}
}

func TestPostsLeaveNormalArticleAlone(t *testing.T) {
	prose := strings.Repeat("Telescopes gather light and allow astronomers to study distant objects in the night sky. ", 25)
	for i, body := range []string{
		`<article><h1>Telescopes</h1><p>` + prose + `</p></article>`,
		`<article><h1>Telescopes</h1>` + strings.Repeat(`<p class="body">`+prose+`</p>`, 3) + `</article>`,
		`<article><h1>Telescopes</h1><p>` + prose + `</p></article><article><p>A small comment. ` + strings.Repeat("Interesting! ", 8) + `</p></article>`,
		`<main><h1>Telescopes</h1><p>` + prose + `</p></main><aside>` + strings.Repeat(`<div class="card"><p>`+strings.Repeat("Other text ", 15)+`</p></div>`, 3) + `</aside>`,
		`<main><h1>Telescopes</h1><p>` + prose + `</p></main><div hidden>` + strings.Repeat(`<article><p>`+strings.Repeat("Hidden text ", 15)+`</p></article>`, 3) + `</div>`,
	} {
		p, _ := Parse(body, "https://example.org/", "Telescopes")
		if p.extractPosts() != nil {
			t.Fatal("ordinary article misidentified as thread")
		}
		if i < 3 && p.Render(Reader, 80, false).Mode != Reader {
			t.Fatalf("ordinary article %d lost reader view", i)
		}
	}
}

func TestPostMetadataAttributes(t *testing.T) {
	body := `<h1>Discussion</h1>`
	for i := 0; i < 2; i++ {
		body += `<article><meta itemprop="author" content="Writer"><time datetime="2026-11-27"></time><p>` + strings.Repeat("A useful explanation of the subject, with examples and practical advice. ", 4) + `</p></article>`
	}
	p, _ := Parse(body, "https://example.org/", "Discussion")
	res := p.Render(Reader, 80, false)
	text := strings.Join(res.Plain, "\n")
	if res.Mode != Reader || strings.Count(text, "Writer") != 2 || strings.Count(text, "2026-11-27") != 2 {
		t.Fatalf("missing per-post metadata: %s", text)
	}
}
