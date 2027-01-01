package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/docs"
	_ "github.com/AriT93/bobo/internal/epub"
)

func TestCoverage(t *testing.T) {
	var stuck, varied strings.Builder
	for i := range 200 {
		fmt.Fprintf(&stuck, `{"screen":"page\n\u001b[1mfollow: %s\u001b[0m\n  \n"}`+"\n", strings.Repeat("x", i%40))
		fmt.Fprintf(&varied, `{"screen":"page\nline %s 5%%"}`+"\n", strings.Repeat("x", i%40))
	}
	end := `{"error":{"kind":"time_limit"}}` + "\n"

	c, err := measure(strings.NewReader(stuck.String() + end))
	if err != nil || c.steps != 200 || len(c.screens) != 1 {
		t.Fatalf("one prompt: %d steps, %d screens, %v", c.steps, len(c.screens), err)
	}
	if c.check() == nil {
		t.Error("a run that stays in one prompt passed")
	}
	c, err = measure(strings.NewReader(varied.String() + end))
	if err != nil || len(c.screens) != 40 || c.check() != nil {
		t.Errorf("varied run: %d screens, %v, %v", len(c.screens), err, c.check())
	}
	if _, err := measure(strings.NewReader("not json\n")); err == nil {
		t.Error("a broken trace was accepted")
	}
}

func TestPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.epub")
	if err := writeBook(path); err != nil {
		t.Fatal(err)
	}
	book, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, meta, err := docs.Convert(docs.EPUB, book, nil); err != nil || meta.Title != "Test book" || meta.Chapters != 8 {
		t.Errorf("book: %+v, %v", meta, err)
	}
	names := map[string]bool{}
	for _, r := range runs {
		if names[r.name()] {
			t.Errorf("two runs are named %s", r.name())
		}
		names[r.name()] = true
		if r.page == "book.epub" {
			continue
		}
		if _, err := files.ReadFile("pages/" + r.page); err != nil {
			t.Error(err)
		}
	}
}
