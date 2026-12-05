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

// RequirePath returns the browser path or reports that Chrome is unavailable.
func RequirePath(t *testing.T, find func() string) string {
	t.Helper()
	RequireLaunch(t)
	path := find()
	if path == "" {
		unavailable(t, "no Chrome/Chromium available")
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
	unavailable(t, "Chrome cannot start in the Codex sandbox (no window server); run browser tests outside it")
}

// RequireStarted reports a Chrome startup error as a skip or failure.
func RequireStarted(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		unavailable(t, "cannot start Chrome:", err)
	}
}

func unavailable(t *testing.T, message ...any) {
	t.Helper()
	if os.Getenv("BOBO_TEST_REQUIRE_CHROME") == "1" {
		t.Fatal(message...)
	}
	t.Skip(message...)
}
