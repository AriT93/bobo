package filefinder

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func makeFiles(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, path := range paths {
		name := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanSources(t *testing.T) {
	for _, backend := range []string{"go", "fd", "rg"} {
		t.Run(backend, func(t *testing.T) {
			root := t.TempDir()
			makeFiles(t, root, "ok.org", "docs/kept.md", "docs/throw.tmp", "docs/l2/l3/l4/deep.org",
				"docs/cache/no.md", "docs/ok.tmp", "node_modules/no.md", "vendor/no.md",
				".hidden/no.md", ".git/no.md", ".secret", "ignored.org", "space name.txt")
			if err := os.Symlink(root, filepath.Join(root, "docs", "loop")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored.org\n*.tmp\n!ok.tmp\n/docs/**/cache/\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			var got Result
			ctx, stop := context.WithTimeout(context.Background(), walkTimeout)
			defer stop()
			limit := limits{files: 100, depth: 4}
			if backend == "go" {
				got = scanGo(ctx, root, limit)
			} else {
				bin, err := exec.LookPath(backend)
				if err != nil {
					t.Skipf("%s unavailable", backend)
				}
				got, err = scanCommand(ctx, root, limit, backend, bin)
				if err != nil {
					t.Fatal(err)
				}
			}
			slices.Sort(got.Paths)
			want := []string{"docs/kept.md", "docs/ok.tmp", "ok.org", "space name.txt"}
			if !got.Partial || !slices.Equal(got.Paths, want) {
				t.Fatalf("scan = %+v, want %v and partial", got, want)
			}
		})
	}
}

func TestWalkLimits(t *testing.T) {
	root := t.TempDir()
	makeFiles(t, root, "a", "b", "c")
	got := scanGo(context.Background(), root, limits{files: 2, depth: 12})
	if !got.Partial || !slices.Equal(got.Paths, []string{"a", "b"}) {
		t.Fatalf("file limit = %+v", got)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	got = scanGo(ctx, root, defaultLimits)
	if !got.Partial || len(got.Paths) != 0 {
		t.Fatalf("expired walk = %+v", got)
	}
}
