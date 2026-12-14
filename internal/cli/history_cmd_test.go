package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/history"
	"git.turetzky.org/bobo/bobo/internal/pagecache"
)

func TestHistoryCmdListAndClear(t *testing.T) {
	h := history.New(filepath.Join(t.TempDir(), "bobo", "history.tsv"), false)
	h.Append(history.Entry{Time: time.Unix(100, 0).UTC(), URL: "https://a.test/", Title: "A\ttitle"})
	h.Append(history.Entry{Time: time.Unix(200, 0).UTC(), URL: "https://b.test/"})
	h.Append(history.Entry{Time: time.Unix(300, 0).UTC(), URL: "https://a.test/", Title: "A again", Line: 9})

	var out, errw bytes.Buffer
	if err := historyCmd(&out, &errw, h, false); err != nil {
		t.Fatal(err)
	}
	want := time.Unix(300, 0).Format(time.RFC3339) + " https://a.test/ A again\n" +
		time.Unix(200, 0).Format(time.RFC3339) + " https://b.test/\n"
	if out.String() != want {
		t.Fatalf("list:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	if err := historyCmd(&out, &errw, h, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.Path()); !os.IsNotExist(err) {
		t.Fatal("history file still exists")
	}
	if out.Len() != 0 {
		t.Fatalf("clear wrote to stdout: %q", out.String())
	}
}

func TestHistoryUsage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, args := range [][]string{
		{"-history", "-history-clear"},
		{"-history", "example.org"},
		{"-history", "-dump", "example.org"},
		{"-history", "-private"},
		{"-history-clear", "-private"},
	} {
		if got := exitCode(runTest(args)); got != 2 {
			t.Errorf("%v: code %d", args, got)
		}
	}
	t.Setenv("BOBO_PRIVATE", "1")
	if got := exitCode(runTest([]string{"-history"})); got != 2 {
		t.Errorf("BOBO_PRIVATE=1 -history: code %d", got)
	}
	// The flag wins over the environment.
	if got := exitCode(runTest([]string{"-private=false", "-history-clear"})); got != 0 {
		t.Errorf("-private=false over BOBO_PRIVATE: code %d", got)
	}
}

func TestPrivateOpensNoHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	if openHistory(true) != nil {
		t.Fatal("private mode opened a history store")
	}
	if h := openHistory(false); h == nil || h.Path() != filepath.Join(dir, "bobo", "history.tsv") {
		t.Fatalf("store path %v", h)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("opening history wrote %v", entries)
	}
}

func TestCachePurgeCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	p := pagecache.Policy{Dir: filepath.Join(dir, "bobo"), MaxBytes: 1 << 20}
	u := "https://example.test/"
	p.Save(u, "", &browser.Page{URL: u, HTML: "<p>cached</p>", HTTPStatus: 200, FetchedAt: time.Now()})
	if got := exitCode(runTest([]string{"-cache-purge"})); got != 0 {
		t.Fatalf("purge exit = %d", got)
	}
	p.Offline = true
	if _, err := p.Lookup(u, "", false); !errors.Is(err, pagecache.ErrMiss) {
		t.Fatalf("purged cache lookup: %v", err)
	}
}
