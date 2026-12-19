package reader

import (
	"fmt"
	"os"
	"path/filepath"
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

func TestGitHubDiscussionPosts(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "github-discussion.html"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(string(body), "https://github.com/example/field-notes/discussions/12", "Field Notes export preview")
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(Reader, 100, false)
	text := strings.Join(res.Plain, "\n")
	golden := filepath.Join("testdata", "github-discussion.golden")
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if text != strings.TrimSuffix(string(want), "\n") {
		t.Fatalf("rendered discussion differs from golden %s", golden)
	}
	markers := []string{
		"Previewing an export",
		"The preview found my notebook",
		"Thanks, @chalk-moth!",
		"Could the preview report the number of entries?",
		"Good idea, @copper-lark.",
		"I tested a notebook with an empty page.",
	}
	last := -1
	for _, marker := range markers {
		pos := strings.Index(text, marker)
		if pos <= last || strings.Count(text, marker) != 1 {
			t.Fatalf("missing, duplicated or unordered discussion content %q: %s", marker, text)
		}
		last = pos
	}
	for _, meta := range []string{"paper-comet · Feb 3, 2026", "chalk-moth · Feb 4, 2026", "copper-lark · Feb 5, 2026", "quartz-finch · Feb 6, 2026"} {
		if !strings.Contains(text, meta) {
			t.Errorf("missing author/date %q: %s", meta, text)
		}
	}
	if !strings.Contains(text, "│ Thanks, @chalk-moth!") || !strings.Contains(text, "│ Good idea, @copper-lark.") {
		t.Fatalf("nested replies are not indented: %s", text)
	}
	if strings.Count(text, "────") < 5 && strings.Count(text, "-----") < 5 {
		t.Fatalf("discussion posts lack separators: %s", text)
	}
}

func TestRepeatedCommentContainersNeedNotBeSiblings(t *testing.T) {
	body := `<main><h1>Thread</h1>
<div class="reply"><span class="username">A</span><time>2026-01-01</time><div class="comment-body">FIRST: ` + strings.Repeat("Useful explanation with enough substance to be a real comment. ", 3) + `</div></div>
<section><div class="reply"><span class="username">B</span><time>2026-01-02</time><div class="comment-body">SECOND: ` + strings.Repeat("Useful explanation with enough substance to be a real comment. ", 3) + `</div></div></section>
<div><aside><div class="reply"><span class="username">C</span><time>2026-01-03</time><div class="comment-body">THIRD: ` + strings.Repeat("Useful explanation with enough substance to be a real comment. ", 3) + `</div></div></aside></div></main>`
	p, err := Parse(body, "https://example.org/thread", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(p.Render(Reader, 80, false).Plain, "\n")
	first, second, third := strings.Index(text, "FIRST:"), strings.Index(text, "SECOND:"), strings.Index(text, "THIRD:")
	if first < 0 || second <= first || third <= second || strings.Count(text, "FIRST:") != 1 || strings.Count(text, "SECOND:") != 1 || strings.Count(text, "THIRD:") != 1 {
		t.Fatalf("repeated comments were not extracted once in order: %s", text)
	}
}
