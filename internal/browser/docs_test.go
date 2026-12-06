package browser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/docs"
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

func TestRemoteDocuments(t *testing.T) {
	srv := docServer()
	defer srv.Close()
	b := newTestBrowser(t)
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

func TestLocalDocument(t *testing.T) {
	dir := t.TempDir()
	md := filepath.Join(dir, "a.md")
	os.WriteFile(md, []byte("# Local\n"), 0o644)
	p, ok, err := LocalDocument("file://" + filepath.ToSlash(md))
	if !ok || err != nil || p.Doc.Kind != docs.Markdown || p.Title != "Local" {
		t.Fatalf("%v %v %+v", ok, err, p)
	}
	for _, u := range []string{"https://e.test/a.md", "file://" + filepath.ToSlash(filepath.Join(dir, "a.html")), "file://" + filepath.ToSlash(dir)} {
		if _, ok, _ := LocalDocument(u); ok {
			t.Errorf("%s handled as a local document", u)
		}
	}
	big := filepath.Join(dir, "big.org")
	f, _ := os.Create(big)
	f.Truncate(docs.MaxSize(docs.Org) + 1)
	f.Close()
	if _, ok, err := LocalDocument("file://" + filepath.ToSlash(big)); !ok || !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size cap: %v %v", ok, err)
	}
}

func TestLocalManPage(t *testing.T) {
	if _, err := exec.LookPath("mandoc"); err != nil {
		t.Skip("mandoc not installed")
	}
	if _, err := docs.FindManPage(context.Background(), "ls", "1"); err != nil {
		t.Skip("no ls(1) man page:", err)
	}
	p, ok, err := LocalDocument("man:ls(1)#DESCRIPTION")
	if !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if p.Doc.Kind != docs.Man || p.URL != "man:ls(1)" || p.Title != "ls(1)" || !strings.Contains(p.HTML, `id="DESCRIPTION"`) {
		t.Errorf("page = %q %q %s", p.URL, p.Title, p.Doc.Kind)
	}
	if _, ok, err := LocalDocument("man:no-such-page-bobo"); !ok || err == nil || !strings.Contains(err.Error(), "no manual entry") {
		t.Errorf("missing page: %v %v", ok, err)
	}
	if _, ok, err := LocalDocument("man:-k"); !ok || err == nil {
		t.Errorf("bad URL: %v %v", ok, err)
	}
}
