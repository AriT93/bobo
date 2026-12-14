package browser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

func TestLocalGitDocument(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "commit.gpgsign")
	t.Setenv("GIT_CONFIG_VALUE_0", "false")
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.org", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.org", "GIT_AUTHOR_DATE=2020-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2020-01-01T00:00:00Z")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("one\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "module@2.go"), []byte("package sample\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "file.txt")
	run("add", "--", "module@2.go")
	run("commit", "-m", "first")
	shaCmd := exec.Command("git", "-C", dir, "rev-parse", "HEAD")
	sha, err := shaCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	rev := strings.TrimSpace(string(sha))
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "file.txt")
	run("commit", "-m", "second")
	run("branch", "feature/base", rev)
	run("branch", "feature/head", "HEAD")
	run("branch", "release/base", rev)
	run("branch", "topic/new", "HEAD")
	repoQuery := "?repo=" + url.QueryEscape(dir)
	rangeURL := "git:" + rev + "..HEAD" + repoQuery
	branchRangeDiff := "git:range-diff/feature/base..feature/head///release/base..topic/new" + repoQuery
	for _, raw := range []string{"git:HEAD" + repoQuery, "git:" + rev + repoQuery, "git:" + rev + "?path=file.txt&repo=" + url.QueryEscape(dir), rangeURL, "git:log/file.txt" + repoQuery, "git:log/module@2.go" + repoQuery, "git:log/module@2.go?rev=HEAD&repo=" + url.QueryEscape(dir), "git:" + rev + "...HEAD" + repoQuery, branchRangeDiff} {
		p, ok, err := LocalDocument(raw)
		if !ok || err != nil {
			t.Fatalf("LocalDocument(%q): ok=%v err=%v", raw, ok, err)
		}
		if (p.Doc.Kind != docs.Diff && p.Doc.Kind != docs.Markdown) || p.HTML == "" {
			t.Fatalf("bad page for %s: %+v", raw, p)
		}
		if raw == rangeURL && (len(p.Doc.Meta.Commits) != 1 || p.Doc.Meta.CommitIndex != -1 || !strings.Contains(p.Doc.Meta.Commits[0].URL, "range=")) {
			t.Fatalf("range metadata: %+v", p.Doc.Meta)
		}
		if strings.Contains(raw, "module@2.go") && !strings.Contains(p.Doc.Source, "first") {
			t.Fatalf("filename @ was misparsed as a revision: %s", p.Doc.Source)
		}
	}
	headCmd := exec.Command("git", "-C", dir, "rev-parse", "HEAD")
	headBytes, err := headCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	commitURL := strings.TrimSpace(string(headBytes))
	p, ok, err := LocalDocument("git:" + commitURL + repoQuery + "&range=" + url.QueryEscape(rev+"..HEAD"))
	if !ok || err != nil || p.Doc.Meta.CommitIndex != 0 || len(p.Doc.Meta.Commits) != 1 {
		t.Fatalf("commit nav: ok=%v err=%v meta=%+v", ok, err, p.Doc.Meta)
	}
	short := commitURL[:7]
	for _, want := range []string{"<h1>Commit 1/1 · " + short + " · second</h1>", "Test · 2020-01-01", "<pre>second</pre>"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("ranged commit page missing %q: %s", want, p.HTML)
		}
	}
	p, ok, err = LocalDocument("git:" + commitURL + repoQuery)
	if !ok || err != nil {
		t.Fatalf("commit page: ok=%v err=%v", ok, err)
	}
	if want := "<h1>Commit " + short + " · second</h1>"; !strings.Contains(p.HTML, want) {
		t.Fatalf("standalone commit header missing %q: %s", want, p.HTML)
	}
	// A file's commit page steps through that file's history, oldest first,
	// and ends at the working tree changes when the file has any.
	pathQuery := "&path=file.txt"
	p, ok, err = LocalDocument("git:" + commitURL + repoQuery + pathQuery)
	if !ok || err != nil || len(p.Doc.Meta.Commits) != 2 || p.Doc.Meta.CommitIndex != 1 {
		t.Fatalf("file history nav: ok=%v err=%v meta=%+v", ok, err, p.Doc.Meta)
	}
	if !strings.HasPrefix(p.Doc.Meta.Commits[0].URL, "git:"+rev+"?") || !strings.Contains(p.Doc.Meta.Commits[0].URL, "path=file.txt") || !strings.Contains(p.Doc.Meta.Commits[0].URL, "repo=") {
		t.Fatalf("oldest file commit URL: %+v", p.Doc.Meta.Commits)
	}
	if want := "<h1>Commit 2/2 · " + short + " · second</h1>"; !strings.Contains(p.HTML, want) {
		t.Fatalf("file history header missing %q: %s", want, p.HTML)
	}
	if p, _, _ = LocalDocument("git:" + rev + repoQuery + pathQuery); p == nil || p.Doc.Meta.CommitIndex != 0 {
		t.Fatalf("oldest file commit index: %+v", p)
	}
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("three\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p, ok, err = LocalDocument("git:diff/file.txt" + repoQuery)
	if !ok || err != nil || len(p.Doc.Meta.Commits) != 3 || p.Doc.Meta.CommitIndex != 2 || !strings.HasPrefix(p.Doc.Meta.Commits[2].URL, "git:diff/file.txt?") {
		t.Fatalf("working changes nav: ok=%v err=%v meta=%+v", ok, err, p.Doc.Meta)
	}
	if p, _, _ = LocalDocument("git:" + commitURL + repoQuery + pathQuery); p == nil || len(p.Doc.Meta.Commits) != 3 || p.Doc.Meta.CommitIndex != 1 {
		t.Fatalf("newest commit with working changes: %+v", p)
	}
	if _, ok, err := LocalDocument("git:HEAD?repo=" + url.QueryEscape(t.TempDir())); !ok || err == nil {
		t.Fatalf("outside repository: ok=%v err=%v", ok, err)
	}
}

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
		page, ok, err := convertFeedResponse(resp.Request.URL.String(), resp.Header.Get("Content-Type"), body)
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
	if _, ok, err := convertFeedResponse(resp.Request.URL.String(), resp.Header.Get("Content-Type"), body); err != nil || ok || docs.DetectResponse(resp.Request.URL.String(), resp.Header.Get("Content-Type"), body) != docs.HTML {
		t.Fatalf("HTML /feed misclassified: ok=%v err=%v", ok, err)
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

func TestCopyServedFeedBody(t *testing.T) {
	body := []byte(`<rss version="2.0"><channel><title>T</title></channel></rss>`)
	conv := &Page{}
	copyServed(conv, &Page{}, body)
	if !conv.ServedCaptured || conv.ServedSource != string(body) {
		t.Fatalf("served %v %q", conv.ServedCaptured, conv.ServedSource)
	}
	conv = &Page{}
	copyServed(conv, &Page{ServedCaptured: true, ServedSource: "from chrome"}, body)
	if conv.ServedSource != "from chrome" {
		t.Fatalf("served %q", conv.ServedSource)
	}
}
