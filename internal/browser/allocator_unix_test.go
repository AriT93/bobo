//go:build unix

package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllocatorDoesNotEnableUnsafeSwiftShader(t *testing.T) {
	for _, warm := range []bool{false, true} {
		t.Run(map[bool]string{false: "normal", true: "warm"}[warm], func(t *testing.T) {
			dir := t.TempDir()
			argsPath := filepath.Join(dir, "args")
			chrome := filepath.Join(dir, "chrome")
			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$BOBO_TEST_ARGS\"\nexit 1\n"
			if err := os.WriteFile(chrome, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("BOBO_TEST_ARGS", argsPath)
			opts := Options{ExecPath: chrome, NoSandbox: true}
			if warm {
				_, err := NewHost(opts)
				if err == nil {
					t.Fatal("expected fake Chrome startup to fail")
				}
			} else {
				_, err := New(opts)
				if err == nil {
					t.Fatal("expected fake Chrome startup to fail")
				}
			}
			args, err := os.ReadFile(argsPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, bad := range []string{"--enable-unsafe-swiftshader", "--disable-gpu"} {
				if strings.Contains(string(args), bad) {
					t.Errorf("unexpected Chrome argument %s", bad)
				}
			}
		})
	}
}

func TestRootRequiresExplicitNoSandbox(t *testing.T) {
	if currentUID() != 0 {
		t.Skip("requires root")
	}
	if err := checkSandbox(Options{}); err == nil {
		t.Fatal("root startup was not rejected")
	}
	if err := checkSandbox(Options{NoSandbox: true}); err != nil {
		t.Fatalf("explicit -no-sandbox rejected: %v", err)
	}
}
