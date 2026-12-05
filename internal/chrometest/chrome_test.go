package chrometest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRequireLaunchInCodex(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Codex Chrome guard applies on macOS")
	}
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
