package ui

import (
	"strings"
	"testing"
)

func TestRuntimeHelpUsesCommandRegistry(t *testing.T) {
	for _, want := range []string{"nav.home", "g h", "git.history", "g l", "help.toggle", ", ?", "source.definition", "[visual] g d"} {
		if !strings.Contains(mustRuntimeHelp(t), want) {
			t.Errorf("runtime help is missing %q", want)
		}
	}
}

func mustRuntimeHelp(t *testing.T) string {
	t.Helper()
	return (Model{}).runtimeHelp()
}
