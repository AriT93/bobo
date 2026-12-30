// Package procenv builds child environments without credentials that must
// remain private to the bobo process.
package procenv

import (
	"os"
	"runtime"
	"slices"
	"strings"
)

// TakeNotionToken removes the credential before any child can inherit it,
// including children launched by dependencies.
func TakeNotionToken() (string, error) {
	token := os.Getenv("BOBO_NOTION_TOKEN")
	return token, os.Unsetenv("BOBO_NOTION_TOKEN")
}

// private are the variables that hold a credential for bobo itself.
var private = []string{"BOBO_NOTION_TOKEN", "BOBO_AUTH_USER", "BOBO_AUTH_PASS"}

// WithoutCredentials returns env as a child may see it.
func WithoutCredentials(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.ContainsFunc(private, func(p string) bool {
			return name == p || runtime.GOOS == "windows" && strings.EqualFold(name, p)
		}) {
			out = append(out, entry)
		}
	}
	return out
}
