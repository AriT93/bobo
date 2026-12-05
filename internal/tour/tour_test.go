package tour

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "state", "bobo", "tour.tsv"))
}

func urls(q []Item) []string {
	out := make([]string, len(q))
	for i, it := range q {
		out[i] = it.URL
	}
	return out
}

func TestFIFOAndDedup(t *testing.T) {
	s := newStore(t)
	added, total, err := s.Add([]Item{{URL: "https://a.test/", Title: "A"}, {URL: "https://b.test/"}, {URL: "https://a.test/"}})
	if err != nil || added != 2 || total != 2 {
		t.Fatalf("Add = %d %d %v", added, total, err)
	}
	added, total, _ = s.Add([]Item{{URL: "https://b.test/"}, {URL: "https://c.test/"}})
	if added != 1 || total != 3 {
		t.Fatalf("second Add = %d %d", added, total)
	}
	q, _ := s.List()
	if got := strings.Join(urls(q), " "); got != "https://a.test/ https://b.test/ https://c.test/" {
		t.Fatalf("queue %s", got)
	}
	if q[0].Title != "A" {
		t.Errorf("title %q", q[0].Title)
	}
	for i, want := range []string{"https://a.test/", "https://b.test/", "https://c.test/"} {
		it, left, ok, err := s.Pop()
		if err != nil || !ok || it.URL != want || left != 2-i {
			t.Fatalf("Pop %d = %+v %d %v %v", i, it, left, ok, err)
		}
	}
	if _, _, ok, _ := s.Pop(); ok {
		t.Fatal("Pop on empty queue")
	}
	// A popped URL can be queued again; it goes to the tail.
	s.Add([]Item{{URL: "https://c.test/"}, {URL: "https://a.test/"}})
	if q, _ := s.List(); strings.Join(urls(q), " ") != "https://c.test/ https://a.test/" {
		t.Fatalf("requeue %v", urls(q))
	}
}

func TestSkipsUnsafeURLsAndCleansTitles(t *testing.T) {
	s := newStore(t)
	added, _, _ := s.Add([]Item{{URL: "https://u:p@a.test/"}, {URL: "https://a.test/\tx"}, {URL: ""}, {URL: "https://ok.test/", Title: "a\tb\nc \x1b[31m"}})
	if added != 1 {
		t.Fatalf("added %d", added)
	}
	q, _ := s.List()
	if len(q) != 1 || q[0].Title != "a b c [31m" {
		t.Fatalf("queue %+v", q)
	}
	data, _ := os.ReadFile(s.Path())
	if strings.Count(string(data), "\n") != 1 || strings.Count(string(data), "\t") != 3 {
		t.Fatalf("file %q", data)
	}
}

func TestPermissionsAndClear(t *testing.T) {
	s := newStore(t)
	s.Add([]Item{{URL: "https://a.test/"}})
	fi, err := os.Stat(s.Path())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v %v", fi, err)
	}
	if di, _ := os.Stat(filepath.Dir(s.Path())); di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", di.Mode().Perm())
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 0 {
		t.Fatal("queue not empty after Clear")
	}
	if err := s.Clear(); err != nil {
		t.Fatalf("second Clear: %v", err)
	}
}

// TestConcurrentAppend models `bobo -later` processes appending while the
// TUI pops: each writer has its own Store, as a separate process would.
// O_APPEND keeps every line whole and no add is lost.
func TestConcurrentAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bobo", "tour.tsv")
	const writers, each = 8, 25
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			s := New(path)
			for i := range each {
				if _, _, err := s.Add([]Item{{URL: fmt.Sprintf("https://w%d.test/%d", w, i)}}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	tui := New(path)
	popped := map[string]bool{}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if it, _, ok, err := tui.Pop(); err != nil {
			t.Fatal(err)
		} else if ok {
			popped[it.URL] = true
		}
	}
	rest, _ := tui.List()
	for _, it := range rest {
		if popped[it.URL] {
			t.Errorf("%s both popped and queued", it.URL)
		}
		popped[it.URL] = true
	}
	if len(popped) != writers*each {
		t.Fatalf("saw %d URLs, want %d", len(popped), writers*each)
	}
	data, _ := os.ReadFile(path)
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		if strings.Count(line, "\t") != 3 {
			t.Fatalf("torn line %q", line)
		}
	}
}

func TestCompact(t *testing.T) {
	s := newStore(t)
	for i := range CompactAt/2 + 1 {
		s.Add([]Item{{URL: fmt.Sprintf("https://u%d.test/", i), Time: time.Unix(int64(i), 0)}})
	}
	for range CompactAt / 2 {
		s.Pop()
	}
	before, _ := s.List()
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	after, _ := s.List()
	if len(before) != 1 || len(after) != 1 || after[0].URL != before[0].URL || !after[0].Time.Equal(before[0].Time) {
		t.Fatalf("before %+v after %+v", before, after)
	}
	data, _ := os.ReadFile(s.Path())
	if strings.Count(string(data), "\n") != 1 {
		t.Fatalf("compacted file %q", data)
	}
	if fi, _ := os.Stat(s.Path()); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if entries, _ := os.ReadDir(filepath.Dir(s.Path())); len(entries) != 1 {
		t.Errorf("temp file left: %v", entries)
	}
}

func TestCompactBelowLimitAndNil(t *testing.T) {
	s := newStore(t)
	s.Add([]Item{{URL: "https://a.test/"}})
	s.Pop()
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(s.Path()); strings.Count(string(data), "\n") != 2 {
		t.Fatalf("compacted below limit: %q", data)
	}
	var n *Store
	if added, _, err := n.Add([]Item{{URL: "https://a.test/"}}); added != 0 || err != nil || n.Len() != 0 {
		t.Fatal("nil store")
	}
}
