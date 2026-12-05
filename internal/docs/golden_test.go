package docs_test

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/reader"
)

var update = flag.Bool("update", false, "rewrite golden files")

// renderFixture converts a fixture and renders it at width 72 the way
// -dump does. Absolute testdata paths in links become TESTDATA.
func renderFixture(t *testing.T, rel string, mode reader.Mode) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("testdata", rel))
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	base := &url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	kind := docs.Detect(abs, "")
	htmlDoc, info, err := docs.Load(kind, body, base)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := reader.ParseDocument(htmlDoc, base.String(), info.Meta.Title, info)
	if err != nil {
		t.Fatal(err)
	}
	res := parsed.Render(mode, 72, false)
	var sb strings.Builder
	fmt.Fprintf(&sb, "title: %s\nbyline: %s\nmode: %s\ndoc_type: %s\n\n", res.Title, res.Byline, res.Mode, res.DocType)
	for _, l := range res.Plain {
		sb.WriteString(l + "\n")
	}
	sb.WriteString("\nLinks:\n")
	root, _ := filepath.Abs("testdata")
	for _, l := range res.Links {
		fmt.Fprintf(&sb, "[%d] %s\n", l.N, strings.ReplaceAll(l.URL, filepath.ToSlash(root), "TESTDATA"))
	}
	return sb.String()
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs; got:\n%s", name, got)
	}
}

func TestGoldenMarkdown(t *testing.T) {
	got := renderFixture(t, "sample.md", reader.Reader)
	checkGolden(t, "sample.md.golden", got)
	for _, want := range []string{"title: Sample Notes", "byline: Ann Writer", "[x] done task", "[ ] open task", "nested a", "<div class=\"raw\">raw html</div>", "Inline <b>tag</b> stays text.", "fmt.Println(\"<hi>\")", "alpha", "TESTDATA/other.md", "https://example.com/page"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(got, "tags: [a, b]") {
		t.Error("front matter shown")
	}
}

func TestGoldenOrg(t *testing.T) {
	got := renderFixture(t, "vault/sample.org", reader.Reader)
	checkGolden(t, "sample.org.golden", got)
	for _, want := range []string{"title: Sample Org Note", "byline: Ann Writer", "Tags: project, notes", "[X] written", "[ ] reviewed",
		`print("hello <world>")`, "<script>alert(1)</script>", "beta", "The footnote text.", "missing id", "Some Page",
		"TESTDATA/vault/other.org", "TESTDATA/vault/sub/deep.org"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"hidden value", ":PROPERTIES:", "root:", "Sample Org Note\n\n* Sample Org Note"} {
		if strings.Contains(got, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	// file: and id: links both reach deep.org, so they share link [2].
	if !strings.Contains(got, "a deep\nsection[2], by id[2]") || !strings.Contains(got, "[2] file://TESTDATA/vault/sub/deep.org") {
		t.Error("want file: and id: links both resolved to deep.org")
	}
}

func TestSourceView(t *testing.T) {
	got := renderFixture(t, "sample.md", reader.Page)
	if !strings.Contains(got, "mode: page") || !strings.Contains(got, "title: \"Sample Notes\"") || !strings.Contains(got, "| alpha | 1 |") {
		t.Errorf("source view:\n%s", got)
	}
}
