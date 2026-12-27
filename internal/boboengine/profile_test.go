package boboengine

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/engine"
)

// The engine tells why it does not start with a profile.
func TestProfileErrors(t *testing.T) {
	o := engine.Options{ExecPath: helper(t), NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1", ProfileDir: t.TempDir()}
	s, err := open("test", o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if runtime.GOOS != "windows" { // which has no lock
		var used *engine.ProfileInUseError
		if _, err := open("test", o); !errors.As(err, &used) || used.PID == 0 {
			t.Error("a profile in use:", err)
		}
	}
	o.ProfileDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(o.ProfileDir, "other"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := open("test", o); err == nil || !strings.Contains(err.Error(), "not a profile") {
		t.Error("a directory of another program:", err)
	}
}
