package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/reader"
)

func TestOrg(t *testing.T) {
	p, err := reader.Parse(`<h2>Heading</h2><p>Hello <a href="/next">next</a>.</p><ul><li>Item</li></ul><pre>a
b</pre>`, "https://example.org/final", "Title\nline")
	if err != nil {
		t.Fatal(err)
	}
	res := p.RenderOrg(reader.Reader)
	if res.Mode != reader.Page {
		t.Fatal("expected fallback")
	}
	got := Org(res, "https://example.org/final", time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC))
	want := "#+title: Title line\n#+source: https://example.org/final\n#+date: [2026-11-27 Fri]\n\n** Heading\n\nHello [[https://example.org/next][next]].\n\n- Item\n\n#+begin_example\n  a\n  b\n#+end_example\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	dir := filepath.Join(t.TempDir(), "exports")
	first, err := SaveOrg(dir, got)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveOrg(dir, "second")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("overwrote export")
	}
	data, err := os.ReadFile(first)
	if err != nil || string(data) != got {
		t.Fatalf("saved: %q, %v", data, err)
	}
	if _, err := SaveOrg(first, "bad"); err == nil {
		t.Fatal("expected invalid directory error")
	}
	t.Chdir(t.TempDir())
	name, err := SaveOrg("", "default")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, ".org") {
		t.Fatal(name)
	}
	if _, err := os.Stat(name); err != nil {
		t.Fatal(err)
	}
}
