package bookmarks

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTwoStoresAddConcurrently(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "bookmarks.json")
	a, b := New(p, false), New(p, false)
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i, store := range []*Store{a, b} {
		go func(i int, store *Store) {
			<-start
			for j := range 25 {
				if _, err := store.Add(Item{URL: fmt.Sprintf("https://%d-%d.test/", i, j)}); err != nil {
					errs <- err
					return
				}
				// Let the other store have a turn. It looks for the lock every
				// 10 ms, and adding without a pause can keep it out.
				time.Sleep(15 * time.Millisecond)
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
	items, err := a.List()
	if err != nil || len(items) != 50 {
		t.Fatalf("List got %d items, %v", len(items), err)
	}
}

func TestAddToggleRemoveAtomicAndPrivate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "bookmarks.json")
	s := New(p, false)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	added, err := s.Add(Item{URL: "https://example.test", Title: "first", Added: now})
	if err != nil || !added {
		t.Fatalf("Add = %v, %v", added, err)
	}
	added, err = s.Add(Item{URL: "https://example.test", Title: "duplicate"})
	if err != nil || added {
		t.Fatalf("duplicate Add = %v, %v", added, err)
	}
	if mode := func() os.FileMode {
		st, e := os.Stat(p)
		if e != nil {
			t.Fatal(e)
		}
		return st.Mode().Perm()
	}(); mode != 0600 {
		t.Fatalf("file mode %o", mode)
	}
	left, err := filepath.Glob(filepath.Join(filepath.Dir(p), ".bookmarks-*.json"))
	if err != nil || len(left) != 0 {
		t.Fatalf("temporary files left behind: %v (%v)", left, err)
	}
	added, err = s.Toggle("https://other.test", "other", now.Add(time.Hour))
	if err != nil || !added {
		t.Fatalf("Toggle add = %v, %v", added, err)
	}
	items, err := s.List()
	if err != nil || len(items) != 2 || items[0].URL != "https://other.test" {
		t.Fatalf("List = %#v, %v", items, err)
	}
	added, err = s.Toggle("https://example.test", "", now)
	if err != nil || added {
		t.Fatalf("Toggle remove = %v, %v", added, err)
	}
	if err = s.Remove("https://other.test"); err != nil {
		t.Fatal(err)
	}
	if items, err = s.List(); err != nil || len(items) != 0 {
		t.Fatalf("after remove = %#v, %v", items, err)
	}
	private := New(p, true)
	if added, err = private.Add(Item{URL: "https://private.test"}); err != nil || added {
		t.Fatalf("private Add = %v, %v", added, err)
	}
	if added, err = private.Toggle("https://private.test", "", now); err != nil || added {
		t.Fatalf("private Toggle = %v, %v", added, err)
	}
	if err = private.Remove("https://other.test"); err != nil {
		t.Fatal(err)
	}
	if items, err = s.List(); err != nil || len(items) != 0 {
		t.Fatalf("private changed store: %#v, %v", items, err)
	}
}

func TestPrivateListStillReadsBookmarks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bookmarks.json")
	if err := os.WriteFile(p, []byte(`[{"url":"https://saved.test","title":"Saved"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err := New(p, true).List()
	if err != nil || len(items) != 1 || items[0].URL != "https://saved.test" {
		t.Fatalf("private List = %#v, %v", items, err)
	}
}

func TestListWorksInReadOnlyDirectory(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bookmarks.json")
	if err := os.WriteFile(p, []byte(`[{"url":"https://saved.test"}]`), 0o600); err != nil {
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
	items, err := New(p, false).List()
	if err != nil || len(items) != 1 {
		t.Fatalf("List = %#v, %v", items, err)
	}
}
