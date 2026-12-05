package chrometest

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRequireLaunchInCodex(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Codex Chrome guard applies on macOS")
	}
	t.Setenv("BOBO_TEST_REQUIRE_CHROME", "")
	t.Setenv("CODEX_SANDBOX", "seatbelt")
	dir := t.TempDir()
	for _, tc := range []struct {
		name  string
		path  string
		allow bool
	}{
		{name: "no override"},
		{name: "Chrome", path: "Google Chrome.app/Contents/MacOS/Google Chrome"},
		{name: "bundled shell", path: "Chrome.app/Contents/MacOS/chrome-headless-shell"},
		{name: "standalone shell", path: "chrome-headless-shell", allow: true},
	} {
		allowed := false
		t.Run(tc.name, func(t *testing.T) {
			path := ""
			if tc.path != "" {
				path = filepath.Join(dir, tc.path)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("BOBO_CHROME", path)
			RequireLaunch(t)
			allowed = true
		})
		if allowed != tc.allow {
			t.Errorf("%s: launch allowed = %t, want %t", tc.name, allowed, tc.allow)
		}
	}
}

func TestChromeUnavailable(t *testing.T) {
	switch os.Getenv("BOBO_CHROMETEST_CASE") {
	case "missing":
		RequirePath(t, func() string { return "" })
		t.Fatal("RequirePath returned without Chrome")
	case "startup":
		RequireStarted(t, errors.New("test startup error"))
		t.Fatal("RequireStarted returned after a startup error")
	}

	for _, tc := range []struct{ name, message string }{
		{"missing", "no Chrome/Chromium available"},
		{"startup", "cannot start Chrome: test startup error"},
	} {
		for _, required := range []string{"0", "1"} {
			t.Run(tc.name+"/required="+required, func(t *testing.T) {
				cmd := exec.Command(os.Args[0], "-test.run=^TestChromeUnavailable$", "-test.v")
				// The missing-path case needs to get past the macOS launch guard.
				cmd.Env = slices.DeleteFunc(os.Environ(), func(entry string) bool {
					return strings.HasPrefix(entry, "CODEX_SANDBOX=")
				})
				cmd.Env = append(cmd.Env, "BOBO_CHROMETEST_CASE="+tc.name, "BOBO_TEST_REQUIRE_CHROME="+required)
				out, err := cmd.CombinedOutput()
				want := "--- SKIP:"
				if required == "1" {
					want = "--- FAIL:"
				}
				if (err != nil) != (required == "1") || !strings.Contains(string(out), want) || !strings.Contains(string(out), tc.message) {
					t.Fatalf("want %s with %q, got %v\n%s", want, tc.message, err, out)
				}
			})
		}
	}
}
