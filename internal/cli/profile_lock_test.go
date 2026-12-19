//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDumpProfileLockFallbackAndExplicitFailure(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	if err := os.Mkdir(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(host+"-"+strconv.Itoa(os.Getpid()), filepath.Join(profile, "SingletonLock")); err != nil {
		t.Fatal(err)
	}
	config := writeConfig(t, "[general]\nprofile = \""+profile+"\"\n")
	target := "data:text/html,<p>ok</p>"
	_, stderr, err := runCapture(t, "-config", config, "-dump", "-no-serve", "-chrome", "/missing/chrome", target)
	if err == nil || !strings.Contains(stderr, "using a temporary profile, so signed-in pages load signed out") || !strings.Contains(stderr, "Pass -profile \"\" to skip this check") {
		t.Fatalf("config profile did not fall back: err=%v stderr=%q", err, stderr)
	}
	_, stderr, err = runCapture(t, "-config", config, "-profile", profile, "-dump", "-no-serve", target)
	if exitCode(err) != 1 || !strings.Contains(err.Error(), "the profile "+profile+" is in use") || strings.Contains(stderr, "using a temporary profile") {
		t.Fatalf("explicit profile did not fail fast: err=%v stderr=%q", err, stderr)
	}
}
