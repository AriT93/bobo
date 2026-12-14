package ui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/archive"
)

type archivedPage struct {
	source, url, timestamp string
}

func (a archivedPage) label() string {
	if a.timestamp == "" {
		return ""
	}
	if date, err := time.Parse("20060102150405", a.timestamp); err == nil {
		return fmt.Sprintf(" [archive %s]", date.Format(time.DateOnly))
	}
	return " [archive]"
}

func (m *Model) openArchive() tea.Cmd {
	target := m.yankTarget()
	switch {
	case m.failedArchiveTarget != "" && (m.selected == 0 || target == ""):
		target = m.failedArchiveTarget
	case m.cur != nil && (m.selected == 0 || target == ""):
		target = m.cur.url
		if m.cur.snapshot.source != "" {
			target = m.cur.snapshot.source
		}
	}
	if m.cfg.Archive == nil || !archive.Eligible(target) {
		m.setStatus("no HTTP or HTTPS URL to look up in Wayback", true)
		return nil
	}
	return m.navigate(target, false, true)
}
