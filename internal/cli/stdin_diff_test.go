package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestParseOptionsIdlePipeDoesNotBlock(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old; r.Close(); w.Close() }()
	done := make(chan error, 1)
	go func() { _, err := parseOptions(nil); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("parseOptions blocked on an idle pipe")
	}
}

func TestParseOptionsCleansStdinTempOnValidationError(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("diff --git a/a b/a\n")
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old; r.Close() }()
	if _, err = parseOptions([]string{"-dump", "-width", "0"}); err == nil {
		t.Fatal("expected invalid width")
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() && filepath.Base(e.Name()) != "." {
			t.Errorf("stdin temp directory leaked: %s", e.Name())
		}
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
