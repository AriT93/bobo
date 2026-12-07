package cli

import (
	"os"
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/docs"
)

func TestLooksLikeDiff(t *testing.T) {
	for _, body := range []string{"diff --git a/a b/a\n", "From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\n", "--- a/a\n+++ b/a\n@@ -1 +1 @@\n"} {
		if !looksLikeDiff([]byte(body)) {
			t.Errorf("not detected: %q", body)
		}
	}
	if looksLikeDiff([]byte("ordinary notes\n--- something\n")) {
		t.Fatal("plain text detected as diff")
	}
}

func TestParseOptionsReadsPipedDiffAsDocument(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.WriteString("diff --git a/a b/a\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old; r.Close() }()
	opts, err := parseOptions([]string{"-dump", "-no-serve"})
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(opts.stdinDir)
	if opts.stdinDir == "" || docs.ByExtension(opts.target) != docs.Diff {
		t.Fatalf("stdin target: %q", opts.target)
	}
	b, err := os.ReadFile(opts.target)
	if err != nil || !strings.HasPrefix(string(b), "diff --git") {
		t.Fatalf("stdin content: %q, %v", b, err)
	}
}
