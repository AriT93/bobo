package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	for _, c := range []struct{ title, url, want string }{
		{"Hello, World! — Café 2026", "https://x.test/", "hello-world-café-2026"},
		{"  ", "https://www.example.com/a", "www-example-com"},
		{"", "", "page"},
		{"../../etc/passwd", "", "etc-passwd"},
		{strings.Repeat("ab ", 40), "", strings.Repeat("ab-", 20)[:59]},
	} {
		if got := Slug(c.title, c.url); got != c.want {
			t.Errorf("Slug(%q, %q) = %q, want %q", c.title, c.url, got, c.want)
		}
	}
}

func TestSaveHTMLIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "p.html")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old content that is longer"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := SaveHTML(path, "<html></html>\n"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
	if b, _ := os.ReadFile(path); string(b) != "<html></html>\n" {
		t.Errorf("content %q", b)
	}
	deep := filepath.Join(t.TempDir(), "a", "b", "c.html")
	if err := SaveHTML(deep, "x"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Dir(deep)); fi.Mode().Perm() != 0700 {
		t.Errorf("dir mode %v", fi.Mode())
	}
}

func TestSaveHTMLReplacesSymlinkWithoutFollowingIt(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	path := filepath.Join(dir, "export.html")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := SaveHTML(path, "new"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("symlink target changed: %q", got)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("destination not replaced: %v, %v", fi, err)
	}
}
