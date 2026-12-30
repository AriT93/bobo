package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "state", "bobo", "history.tsv"), false)
}

func TestAppendAndLoad(t *testing.T) {
	s := newStore(t)
	at := time.Unix(1700000000, 0)
	want := []Entry{
		{Time: at, URL: "https://a.test/", Title: "A", Line: 0},
		{Time: at.Add(time.Second), URL: "https://b.test/x?q=1", Title: "B page", Line: 42, Anchor: "the top line"},
	}
	for _, e := range want {
		if err := s.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	for i := range want {
		if !got[i].Time.Equal(want[i].Time) || got[i].URL != want[i].URL || got[i].Title != want[i].Title || got[i].Line != want[i].Line || got[i].Anchor != want[i].Anchor {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	data, _ := os.ReadFile(s.Path())
	if line, _, _ := strings.Cut(string(data), "\n"); line != "1700000000\thttps://a.test/\tA\t0\t" {
		t.Errorf("line = %q", line)
	}
}

func TestTwoStoresAppendConcurrently(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "history.tsv")
	a, b := New(p, false), New(p, false)
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i, store := range []*Store{a, b} {
		go func(i int, store *Store) {
			<-start
			for j := range 100 {
				if err := store.Append(Entry{Time: time.Unix(int64(j), 0), URL: fmt.Sprintf("https://%d-%d.test/", i, j)}); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}(i, store)
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := a.Load()
	if err != nil || len(got) != 200 {
		t.Fatalf("Load got %d entries, %v", len(got), err)
	}
}

func TestLongHistoryLineDoesNotHideLaterEntries(t *testing.T) {
	s := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	data := format(Entry{Time: time.Unix(1, 0), URL: "https://long.test/", Title: strings.Repeat("x", 2<<20)}) + format(Entry{Time: time.Unix(2, 0), URL: "https://later.test/"})
	if err := os.WriteFile(s.Path(), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || len(got) != 2 || got[1].URL != "https://later.test/" {
		t.Fatalf("Load returned %d entries, %v", len(got), err)
	}
}

func TestAppendBoundsTitleAndSkipsLongURL(t *testing.T) {
	s := newStore(t)
	title := strings.Repeat("a", 4095) + "é" + "z"
	if err := s.Append(Entry{Time: time.Unix(1, 0), URL: "https://title.test/", Title: title}); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(Entry{Time: time.Unix(2, 0), URL: "https://" + strings.Repeat("a", 64<<10)}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || len(got) != 1 || len(got[0].Title) != 4095 || !strings.HasSuffix(got[0].Title, "a") {
		t.Fatalf("Load = %#v, %v", got, err)
	}
}

func TestTruncateRunesKeepsInvalidByteAtLimit(t *testing.T) {
	title := strings.Repeat("a", 4095) + string([]byte{0xff}) + "z"
	got := truncateRunes(title, 4096)
	if len(got) != 4096 || got[4095] != 0xff {
		t.Fatalf("truncated title ends with %x, length %d", got[len(got)-1], len(got))
	}
}

func TestLoadWorksInReadOnlyDirectory(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "history.tsv")
	if err := os.WriteFile(p, []byte(format(Entry{Time: time.Unix(1, 0), URL: "https://saved.test"})), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	probe, err := os.OpenFile(filepath.Join(dir, "probe"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		probe.Close()
		os.Remove(probe.Name())
		t.Skip("effective user can write to read-only directory")
	}
	defer os.Chmod(dir, 0o700)
	entries, err := New(p, false).Load()
	if err != nil || len(entries) != 1 {
		t.Fatalf("Load = %#v, %v", entries, err)
	}
}

func TestEscape(t *testing.T) {
	s := newStore(t)
	title := "tab\there\nnew\rline back\\slash \x1b[31mred\x07"
	anchor := `a\tb`
	if err := s.Append(Entry{Time: time.Unix(1, 0), URL: "https://e.test/", Title: title, Anchor: anchor}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(s.Path())
	if n := strings.Count(string(data), "\n"); n != 1 {
		t.Fatalf("file has %d newlines: %q", n, data)
	}
	if n := strings.Count(string(data), "\t"); n != 4 {
		t.Fatalf("file has %d tabs: %q", n, data)
	}
	if strings.ContainsAny(string(data), "\x1b\x07\r") {
		t.Fatalf("control characters written: %q", data)
	}
	got, _ := s.Load()
	if want := "tab\there\nnew\rline back\\slash [31mred"; got[0].Title != want {
		t.Errorf("title = %q, want %q", got[0].Title, want)
	}
	if got[0].Anchor != anchor {
		t.Errorf("anchor = %q, want %q", got[0].Anchor, anchor)
	}
}

func TestSkipsUserinfo(t *testing.T) {
	s := newStore(t)
	for _, u := range []string{"https://user:pw@a.test/", "https://user@a.test/"} {
		if err := s.Append(Entry{Time: time.Now(), URL: u}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Fatalf("file written for userinfo URLs: %v", err)
	}
}

func TestPersistenceURLPolicy(t *testing.T) {
	s := newStore(t)
	if err := s.Append(Entry{Time: time.Now(), URL: "https://example.test/?q=go&token=secret#section&auth=secret"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(Entry{Time: time.Now(), URL: "https://id.test/callback?code=secret&state=xyz"}); err != nil {
		t.Fatal(err)
	}
	entries, err := s.Load()
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %#v, %v", entries, err)
	}
	if entries[0].URL != "https://example.test/?q=go#section" {
		t.Fatalf("stored URL = %q", entries[0].URL)
	}
}

func TestPermissions(t *testing.T) {
	s := newStore(t)
	if err := s.Append(Entry{Time: time.Now(), URL: "https://a.test/"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(s.Path()))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v, want 0700", di.Mode().Perm())
	}
	// A file created looser by something else is tightened on append.
	os.Chmod(s.Path(), 0o644)
	s.Append(Entry{Time: time.Now(), URL: "https://b.test/"})
	fi, _ = os.Stat(s.Path())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode after append %v, want 0600", fi.Mode().Perm())
	}
}

func TestCompact(t *testing.T) {
	s := newStore(t)
	var sb strings.Builder
	for i := range CompactAt + 1 {
		sb.WriteString(format(Entry{Time: time.Unix(int64(i), 0), URL: fmt.Sprintf("https://u%d.test/", i%3), Line: i}))
	}
	os.MkdirAll(filepath.Dir(s.Path()), 0o700)
	os.WriteFile(s.Path(), []byte(sb.String()), 0o600)

	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Load()
	if len(all) != 3 {
		t.Fatalf("after compact %d entries, want 3", len(all))
	}
	// The newest entry per URL survives, in file order.
	for i, e := range all {
		if want := CompactAt - 2 + i; e.Line != want {
			t.Errorf("entry %d line %d, want %d", i, e.Line, want)
		}
	}
	stats, err := s.Stats()
	if err != nil || len(stats) != 3 || stats[0].Visits+stats[1].Visits+stats[2].Visits != CompactAt+1 {
		t.Fatalf("compacted Stats = %+v, %v", stats, err)
	}
	fi, _ := os.Stat(s.Path())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("compacted file mode %v", fi.Mode().Perm())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.Path()), ".history-*.tsv"))
	if len(left) != 0 {
		t.Errorf("temp file left behind: %v", left)
	}
}

func TestCompactBelowLimitLeavesFile(t *testing.T) {
	s := newStore(t)
	for i := range 3 {
		s.Append(Entry{Time: time.Unix(int64(i), 0), URL: "https://a.test/"})
	}
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.Load(); len(all) != 3 {
		t.Fatalf("compacted below the limit: %d entries", len(all))
	}
}

func TestPrivateWritesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bobo", "history.tsv")
	s := New(path, true)
	if err := s.Append(Entry{Time: time.Now(), URL: "https://a.test/"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("private store wrote %v", entries)
	}
	// Reads ignore an existing file too.
	New(path, false).Append(Entry{Time: time.Now(), URL: "https://a.test/"})
	if all, _ := s.Load(); len(all) != 0 {
		t.Fatalf("private store read %d entries", len(all))
	}
	if _, ok := s.Last("https://a.test/"); ok {
		t.Fatal("private store found an entry")
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("private Clear removed the file")
	}
}

func TestLatestLastAndClear(t *testing.T) {
	s := newStore(t)
	s.Append(Entry{Time: time.Unix(1, 0), URL: "https://a.test/", Line: 1})
	s.Append(Entry{Time: time.Unix(2, 0), URL: "https://b.test/", Line: 2})
	s.Append(Entry{Time: time.Unix(3, 0), URL: "https://a.test/", Line: 3})
	l, _ := s.Latest()
	if len(l) != 2 || l[0].URL != "https://a.test/" || l[0].Line != 3 || l[1].URL != "https://b.test/" {
		t.Fatalf("Latest = %+v", l)
	}
	if e, ok := s.Last("https://a.test/"); !ok || e.Line != 3 {
		t.Fatalf("Last = %+v %v", e, ok)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Fatal("Clear left the file")
	}
	if err := s.Clear(); err != nil {
		t.Fatalf("second Clear: %v", err)
	}
}

func TestMatch(t *testing.T) {
	es := []Entry{
		{URL: "https://go.dev/blog/go1.22", Title: "Go 1.22 is released"},
		{URL: "https://example.com/", Title: "Example Domain"},
		{URL: "https://go.dev/doc/", Title: "Documentation"},
	}
	got := Match(es, "GO dev", 8)
	if len(got) != 2 || got[0].Title != "Go 1.22 is released" || got[1].Title != "Documentation" {
		t.Fatalf("Match = %+v", got)
	}
	if got := Match(es, "domain", 8); len(got) != 1 || got[0].URL != "https://example.com/" {
		t.Fatalf("title match = %+v", got)
	}
	if got := Match(es, "go", 1); len(got) != 1 {
		t.Fatalf("limit ignored: %d", len(got))
	}
	if got := Match(es, "  ", 8); got != nil {
		t.Fatalf("empty query matched %d", len(got))
	}
}

func TestStats(t *testing.T) {
	s := newStore(t)
	for _, u := range []string{"https://a.test/", "https://b.test/", "https://a.test/"} {
		if err := s.Append(Entry{Time: time.Unix(10, 0), URL: u}); err != nil {
			t.Fatal(err)
		}
	}
	last := time.Unix(20, 0)
	if err := s.SavePosition(Entry{Time: last, URL: "https://a.test/", Line: 42}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Stats()
	if err != nil || len(got) != 2 || got[0].Visits != 2 || !got[0].Time.Equal(last) || got[0].Line != 42 || got[1].Visits != 1 {
		t.Fatalf("Stats = %+v, %v", got, err)
	}
	if got, err := New(s.Path(), true).Stats(); err != nil || len(got) != 0 {
		t.Fatalf("private Stats = %+v, %v", got, err)
	}
}
