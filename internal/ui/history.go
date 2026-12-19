package ui

import (
	"fmt"
	"time"

	"git.turetzky.org/bobo/bobo/internal/history"
)

// position returns the current page's reading position: the top visible
// document line and its anchor. At the very top there is no anchor.
func (m *Model) position() (int, string) {
	if m.vp.YOffset() == 0 {
		return 0, ""
	}
	return history.Anchor(m.cur.res.Plain, max(m.vp.YOffset()-m.headerLines(), 0))
}

// savePosition records where the reader is on the current page before it
// is left. Overlays (help, forms, the login picker) hide the page, so
// their scroll offset is not a reading position.
func (m *Model) savePosition() {
	if m.cfg.History == nil || m.cur == nil || m.cur.res == nil || m.cur.source || m.showHelp || m.form != nil || m.pick != nil {
		return
	}
	line, anchor := m.position()
	_ = m.cfg.History.SavePosition(history.Entry{Time: time.Now(), URL: m.cur.url, Title: m.cur.res.Title, Line: line, Anchor: anchor})
}

// resume records the visit to the page just shown and scrolls to where
// the reader left it last time. It returns the status text to show, or "".
func (m *Model) resume() string {
	h := m.cfg.History
	if h == nil || m.cur == nil || m.cur.res == nil {
		return ""
	}
	status := ""
	if prev, ok := h.Last(m.cur.url); ok && (prev.Line > 0 || prev.Anchor != "") {
		if line := history.Locate(m.cur.res.Plain, prev.Line, prev.Anchor); line > 0 {
			m.vp.SetYOffset(line + m.headerLines())
			status = fmt.Sprintf("resumed at %.0f%%", m.vp.ScrollPercent()*100)
		}
	}
	line, anchor := m.position()
	if err := h.Append(history.Entry{Time: time.Now(), URL: m.cur.url, Title: m.cur.res.Title, Line: line, Anchor: anchor}); err != nil {
		if status != "" {
			status += "; "
		}
		status += err.Error()
	}
	return status
}
