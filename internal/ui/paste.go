package ui

import (
	"net/url"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

func singleLine(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func (m Model) paste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if m.inputKind != inputNone {
		if m.inputKind == inputFollow || m.inputKind == inputDiffFiles {
			m.clearFollowSequence()
		}
		if m.inputKind != inputAuthConfirm {
			msg.Content = singleLine(msg.Content)
			cmd = m.editInput(msg)
		}
		return m, cmd
	}
	if m.form != nil {
		if m.form.field.Type == "textarea" {
			m.form.area, cmd = m.form.area.Update(msg)
		} else if m.form.field.Type != "select" {
			msg.Content = singleLine(msg.Content)
			m.form.text, cmd = m.form.text.Update(msg)
		}
		m.refresh()
		return m, cmd
	}
	if m.pick != nil || m.showHelp {
		return m, nil
	}
	s := strings.TrimSpace(msg.Content)
	u, err := url.Parse(s)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && strings.IndexFunc(s, unicode.IsSpace) < 0 {
		m.visual = visualSelection{}
		m.refresh()
		cmd = m.load(s, false)
		m.setStatus("opened pasted URL: "+s, false)
		return m, cmd
	}
	m.setStatus("paste ignored: open a text prompt or paste an http(s) URL", false)
	return m, nil
}
