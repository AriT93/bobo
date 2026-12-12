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

func TestAppendRejectsSymlinkAndHardlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Append(link, []byte(" bad")); err == nil {
		t.Fatal("Append followed symbolic link")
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
