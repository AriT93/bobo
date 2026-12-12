package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLimitedLogWriter(t *testing.T) {
	var b bytes.Buffer
	w := &limitedLogWriter{w: &b, remaining: 4}
	if n, err := w.Write([]byte("abcdef")); n != 6 || err != nil {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if n, err := w.Write([]byte("more")); n != 4 || err != nil {
		t.Fatalf("Write after cap returned %d, %v", n, err)
	}
	if b.String() != "abcd" {
		t.Fatalf("log contents %q", b.String())
	}
}

func TestOpenDiagnosticLogIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "diagnostics.log")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := openDiagnosticLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Mode().Perm() != 0o600 || !fi.Mode().IsRegular() {
		t.Fatalf("log mode/type: %v %v", fi, err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := openDiagnosticLog(link); err == nil {
		t.Fatal("accepted symlink diagnostic log")
	}
}
