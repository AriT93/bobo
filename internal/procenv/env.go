// Package procenv builds child environments without credentials that must
// remain private to the bobo process.
package procenv

import "strings"

func WithoutNotionToken(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, "BOBO_NOTION_TOKEN=") {
			out = append(out, entry)
		}
	}
	return out
}
