//go:build unix

package images

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestFetchRejectsNonRegularFiles(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, t.TempDir(), "/dev/null"} {
		_, err := (&Fetcher{}).fetch(context.Background(), (&url.URL{Scheme: "file", Path: path}).String(), "file:///tmp/page.html")
		if err == nil || !strings.Contains(err.Error(), "not regular") {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if info, err := os.Stat(fifo); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("fifo not created: %v", err)
	}
}
