package safefile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceFailurePreservesDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(path, []byte("complete old state"), 0644); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("interrupted write")
	err := Replace(path, func(w io.Writer) error {
		_, _ = w.Write([]byte("partial"))
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Replace error = %v, want %v", err, wantErr)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "complete old state" {
		t.Fatalf("destination = %q, %v", b, err)
	}
}

func TestAppendRejectsHardlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, filepath.Join(dir, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := Append(target, []byte(" bad")); err == nil {
		t.Fatal("Append accepted multiply linked file")
	}
	b, _ := os.ReadFile(target)
	if string(b) != "safe" {
		t.Fatalf("target changed: %q", b)
	}
}

func TestReplaceThroughOwnedSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Replace(link, func(w io.Writer) error { _, err := io.WriteString(w, "new"); return err }); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
		t.Fatalf("target = %q, %v", got, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link not preserved: %v, %v", info, err)
	}
}

func TestAppendThroughOwnedSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Append(link, []byte("+new")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "old+new" {
		t.Fatalf("target = %q, %v", got, err)
	}
}

func TestDanglingSymlinkErrors(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(filepath.Dir(link), "missing"), link); err != nil {
		t.Fatal(err)
	}
	if err := Replace(link, func(io.Writer) error { return nil }); err == nil {
		t.Fatal("Replace accepted dangling symlink")
	}
	if err := Append(link, []byte("x")); err == nil {
		t.Fatal("Append accepted dangling symlink")
	}
}
