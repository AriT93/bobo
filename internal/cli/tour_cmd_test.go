package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/tour"
)

func TestLaterListClear(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	path := filepath.Join(dir, "bobo", "tour.tsv")

	if err := runTest([]string{"-later", "https://a.test/", "b.test"}); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(t.TempDir(), "urls.txt")
	os.WriteFile(list, []byte("https://c.test/\n\nhttps://a.test/\n"), 0o600)
	if err := runTest([]string{"-later", "-urls-from", list}); err != nil {
		t.Fatal(err)
	}
	store := tour.New(path)
	store.Add([]tour.Item{{URL: "https://d.test/", Title: "D page"}})

	var out bytes.Buffer
	if err := tourListCmd(&out, store); err != nil {
		t.Fatal(err)
	}
	want := "https://a.test/\nhttps://b.test\nhttps://c.test/\nhttps://d.test/ D page\n"
	if out.String() != want {
		t.Fatalf("list:\n%s\nwant:\n%s", out.String(), want)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("tour file %v %v", fi, err)
	}

	if err := runTest([]string{"-tour-clear"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("tour file still exists")
	}
}

func TestLaterStatusAndUserinfo(t *testing.T) {
	store := tour.New(filepath.Join(t.TempDir(), "bobo", "tour.tsv"))
	var errw bytes.Buffer
	if err := laterCmd(&errw, store, []string{"https://a.test/", "https://u:secret@b.test/", "https://a.test/"}); err != nil {
		t.Fatal(err)
	}
	want := "bobo: not queued (credentials in URL): https://b.test/\nbobo: queued 1 (tour: 1)\n"
	if errw.String() != want {
		t.Fatalf("stderr %q, want %q", errw.String(), want)
	}
}

func TestTourUsage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, args := range [][]string{
		{"-later"},
		{"-later", "two search words"},
		{"-later", "-dump", "https://a.test/"},
		{"-later", "-tour"},
		{"-tour-list", "-tour-clear"},
		{"-tour", "https://a.test/"},
		{"-tour-list", "https://a.test/"},
		{"-tour", "-serve"},
		{"-later", "-urls-from", "x", "https://a.test/"},
		{"-later", "-history"},
	} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
}
