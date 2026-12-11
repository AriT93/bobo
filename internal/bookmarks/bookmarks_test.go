package bookmarks

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
