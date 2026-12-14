package ui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"

	"git.turetzky.org/bobo/bobo/internal/termstatus"
)

// externalOpener resolves the command used to hand a URL to another app.
// An explicit setting takes precedence, followed by Rex's local URL opener.
func externalOpener(configured, fallback string, lookPath func(string) (string, error)) []string {
	if configured == "" {
		configured = os.Getenv("BOBO_OPENER")
	}
	if argv := strings.Fields(configured); len(argv) != 0 {
		return argv
	}
	if termstatus.SupportsStatus() {
		if lookPath == nil {
			lookPath = exec.LookPath
		}
		if path, err := lookPath("rex-open"); err == nil {
			return []string{path}
		}
	}
	if fallback != "" {
		return []string{fallback}
	}
	return nil
}

func appOpener() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}
