// Package procenv builds child environments without credentials that must
// remain private to the bobo process.
package procenv

import (
	"os"
	"runtime"
	"strings"
)

// TakeNotionToken removes the credential before any child can inherit it,
// including children launched by dependencies.
func TakeNotionToken() (string, error) {
	token := os.Getenv("BOBO_NOTION_TOKEN")
	return token, os.Unsetenv("BOBO_NOTION_TOKEN")
}

func WithoutNotionToken(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if name != "BOBO_NOTION_TOKEN" && !(runtime.GOOS == "windows" && strings.EqualFold(name, "BOBO_NOTION_TOKEN")) {
			out = append(out, entry)
		}
	}
	return out
}
