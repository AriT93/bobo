package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/ui"
)

func TestCaptureUsage(t *testing.T) {
	t.Setenv("BOBO_EMACSCLIENT", "emacsclient")
	for _, args := range [][]string{
		{"-capture", "example.org"},
		{"-capture", "-dump", "example.org"},
		{"-capture", "-dump", "-format", "plain", "example.org"},
		{"-capture", "-dump", "-format", "org", "-json", "example.org"},
	} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d, want 2", args, got)
		}
	}
	t.Setenv("BOBO_EMACSCLIENT", " ")
	if got := exitCode(runTest([]string{"-capture", "-dump", "-format", "org", "example.org"})); got != 2 {
		t.Errorf("unset BOBO_EMACSCLIENT: code %d, want 2", got)
	}
}

func TestOpenCaptured(t *testing.T) {
	var calls [][]string
	var fail error
	run := func(argv []string) error {
		calls = append(calls, argv)
		return fail
	}
	if err := openCaptured(dumpOpts{run: runnerFunc(run)}, "/x/bobo-1.org"); err != nil || len(calls) != 0 {
		t.Fatalf("without -capture: err %v, calls %q", err, calls)
	}
	do := dumpOpts{capture: []string{"emacsclient", "-s", "deck"}, run: runnerFunc(run)}
	if err := openCaptured(do, "/x y;z/bobo-1.org"); err != nil {
		t.Fatal(err)
	}
	want := []string{"emacsclient", "-s", "deck", "-n", "/x y;z/bobo-1.org"}
	if len(calls) != 1 || !reflect.DeepEqual(calls[0], want) {
		t.Fatalf("calls %q, want %q", calls, want)
	}
	fail = os.ErrNotExist
	if got := exitCode(openCaptured(do, "/x/bobo-1.org")); got != 3 {
		t.Fatalf("client failure: code %d, want 3", got)
	}
}

// runnerFunc adapts a plain argv function to ui.Runner for tests.
func runnerFunc(f func([]string) error) ui.Runner {
	return func(_ context.Context, argv []string) error { return f(argv) }
}

// TestCaptureDumpEndToEnd runs -dump -format org -capture with Chrome and a
// fake client script. Stdout must still hold the Org document.
func TestCaptureDumpEndToEnd(t *testing.T) {
	chrome := dumpChrome(t)
	root := t.TempDir()
	dir := filepath.Join(root, "exports")
	rec := filepath.Join(root, "argv.txt")
	script := filepath.Join(root, "fake-emacsclient")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+rec+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOBO_EXPORT_DIR", dir)
	t.Setenv("BOBO_EMACSCLIENT", script)

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	args := []string{"-dump", "-format", "org", "-capture", "-settle", "100ms", "-chrome", chrome, "data:text/html,<p>Captured body</p>"}
	if os.Getuid() == 0 {
		args = append([]string{"-no-sandbox"}, args...)
	}
	err := runTest(args)
	w.Close()
	os.Stdout = old
	stdout := <-done
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stdout, ":PROPERTIES:\n") || !strings.Contains(stdout, "Captured body") {
		t.Fatalf("stdout changed: %q", stdout)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("%d exports, want 1", len(entries))
	}
	saved := filepath.Join(dir, entries[0].Name())
	data, err := os.ReadFile(saved)
	if err != nil || !bytes.Equal(data, []byte(stdout)) {
		t.Fatalf("saved file differs from stdout: %v", err)
	}
	got, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("client did not run: %v", err)
	}
	if want := "-n\n" + saved + "\n"; string(got) != want {
		t.Fatalf("argv lines %q, want %q", got, want)
	}
}
