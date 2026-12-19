package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedKeyDocsCurrent(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", ".."))
	docs, err := os.ReadFile(filepath.Join(root, "docs", "keys.md"))
	if err != nil {
		t.Fatal(err)
	}
	man, err := os.ReadFile(filepath.Join(root, "man", "bobo.1"))
	if err != nil {
		t.Fatal(err)
	}
	texi, err := os.ReadFile(filepath.Join(root, "man", "keys.texi"))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	for _, dir := range []string{"docs", "man"} {
		if err := os.MkdirAll(filepath.Join(tmp, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, "docs", "keys.md"), docs, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "man", "bobo.1"), man, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "man", "keys.texi"), texi, 0644); err != nil {
		t.Fatal(err)
	}
	if err := generate(tmp); err != nil {
		t.Fatal(err)
	}
	gotDocs, err := os.ReadFile(filepath.Join(tmp, "docs", "keys.md"))
	if err != nil {
		t.Fatal(err)
	}
	gotMan, err := os.ReadFile(filepath.Join(tmp, "man", "bobo.1"))
	if err != nil {
		t.Fatal(err)
	}
	gotTexi, err := os.ReadFile(filepath.Join(tmp, "man", "keys.texi"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(docs, gotDocs) {
		t.Error("docs/keys.md is stale; run go generate ./...")
	}
	if !bytes.Equal(man, gotMan) {
		t.Error("man/bobo.1 KEYS region is stale; run go generate ./...")
	}
	if !bytes.Equal(texi, gotTexi) {
		t.Error("man/keys.texi is stale; run go generate ./...")
	}
	if !strings.Contains(string(docs), "<code>&#124;</code>") {
		t.Error("pipe key must render as a literal pipe")
	}
	for _, alias := range []string{"shift+h", "shift+o", "shift+g", "shift+v", "shift+n", "shift+y", "shift+m"} {
		if strings.Contains(string(docs), alias) || strings.Contains(string(man), alias) {
			t.Errorf("generated references contain redundant alias %q", alias)
		}
	}
}
