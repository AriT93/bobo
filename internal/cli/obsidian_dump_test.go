//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObsidianDumpCLI(t *testing.T) {
	dir := t.TempDir()
	vault := filepath.Join(dir, "Test Vault")
	record := filepath.Join(dir, "argv")
	binary := filepath.Join(dir, "obsidian")
	const script = `#!/bin/sh
printf '%s\n' "$@" > "$BOBO_TEST_OBSIDIAN_ARGS"
if [ "$BOBO_TEST_OBSIDIAN_FAIL" = 1 ]; then
    printf '%s\n' 'Obsidian app is not running' >&2
    exit 7
fi
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(dir, "article.md")
	if err := os.WriteFile(page, []byte("# Test title\n\nPage text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BOBO_TEST_OBSIDIAN_ARGS", record)
	t.Setenv("BOBO_OBSIDIAN_FOLDER", "Clippings")
	t.Setenv("BOBO_OBSIDIAN_OPEN", "cli")
	t.Setenv("BOBO_TEST_OBSIDIAN_FAIL", "0")

	args := []string{"-no-serve", "-dump", "-format", "obsidian", "-vault", vault, page}
	out, stderr, err := runCapture(t, args...)
	if err != nil || !strings.Contains(out, "Page text") {
		t.Fatalf("dump = %q, stderr = %q, error = %v", out, stderr, err)
	}
	files, err := os.ReadDir(filepath.Join(vault, "Clippings"))
	if err != nil || len(files) != 1 {
		t.Fatalf("saved files = %v, %v", files, err)
	}
	want := "open\npath=Clippings/" + files[0].Name() + "\nvault=Test Vault\n"
	if got, err := os.ReadFile(record); err != nil || string(got) != want {
		t.Fatalf("argv = %q, %v, want %q", got, err, want)
	}

	t.Setenv("BOBO_TEST_OBSIDIAN_FAIL", "1")
	_, _, err = runCapture(t, args...)
	if err == nil || !strings.Contains(err.Error(), "exit status 7: Obsidian app is not running") {
		t.Fatalf("CLI failure = %v", err)
	}
	if files, err := os.ReadDir(filepath.Join(vault, "Clippings")); err != nil || len(files) != 2 {
		t.Fatalf("saved files after open failure = %v, %v", files, err)
	}

	t.Setenv("BOBO_TEST_OBSIDIAN_FAIL", "0")
	out, stderr, err = runCapture(t, append(args, page)...)
	if err != nil || strings.Count(out, "\nPage text\n") != 2 {
		t.Fatalf("batch dump = %q, stderr = %q, error = %v", out, stderr, err)
	}
	if files, err := os.ReadDir(filepath.Join(vault, "Clippings")); err != nil || len(files) != 4 {
		t.Fatalf("saved files after batch dump = %v, %v", files, err)
	}
}
