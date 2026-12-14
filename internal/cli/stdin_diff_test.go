package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/docs"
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

func TestParseOptionsStartDefaultsHome(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	opts, err := parseOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.target != "home:" {
		t.Fatalf("start target = %q, want home:", opts.target)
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
	opts, err := parseOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(opts.stdinDir)
	if !opts.stdinPending || opts.stdinDir == "" {
		t.Fatalf("interactive stdin state: pending=%v dir=%q", opts.stdinPending, opts.stdinDir)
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

func TestDumpReadsSlowAndTricklingPipeToEOF(t *testing.T) {
	for _, tc := range []struct {
		name    string
		initial int
		delay   time.Duration
	}{{"slow start", 0, 100 * time.Millisecond}, {"trickle", 20, 25 * time.Millisecond}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BOBO_CONFIG", "none")
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			old := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = old; r.Close(); w.Close() }()
			go func() {
				if tc.initial > 0 {
					for i := 1; i <= tc.initial; i++ {
						_, _ = fmt.Fprintf(w, "line %03d\n", i)
					}
				}
				time.Sleep(tc.delay)
				start := tc.initial + 1
				for i := start; i <= 162; i++ {
					_, _ = fmt.Fprintf(w, "line %03d\n", i)
					if tc.name == "trickle" {
						time.Sleep(tc.delay)
					}
				}
				_ = w.Close()
			}()
			opts, err := parseOptions([]string{"-dump", "-no-serve"})
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(opts.stdinDir)
			b, err := os.ReadFile(opts.target)
			if err != nil {
				t.Fatal(err)
			}
			if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 162 || lines[len(lines)-1] != "line 162" {
				t.Fatalf("read %d lines; last=%q", len(lines), lines[len(lines)-1])
			}
		})
	}
}

func TestDevNullIsNotStdinDocument(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old; f.Close() }()
	if _, err := parseOptions([]string{"-dump", "-no-serve"}); err == nil || !strings.Contains(err.Error(), "-dump needs a URL") {
		t.Fatalf("/dev/null stdin: %v", err)
	}
}

func TestURLArgumentSkipsTTYLikeStdinStat(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	oldStat := stdinStat
	called := false
	stdinStat = func(*os.File) (os.FileInfo, error) { called = true; return nil, syscall.EINVAL }
	t.Cleanup(func() { stdinStat = oldStat })
	const target = "https://github.com/charmbracelet/bubbletea/blob/master/tea.go"
	opts, err := parseOptions([]string{target})
	if err != nil {
		t.Fatal(err)
	}
	if opts.target != target || opts.stdinPending || opts.stdinDir != "" || called {
		t.Fatalf("argument target=%q stdinPending=%v stdinDir=%q statCalled=%v", opts.target, opts.stdinPending, opts.stdinDir, called)
	}
}

func TestResumeIDSkipsTTYLikeStdinStat(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	oldStat := stdinStat
	called := false
	stdinStat = func(*os.File) (os.FileInfo, error) { called = true; return nil, syscall.EINVAL }
	t.Cleanup(func() { stdinStat = oldStat })
	for _, id := range []string{"0123456789abcdef", "ffffffffffffffff"} {
		opts, err := parseOptions([]string{"-resume", id})
		if err != nil {
			t.Fatal(err)
		}
		if opts.stdinPending || opts.stdinDir != "" || called {
			t.Fatalf("resume %s caused stdin read: pending=%v dir=%q statCalled=%v", id, opts.stdinPending, opts.stdinDir, called)
		}
	}
}

func TestURLArgumentWinsOverDevNullStdin(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old; f.Close() }()
	const target = "https://example.com/"
	opts, err := parseOptions([]string{target})
	if err != nil {
		t.Fatal(err)
	}
	if opts.target != target || opts.stdinPending || opts.stdinDir != "" {
		t.Fatalf("options: target=%q pending=%v dir=%q", opts.target, opts.stdinPending, opts.stdinDir)
	}
}

func TestURLArgumentDoesNotConsumePipeStdin(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.WriteString("keep this input\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old; r.Close() }()
	const target = "https://example.com/"
	opts, err := parseOptions([]string{target})
	if err != nil {
		t.Fatal(err)
	}
	remaining, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if opts.target != target || opts.stdinPending || string(remaining) != "keep this input\n" {
		t.Fatalf("target=%q pending=%v remaining=%q", opts.target, opts.stdinPending, remaining)
	}
}
