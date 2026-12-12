package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObsidianSaveAndSanitize(t *testing.T) {
	res := testPage(t)
	got := Obsidian(res, "https://example.org", testDate, ObsidianOptions{})
	if !strings.Contains(got, "title: \"Page\"") || !strings.Contains(got, "tags:\n  - \"clippings\"") || !strings.Contains(got, "Body text") {
		t.Fatalf("note = %q", got)
	}
	dir := filepath.Join(t.TempDir(), "Clippings")
	name := ObsidianName("../bad:/title", "")
	first, err := SaveObsidian(dir, name, got)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveObsidian(dir, name, got)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(first) != dir || first == second || !strings.HasSuffix(second, " 2.md") {
		t.Fatalf("paths: %q, %q", first, second)
	}
	info, err := os.Stat(first)
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatalf("mode: %v %v", info, err)
	}
}
