package ui

import tea "charm.land/bubbletea/v2"

// updateSeq presses each key in order, as one typed sequence, and returns
// the model and command from the last press.
func updateSeq(m tea.Model, keys ...string) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		m, cmd = m.Update(key(k))
	}
	return m, cmd
}

// pressSeq is press for a whole sequence.
func pressSeq(m Model, keys ...string) (Model, tea.Cmd) {
	mm, cmd := updateSeq(m, keys...)
	return mm.(Model), cmd
}
