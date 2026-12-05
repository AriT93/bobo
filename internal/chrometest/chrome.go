// Package chrometest contains helpers for tests that launch Chrome.
package chrometest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// RequirePath returns the browser path or skips the test if Chrome cannot run.
func RequirePath(t *testing.T, find func() string) string {
	t.Helper()
	RequireLaunch(t)
	path := find()
	if path == "" {
		t.Skip("no Chrome/Chromium available")
	}
	return path
}

// RequireLaunch checks whether the current environment permits a browser test.
func RequireLaunch(t *testing.T) {
	t.Helper()
	if _, sandboxed := os.LookupEnv("CODEX_SANDBOX"); runtime.GOOS != "darwin" || !sandboxed {
		return
	}
	if path, err := exec.LookPath(os.Getenv("BOBO_CHROME")); err == nil {
		if resolved, err := filepath.EvalSymlinks(path); err == nil &&
			filepath.Base(resolved) == "chrome-headless-shell" &&
			!strings.Contains(strings.ToLower(resolved), ".app/") {
			return
		}
	}
	t.Skip("Chrome cannot start in the Codex sandbox (no window server); run browser tests outside it")
}
