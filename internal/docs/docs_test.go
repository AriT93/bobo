package docs

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		url, mime string
		want      Kind
	}{
		{"/home/a/notes/x.org", "", Org},
		{"/home/a/README.md", "", Markdown},
		{"a.MARKDOWN", "", Markdown},
		{"a.mdown", "", Markdown},
		{"file:///tmp/a.md", "", Markdown},
		{"file:///tmp/a.html", "", HTML},
		{"https://e.com/a.md", "text/plain; charset=utf-8", Markdown},
		{"https://e.com/a.org", "text/plain", Org},
		{"https://e.com/a.md?x=1#y", "text/plain", Markdown},
		{"https://e.com/a.txt", "text/plain", HTML},
		{"https://e.com/x", "text/markdown", Markdown},
		{"https://e.com/x", "text/x-markdown", Markdown},
		{"https://e.com/x", "text/x-org", Org},
		{"https://e.com/x", "text/org", Org},
		{"https://e.com/x", "application/pdf", PDF},
		{"https://e.com/x.pdf", "application/octet-stream", PDF},
		{"https://github.com/a/b/blob/main/README.md", "text/html; charset=utf-8", HTML},
		{"https://e.com/", "", HTML},
		{`C:\notes\a.org`, "", Org},
		{"/src/bobo/main.go", "", Source},
		{"file:///src/x/Makefile", "", Source},
		{"file:///src/x/Dockerfile", "", Source},
		{"https://raw.example.com/a/lib.py", "text/plain; charset=utf-8", Source},
		{"https://e.com/app.js", "text/javascript", Source},
		{"https://e.com/x", "application/json", Source},
		{"https://e.com/x", "text/x-python", Source},
		{"https://e.com/x", "text/x-gosrc", Source},
		{"https://e.com/feed", "application/rss+xml", Feed},
		{"https://e.com/x", "application/xhtml+xml", HTML},
		{"file:///tmp/logo.svg", "", Image},
		{"file:///tmp/a.xml", "", HTML},
		{"file:///tmp/notes.txt", "", HTML},
		{"https://github.com/a/b/blob/main/main.go", "text/html; charset=utf-8", HTML},
	}
	for _, c := range cases {
		if got := Detect(c.url, c.mime); got != c.want {
			t.Errorf("Detect(%q, %q) = %v, want %v", c.url, c.mime, got, c.want)
		}
	}
}

func TestKindString(t *testing.T) {
	for k, want := range map[Kind]string{HTML: "html", Markdown: "markdown", Org: "org", PDF: "pdf", Feed: "feed"} {
		if k.String() != want {
			t.Errorf("%d: %q", k, k.String())
		}
	}
}

func TestRegistry(t *testing.T) {
	const k = Kind(99)
	if Registered(k) {
		t.Fatal("registered before Register")
	}
	if _, _, err := Convert(k, nil, nil); !errors.Is(err, ErrNoConverter) {
		t.Fatalf("err = %v", err)
	}
	Register(k, func(b []byte, base *url.URL) (string, Meta, error) {
		return "<p>" + string(b) + "</p>", Meta{Title: "t"}, nil
	})
	html, meta, err := Convert(k, []byte("hi"), nil)
	if err != nil || html != "<p>hi</p>" || meta.Title != "t" {
		t.Fatalf("%q %+v %v", html, meta, err)
	}
}

func TestMarkdownHeadingAndRawHTML(t *testing.T) {
	source := "# Run `bobo -dump` from **the terminal**\n\n" +
		"Inline <span>markup</span>.\n\n<script>\nexample()\n</script>\n"
	doc, meta, err := Convert(Markdown, []byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "Run bobo -dump from the terminal" || !meta.TitleInBody {
		t.Errorf("unexpected heading metadata: %+v", meta)
	}
	for _, want := range []string{
		"Inline &lt;span&gt;markup&lt;/span&gt;.",
		"<pre>&lt;script&gt;\nexample()\n&lt;/script&gt;\n</pre>",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("missing escaped HTML %q in %s", want, doc)
		}
	}
}

func TestEPUBDetection(t *testing.T) {
	if Detect("download", "application/epub+zip") != EPUB || Detect("https://example.com/book.EPUB?q=1", "application/octet-stream") != EPUB || !ReadableFilename("book.epub") || MaxSize(EPUB) != 100<<20 || EPUB.String() != "epub" {
		t.Fatal("EPUB detection failed")
	}
}
