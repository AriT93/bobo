//go:build unix

package browser

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVisibleLoginLaunchFlags(t *testing.T) {
	dir := t.TempDir()
	path, log := filepath.Join(dir, "chrome"), filepath.Join(dir, "args")
	t.Setenv("BOBO_TEST_CHROME_ARGS", log)
	t.Setenv("DISPLAY", ":unused")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$BOBO_TEST_CHROME_ARGS\"\necho private-startup-diagnostic >&2\nexit 1\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	profile := filepath.Join(dir, "test profile")
	err := VisibleLogin(ctx, Options{ExecPath: path, ProfileDir: profile, NoSandbox: true}, "https://login.test")
	if err == nil || strings.Contains(err.Error(), "private-startup-diagnostic") {
		t.Fatalf("startup error: %v", err)
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.FieldsFunc(string(raw), func(r rune) bool { return r == '\n' })
	for _, want := range []string{"--user-data-dir=" + profile, "--no-sandbox", "--remote-debugging-pipe"} {
		if !slices.Contains(args, want) {
			t.Errorf("missing %q in %q", want, args)
		}
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--headless") || strings.HasPrefix(arg, "--user-agent") || strings.Contains(arg, "swiftshader") || arg == "--disable-gpu" {
			t.Errorf("unexpected visible Chrome flag %q", arg)
		}
	}
}
