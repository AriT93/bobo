package docs

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeNote(t *testing.T, path, id string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(":PROPERTIES:\n:ID:       "+id+"\n:END:\n#+title: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIDResolution(t *testing.T) {
	dir := t.TempDir()
	writeNote(t, filepath.Join(dir, "a.org"), "AAA-1")
	writeNote(t, filepath.Join(dir, "daily", "b.org"), "bbb-2")
	writeNote(t, filepath.Join(dir, ".git", "c.org"), "ccc-3")
	writeNote(t, filepath.Join(dir, "d.txt"), "ddd-4")
	src := "See [[id:aaa-1][A]], [[id:BBB-2][B]], [[id:ccc-3][C]], [[id:ddd-4][D]]."
	base := &url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, "a.org"))}
	out, _, err := convertOrg([]byte(src), base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<a href="file://` + filepath.ToSlash(filepath.Join(dir, "a.org")) + `">A</a>`,
		`<a href="file://` + filepath.ToSlash(filepath.Join(dir, "daily", "b.org")) + `">B</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	if strings.Contains(out, "c.org") || strings.Contains(out, "d.txt") {
		t.Errorf("hidden dir or non-org file resolved:\n%s", out)
	}

	// The index is cached: a note added later is not seen.
	writeNote(t, filepath.Join(dir, "e.org"), "eee-5")
	out, _, _ = convertOrg([]byte("[[id:eee-5][E]]"), base)
	if strings.Contains(out, "<a ") {
		t.Errorf("expected cached index, got %s", out)
	}

	// A remote document has no directory tree: text only.
	remote, _ := url.Parse("https://example.com/notes/a.org")
	out, _, _ = convertOrg([]byte(src), remote)
	if strings.Contains(out, "<a ") || !strings.Contains(out, "A") {
		t.Errorf("remote id: links should be text: %s", out)
	}
}

func TestIDScanLimit(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < maxIDFiles+5; i++ {
		if err := os.WriteFile(filepath.Join(dir, "n"+strings.Repeat("0", 6-len(itoa(i)))+itoa(i)+".org"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeNote(t, filepath.Join(dir, "zzz.org"), "late") // walked last
	if got := scanIDs(dir); len(got) != 0 {
		t.Errorf("scan went past the limit: %v", got)
	}
}

func itoa(i int) string {
	s := ""
	for {
		s = string(rune('0'+i%10)) + s
		if i /= 10; i == 0 {
			return s
		}
	}
}

func TestOrgIncludeDisabled(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.txt")
	os.WriteFile(secret, []byte("TOPSECRET"), 0o600)
	out, _, err := convertOrg([]byte("#+INCLUDE: \""+secret+"\"\nbody\n"), &url.URL{Scheme: "file", Path: filepath.Join(dir, "x.org")})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "TOPSECRET") {
		t.Fatal("#+INCLUDE read a file")
	}
}

func TestMarkdownTitleFallbacks(t *testing.T) {
	base, _ := url.Parse("https://example.com/docs/guide.md")
	if _, m, _ := convertMarkdown([]byte("# Heading *one*\n\ntext"), base); m.Title != "Heading one" {
		t.Errorf("title %q", m.Title)
	}
	if _, m, _ := convertMarkdown([]byte("text only"), base); m.Title != "guide.md" {
		t.Errorf("title %q", m.Title)
	}
	// An unterminated "---" block is a thematic break, not front matter.
	if _, m, _ := convertMarkdown([]byte("---\ntitle: x\n\nbody"), base); m.Title == "x" {
		t.Error("unterminated front matter used")
	}
}

func TestMarkdownTitleHeadingInBody(t *testing.T) {
	base, _ := url.Parse("https://example.com/doc.md")
	for _, tc := range []struct{ src, title string }{
		{"# Markdown Doc\n\ntext", "Markdown Doc"},
		{"---\ntitle: Markdown Doc\n---\n# Markdown Doc\n\ntext", "Markdown Doc"},
	} {
		out, m, err := convertMarkdown([]byte(tc.src), base)
		if err != nil || m.Title != tc.title {
			t.Fatalf("%q: title %q, err %v", tc.src, m.Title, err)
		}
		if !m.TitleInBody || strings.Count(out, "<h1>") != 1 {
			t.Errorf("%q: expected one title heading in the body:\n%s", tc.src, out)
		}
	}
	// A heading that is not the first block, or differs from the front
	// matter title, stays.
	for _, src := range []string{"intro\n\n# Later\n", "---\ntitle: Other\n---\n# Heading\n"} {
		if out, m, _ := convertMarkdown([]byte(src), base); m.TitleInBody || !strings.Contains(out, "<h1>") {
			t.Errorf("%q: expected a heading distinct from the title:\n%s", src, out)
		}
	}
}
