package ui

import (
	"fmt"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/history"
)

// maxCompletions is how many history matches the open prompt lists.
const maxCompletions = 8

// completion is the open prompt's history list. sel is the selected match,
// or -1 when Enter should open the typed text.
type completion struct {
	all     []history.Entry // newest first, one per URL
	matches []history.Entry
	sel     int
}

func (m *Model) newCompletion() completion {
	c := completion{sel: -1}
	if m.cfg.History != nil {
		c.all, _ = m.cfg.History.Latest()
	}
	return c
}

func (c *completion) update(query string) {
	c.matches = history.Match(c.all, query, maxCompletions)
	c.sel = -1
}

// move steps the selection through the matches and back to the typed text.
func (c *completion) move(dir int) {
	n := len(c.matches) + 1 // the extra state is "no selection"
	c.sel = ((c.sel+1+dir)%n+n)%n - 1
}

// chosen is the URL Enter opens instead of the typed text, if any.
func (c *completion) chosen() string {
	if c.sel < 0 || c.sel >= len(c.matches) {
		return ""
	}
	return c.matches[c.sel].URL
}

// lines renders the match list shown below the prompt.
func (c *completion) lines(width int) []string {
	out := make([]string, 0, len(c.matches))
	for i, e := range c.matches {
		text := e.URL
		if e.Title != "" {
			text = singleLine(e.Title) + " — " + e.URL
		}
		text = truncate("  "+text, width)
		if i == c.sel {
			out = append(out, styleSel.Render(text))
		} else {
			out = append(out, styleDim.Render(text))
		}
	}
	return out
}

// completionKey handles selection keys while the open prompt lists
// matches. It reports whether the key was used.
func (m *Model) completionKey(key string) bool {
	switch key {
	case "down", "tab", "ctrl+n", "up", "shift+tab", "ctrl+p":
		// An empty prompt lists the newest pages.
		if len(m.compl.matches) == 0 && strings.TrimSpace(m.input.Value()) == "" {
			m.compl.matches = m.compl.all[:min(len(m.compl.all), maxCompletions)]
			m.compl.sel = -1
		}
	}
	if len(m.compl.matches) == 0 {
		return false
	}
	switch key {
	case "down", "tab", "ctrl+n":
		m.compl.move(1)
	case "up", "shift+tab", "ctrl+p":
		m.compl.move(-1)
	default:
		return false
	}
	return true
}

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
	_ = m.cfg.History.Append(history.Entry{Time: time.Now(), URL: m.cur.url, Title: m.cur.res.Title, Line: line, Anchor: anchor})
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
