package resume

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testID = "0123456789abcdef"

func TestStorePermissionsAndRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resume")
	s := New(dir)
	if err := s.Save(testID, "https://example.com/"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(testID); err != nil || got != "https://example.com/" {
		t.Fatalf("Load = %q, %v", got, err)
	}
	di, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %o", di.Mode().Perm())
	}
	fi, err := os.Stat(filepath.Join(dir, testID))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %o", fi.Mode().Perm())
	}
}

func TestStoreRejectsBadIDsAndFiles(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.Load(testID); !os.IsNotExist(err) {
		t.Fatalf("missing ID error = %v", err)
	}
	for _, id := range []string{"", "../0123456789abcdef", "0123456789ABCDEf", "123"} {
		if _, err := s.Load(id); err == nil {
			t.Errorf("accepted ID %q", id)
		}
	}
	if err := s.Save(testID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(testID); err == nil {
		t.Fatal("accepted empty file")
	}
	if err := s.Save(testID, "not a URL"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(testID); err == nil {
		t.Fatal("accepted invalid URL")
	}
}

func TestDelete(t *testing.T) {
	s := New(t.TempDir())
	if err := s.Save(testID, "https://example.com/"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(testID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(testID); !os.IsNotExist(err) {
		t.Fatalf("file remains: %v", err)
	}
}

func TestPruneExpiredOnly(t *testing.T) {
	s := New(t.TempDir())
	if err := s.Save(testID, "https://example.com/"); err != nil {
		t.Fatal(err)
	}
	oldID := "fedcba9876543210"
	if err := s.Save(oldID, "https://old.example/"); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(s.dir, oldID), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "unrelated"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(oldID); !os.IsNotExist(err) {
		t.Fatalf("old file remains: %v", err)
	}
	if _, err := s.Load(testID); err != nil {
		t.Fatalf("new file removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "unrelated")); err != nil {
		t.Fatal("unrelated file removed")
	}
}

func TestNewID(t *testing.T) {
	id, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	if !ValidID(id) {
		t.Fatalf("invalid ID %q", id)
	}
}
