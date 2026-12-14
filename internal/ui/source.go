package ui

import (
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/export"
)

// sourceSavedMsg reports an S save.
type sourceSavedMsg struct {
	tabID uint64
	path  string
	err   error
}

// toggleSource switches the current page between its rendered view and the
// captured DOM source (\).
func (m *Model) toggleSource() {
	if m.cur == nil || m.cur.parsed == nil {
		m.setStatus("no page to show source for", true)
		return
	}
	m.cur.source = !m.cur.source
	m.selected = 0
	m.rerender()
	m.vp.GotoTop()
	if m.cur.source {
		m.setStatus(`source view; \ returns`, false)
	} else {
		m.setStatus(m.cur.mode.String()+" view", false)
	}
}

// startSaveSource prompts for where S saves the current source. The default
// is <slug>.html in the export directory. The source is taken now, so a
// load that finishes while the prompt is open does not change it.
func (m *Model) startSaveSource() tea.Cmd {
	if m.cur == nil || m.cur.parsed == nil {
		m.setStatus("no page to save", true)
		return nil
	}
	title := ""
	if m.cur.res != nil {
		title = m.cur.res.Title
	}
	name := export.Slug(title, m.cur.url) + ".html"
	dir := firstSet(m.cfg.ExportDir, os.Getenv("BOBO_EXPORT_DIR"))
	if m.cur.servedView && m.cur.page != nil && m.cur.page.ServedCaptured {
		m.pendingSource = m.cur.page.ServedSource
	} else {
		m.pendingSource = m.cur.parsed.Source()
	}
	return m.startInput(inputSaveSource, "save source: ", filepath.Join(dir, name))
}

// saveSource writes the source captured by startSaveSource to path.
func (m *Model) saveSource(path string) tea.Cmd {
	content := m.pendingSource
	m.pendingSource = ""
	if path == "" {
		m.setStatus("not saved", false)
		return nil
	}
	path = expandHome(path)
	tabID := m.currentTabID()
	return func() tea.Msg { return sourceSavedMsg{tabID: tabID, path: path, err: export.SaveHTML(path, content)} }
}
