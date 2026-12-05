package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func agentDumpFixture() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><html lang="fr"><head><title>Fixture</title>
<meta property="og:description" content="An excerpt from the fixture.">
<meta property="og:site_name" content="Fixture Site">
<meta property="article:published_time" content="2026-11-27T12:34:56Z">
</head><body><nav><a href="/skip">Skip</a></nav><main>
<h2>Guide</h2>
<p>Read <a href="/next?q=1&amp;x=2">next</a> for an unwrapped paragraph with café and more words.</p>
<ul><li>Outer<ol><li>Inner <a href="/next?q=1&amp;x=2">again</a></li></ol></li><li>Last</li></ul>
<blockquote><p>Quoted</p></blockquote>
<pre><code class="language-go">x := 1
fmt.Println(x)</code></pre>
<table><tr><th>Name</th><th>Value</th></tr><tr><td>a | b</td><td><a href="/table">cell</a></td></tr></table>
</main></body></html>`)
	}))
}

func TestMarkdownDumpGoldenAndMetadata(t *testing.T) {
	srv := agentDumpFixture()
	defer srv.Close()
	args := []string{"-no-serve", "-width", "20", "-select", "main", srv.URL}
	md, _, err := dumpBoth(t, append([]string{"-format", "md"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/agent-dump.md")
	if err != nil {
		t.Fatal(err)
	}
	if md != strings.ReplaceAll(string(want), "BASE", srv.URL) {
		t.Fatalf("Markdown differs from golden:\n%s", md)
	}
	out, _, err := dumpBoth(t, append([]string{"-json"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	var got dumpJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Markdown != md || len(got.Links) != 2 || got.Links[0].N != 2 || got.Links[1].N != 3 {
		t.Fatalf("Markdown or link numbering differs: %s", out)
	}
	if got.Excerpt != "An excerpt from the fixture." || got.SiteName != "Fixture Site" ||
		got.Lang != "fr" || got.PublishedTime != "2026-11-27T12:34:56Z" ||
		got.WordCount == 0 || got.EstTokens != len(md)/4 {
		t.Fatalf("unexpected metadata: %s", out)
	}
	t.Setenv("BOBO_EXPORT_DIR", t.TempDir())
	org, _, err := dumpBoth(t, "-no-serve", "-page", "-format", "org", srv.URL)
	if err != nil || !strings.Contains(org, "#+date_published: 2026-11-27T12:34:56Z\n#+site: Fixture Site\n") {
		t.Fatalf("Org metadata: %v\n%s", err, org)
	}
}

func TestDumpPagingReassemblesOutput(t *testing.T) {
	srv := agentDumpFixture()
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()
	for _, format := range []string{"plain", "md"} {
		t.Run(format, func(t *testing.T) {
			args := []string{"-format", format, "-page", srv.URL}
			full, _, err := dumpBoth(t, append([]string{"-no-serve"}, args...)...)
			if err != nil {
				t.Fatal(err)
			}
			var assembled strings.Builder
			offset := 0
			for range 20 {
				// An invalid browser path makes a private fallback fail.
				paged := []string{"-chrome", "/nonexistent/chrome", "-max-chars", "90", "-offset", strconv.Itoa(offset)}
				out, _, err := dumpBoth(t, append(paged, args...)...)
				if err != nil {
					t.Fatal(err)
				}
				start := strings.LastIndex(out, "[truncated: ")
				if start < 0 {
					if len([]rune(out)) > 90 {
						t.Fatalf("final page exceeds the cap: %q", out)
					}
					assembled.WriteString(out)
					break
				}
				// The trailer is on its own line after a line break that
				// bobo adds.
				if start == 0 || out[start-1] != '\n' {
					t.Fatalf("trailer shares a line with content: %q", out)
				}
				assembled.WriteString(out[:start-1])
				var size, total, next int
				if _, err := fmt.Sscanf(out[start:], "[truncated: %d of %d chars; next -offset %d]", &size, &total, &next); err != nil ||
					next <= offset || next-offset != size || size > 90 || total != len([]rune(full)) {
					t.Fatalf("invalid continuation from %d: %q", offset, out[start:])
				}
				offset = next
			}
			if assembled.String() != full {
				t.Fatalf("reassembled %q, want %q", assembled.String(), full)
			}
		})
	}
	t.Run("json", func(t *testing.T) {
		dump := func(args ...string) dumpJSON {
			t.Helper()
			args = append(args, "-json", "-page", srv.URL)
			out, _, err := dumpBoth(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			var got dumpJSON
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			return got
		}
		full := dump("-no-serve")
		for _, body := range []struct {
			name string
			read func(dumpJSON) (string, *int)
		}{
			{"markdown", func(v dumpJSON) (string, *int) { return v.Markdown, v.NextOffset }},
			{"text", func(v dumpJSON) (string, *int) { return v.Text, v.TextNextOffset }},
		} {
			t.Run(body.name, func(t *testing.T) {
				var assembled strings.Builder
				offset := 0
				for range 20 {
					got := dump("-chrome", "/nonexistent/chrome", "-max-chars", "90", "-offset", strconv.Itoa(offset))
					chunk, next := body.read(got)
					chars := len([]rune(chunk))
					if got.TotalChars != len([]rune(full.Markdown)) || chars > 90 {
						t.Fatalf("invalid size: %+v", got)
					}
					assembled.WriteString(chunk)
					if next == nil {
						break
					}
					if !got.Truncated || *next != offset+chars || *next <= offset {
						t.Fatalf("invalid continuation from %d: %+v", offset, got)
					}
					offset = *next
				}
				if want, _ := body.read(full); assembled.String() != want {
					t.Fatalf("reassembled %q, want %q", assembled.String(), want)
				}
			})
		}
	})
}

func TestLinePageLongLineProgresses(t *testing.T) {
	const text = "one two three four\nnext"
	for _, limit := range []int{1, 5, 8, 18} {
		var got strings.Builder
		for offset, n := 0, 0; offset < len(text); n++ {
			p := pageLines(text, offset, limit)
			if p.end <= offset || p.end-p.start > limit || n > 100 {
				t.Fatalf("limit %d offset %d: no progress or over limit: %+v", limit, offset, p)
			}
			got.WriteString(p.body)
			offset = p.end
		}
		if got.String() != text {
			t.Errorf("limit %d: reassembled %q", limit, got.String())
		}
	}
	if p := pageLines(text, 0, 8); p.body != "one two " {
		t.Errorf("want a cut after the last space, got %q", p.body)
	}
}

func TestLinePageBoundaries(t *testing.T) {
	const text = "é\nabc\nlast"
	for _, tc := range []struct {
		offset, limit int
		want          string
		next          int
	}{
		{1, 2, "é\n", 2},
		{2, 3, "abc", 5},
		{5, 3, "\n", 6},
		{2, 4, "abc\n", 6},
		{7, 4, "last", 10},
		{100, 1, "", 10},
	} {
		got := pageLines(text, tc.offset, tc.limit)
		if got.body != tc.want || got.end != tc.next || got.total != 10 {
			t.Errorf("offset %d limit %d: %+v", tc.offset, tc.limit, got)
		}
	}
}
