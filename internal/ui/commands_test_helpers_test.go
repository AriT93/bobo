package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// runCmd runs the tea.Cmd and feeds its message back to the model.
func runCmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatalf("no command; status %q", m.status)
	}
	mm, _ := m.Update(cmd())
	return mm.(Model)
}
