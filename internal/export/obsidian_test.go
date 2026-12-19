package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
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

func TestMarkdownExportsKeepLinkPunctuation(t *testing.T) {
	const input = `<p>Visit the <a href="/download">download page</a>.</p>
<div>See the <a href="/notes">release notes</a><div style="display: inline">.</div></div>
<div>Another block.</div>`
	page, err := reader.Parse(input, "https://example.org", "Links")
	if err != nil {
		t.Fatal(err)
	}
	res := page.Render(reader.Page, 20, false)
	for name, got := range map[string]string{
		"markdown": Markdown(res),
		"obsidian": Obsidian(res, "https://example.org", testDate, ObsidianOptions{}),
	} {
		for _, want := range []string{
			"Visit the [download page][1].\n",
			"See the [release notes][2].\nAnother block.",
			"[2]: https://example.org/notes\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing %q in %q", name, want, got)
			}
		}
	}
}
