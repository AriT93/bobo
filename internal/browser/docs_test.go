package browser

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/pagedoc"
)

func docServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/readme", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		io.WriteString(w, "---\ntitle: Remote Readme\n---\n# Heading\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<script>document.title='x'</script>\n")
	})
	mux.HandleFunc("/notes/plan.org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "#+title: Remote Plan\n* Step one\n- [X] done\nSee [[file:other.org][other]].\n")
	})
	mux.HandleFunc("/notes/plain.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "# not markdown\n")
	})
	mux.HandleFunc("/docs/guide.md", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><title>Rendered Guide</title><body><p>already HTML</p></body></html>")
	})
	return httptest.NewServer(mux)
}

func testRemoteDocuments(t *testing.T, open sessionFactory) {
	srv := docServer()
	defer srv.Close()
	b := open(t, Options{})
	load := func(path string) *Page {
		t.Helper()
		p, err := b.Load(context.Background(), srv.URL+path, 15*time.Second, 100*time.Millisecond)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return p
	}

	p := load("/readme")
	if p.Doc.Kind != docs.Markdown || p.Title != "Remote Readme" || !strings.Contains(p.HTML, "<table>") || !strings.Contains(p.HTML, "&lt;script&gt;") {
		t.Errorf("text/markdown: kind %v title %q html %s", p.Doc.Kind, p.Title, p.HTML)
	}
	if p.HTTPStatus != 200 || p.URL != srv.URL+"/readme" || !strings.HasPrefix(p.Doc.Source, "---\ntitle: Remote Readme") {
		t.Errorf("status %d url %s source %q", p.HTTPStatus, p.URL, p.Doc.Source)
	}

	p = load("/notes/plan.org")
	if p.Doc.Kind != docs.Org || p.Title != "Remote Plan" || !strings.Contains(p.HTML, `href="other.org"`) || !strings.Contains(p.HTML, "☑ done") {
		t.Errorf("text/plain .org: kind %v title %q html %s", p.Doc.Kind, p.Title, p.HTML)
	}

	if p = load("/notes/plain.txt"); p.Doc.Kind != docs.HTML {
		t.Errorf("text/plain .txt converted as %v", p.Doc.Kind)
	}
	if p = load("/docs/guide.md"); p.Doc.Kind != docs.HTML || p.Title != "Rendered Guide" {
		t.Errorf("text/html .md converted as %v", p.Doc.Kind)
	}
}

func TestFeedDetectionUsesResponseNotPath(t *testing.T) {
	rss := `<rss version="2.0"><channel><title>RSS</title><item><title>One</title><link>https://example.test/one</link></item></channel></rss>`
	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><title>Atom</title><entry><id>one</id><title>One</title><link href="https://example.test/one"/></entry></feed>`
	rdf := `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/"><channel><title>RDF</title></channel><item rdf:about="https://example.test/one"><title>One</title></item></rdf:RDF>`
	jsonFeed := `{"version":"https://jsonfeed.org/version/1.1","title":"JSON","items":[{"id":"one","title":"One","url":"https://example.test/one"}]}`
	cases := map[string]struct{ mime, body, title string }{
		"/rss":          {"application/rss+xml", rss, "RSS"},
		"/atom":         {"application/atom+xml", atom, "Atom"},
		"/rdf":          {"application/rdf+xml", rdf, "RDF"},
		"/feed-json":    {"application/feed+json", jsonFeed, "JSON"},
		"/xml-rss":      {"application/xml", rss, "RSS"},
		"/text-xml":     {"text/xml", atom, "Atom"},
		"/generic-json": {"application/json", jsonFeed, "JSON"},
		"/?feed=rss2":   {"application/xml", rss, "RSS"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/feed" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><head><title>Website</title></head><body><p>HTML page</p></body></html>")
			return
		}
		key := r.URL.Path
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		c, ok := cases[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", c.mime)
		_, _ = io.WriteString(w, c.body)
	}))
	defer srv.Close()
	for path, want := range cases {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		page, ok, err := pagedoc.ConvertFeedResponse(resp.Request.URL.String(), resp.Header.Get("Content-Type"), body)
		if err != nil || !ok {
			t.Fatalf("%s: page=%v ok=%v err=%v", path, page, ok, err)
		}
		if page.Doc.Kind != docs.Feed || page.Title != want.title {
			t.Errorf("%s: kind=%s title=%q", path, page.Doc.Kind, page.Title)
		}
	}
	resp, err := http.Get(srv.URL + "/feed")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := pagedoc.ConvertFeedResponse(resp.Request.URL.String(), resp.Header.Get("Content-Type"), body); err != nil || ok || docs.DetectResponse(resp.Request.URL.String(), resp.Header.Get("Content-Type"), body) != docs.HTML {
		t.Fatalf("HTML /feed misclassified: ok=%v err=%v", ok, err)
	}
}

func TestCopyServedFeedBody(t *testing.T) {
	body := []byte(`<rss version="2.0"><channel><title>T</title></channel></rss>`)
	conv := &Page{}
	pagedoc.CopyServed(conv, &Page{}, body)
	if !conv.ServedCaptured || conv.ServedSource != string(body) {
		t.Fatalf("served %v %q", conv.ServedCaptured, conv.ServedSource)
	}
	conv = &Page{}
	pagedoc.CopyServed(conv, &Page{ServedCaptured: true, ServedSource: "from chrome"}, body)
	if conv.ServedSource != "from chrome" {
		t.Fatalf("served %q", conv.ServedSource)
	}
}
