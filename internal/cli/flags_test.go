package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserStartupErrorOrder(t *testing.T) {
	dir := t.TempDir()

	// A malformed flag fails before the browser log is opened.
	_, _, err := runCapture(t, "-log", dir, "-width", "0")
	if exitCode(err) != 2 || !strings.Contains(err.Error(), "width and timeout must be positive") {
		t.Fatalf("width error should precede log error, got %v", err)
	}

	// A log or profile error takes precedence over cache and image settings.
	_, _, err = runCapture(t, "-log", dir, "-max-age", "-1s", "-images", "bad")
	if exitCode(err) != 3 || !strings.Contains(err.Error(), dir) {
		t.Fatalf("log error should precede settings errors, got %v", err)
	}
	log := filepath.Join(dir, "browser.log")
	_, _, err = runCapture(t, "-log", log, "-profile", log, "-max-age", "-1s", "-images", "bad")
	if exitCode(err) != 2 || !strings.Contains(err.Error(), "profile dir:") {
		t.Fatalf("profile error should precede settings errors, got %v", err)
	}
	_, _, err = runCapture(t, "-max-age", "-1s", "-images", "bad")
	if exitCode(err) != 2 || err.Error() != "-max-age must be nonnegative" {
		t.Fatalf("cache error should precede image error, got %v", err)
	}
}

func TestPickFlag(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.md")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		dir  string
	}{
		{[]string{"-pick"}, cwd},
		{[]string{"-private", "-pick", dir}, dir},
		{[]string{"-pick", dir, dir}, ""},
		{[]string{"-pick", file}, ""},
		{[]string{"-pick", filepath.Join(dir, "missing")}, ""},
		{[]string{"-dump", "-pick"}, ""},
		{[]string{"-resume", "test", "-pick"}, ""},
	} {
		opts, err := parseOptions(append([]string{"-config", "none"}, tc.args...))
		if tc.dir == "" {
			if exitCode(err) != 2 {
				t.Errorf("%v: got %v, want usage error", tc.args, err)
			}
			continue
		}
		if err != nil || opts.command != commandTUI || opts.pickDir != tc.dir || opts.target != "" || opts.stdinPending {
			t.Errorf("%v: got dir %q, target %q, command %v, stdin %v, err %v", tc.args, opts.pickDir, opts.target, opts.command, opts.stdinPending, err)
		}
	}
}
