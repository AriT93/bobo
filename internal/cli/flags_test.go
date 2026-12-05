package cli

import (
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
