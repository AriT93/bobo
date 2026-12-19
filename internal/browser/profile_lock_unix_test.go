//go:build !windows

package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestCheckProfileInUse(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	dead := exec.Command("true")
	if err := dead.Start(); err != nil {
		t.Fatal(err)
	}
	pid := dead.Process.Pid
	if err := dead.Wait(); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, target string
		file         bool
		want         bool
	}{
		{name: "no lock"},
		{name: "live", target: host + "-" + strconv.Itoa(os.Getpid()), want: true},
		{name: "stale", target: host + "-" + strconv.Itoa(pid)},
		{name: "other host", target: "some-other-host-" + strconv.Itoa(os.Getpid())},
		{name: "regular file", file: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			lock := filepath.Join(dir, "SingletonLock")
			if tt.file {
				if err := os.WriteFile(lock, []byte(tt.target), 0o600); err != nil {
					t.Fatal(err)
				}
			} else if tt.target != "" {
				if err := os.Symlink(tt.target, lock); err != nil {
					t.Fatal(err)
				}
			}
			got, err := CheckProfileInUse(dir)
			if err != nil {
				t.Fatal(err)
			}
			if (got != nil) != tt.want {
				t.Fatalf("owner = %#v, want in-use %v", got, tt.want)
			}
			if got != nil && (got.PID != os.Getpid() || got.Dir != dir) {
				t.Fatalf("owner = %#v", got)
			}
		})
	}
}
