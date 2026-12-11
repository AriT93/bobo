package ui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/export"
	"git.turetzky.org/ari/bobo/internal/render"
	"github.com/charmbracelet/x/ansi"
)

type textPoint struct{ line, col int }

// visualSelection is the cursor mode that v starts. The cursor moves
// without selecting; selecting is set once v or V marks an anchor.
type visualSelection struct {
	active, selecting, linewise, pendingG bool
	anchor, cursor                        textPoint
}

// hasSelection reports whether text is selected, not just a cursor shown.
func (m *Model) hasSelection() bool { return m.visual.active && m.visual.selecting }

// startVisual starts cursor mode at the top of the view. selectLines
// (V) also selects the cursor's line at once.
func (m *Model) startVisual(selectLines bool) {
	if m.cur == nil || m.cur.res == nil || len(m.cur.res.Plain) == 0 {
		return
	}
	p := textPoint{line: min(max(m.vp.YOffset()-m.headerLines(), 0), len(m.cur.res.Plain)-1)}
	if m.cur.res.DocType == docs.Source {
		p.col = m.cur.res.SourceGutter
	}
	m.visual = visualSelection{active: true, anchor: p, cursor: p}
	if selectLines {
		m.startSelection(true)
		return
	}
	m.cursorStatus()
	m.refresh()
}

// startSelection anchors a selection at the cursor.
func (m *Model) startSelection(linewise bool) {
	m.visual.selecting, m.visual.linewise, m.visual.anchor = true, linewise, m.visual.cursor
	m.setStatus("select: y text · Y Org · M Markdown · a inbox · | pipe · esc cursor", false)
	m.refresh()
}

func (m *Model) cursorStatus() {
	if m.cur.res.DocType == docs.Source {
		m.setStatus("cursor: gd definition · gb blame · v select · V lines · esc exits", false)
	} else {
		m.setStatus("cursor: v select · V lines · esc exits", false)
	}
}

func (m *Model) visualBounds(line int) (int, int) {
	if !m.visual.selecting {
		return 0, 0
	}
	a, b := m.visual.anchor, m.visual.cursor
	if a.line > b.line || a.line == b.line && a.col > b.col {
		a, b = b, a
	}
	n := utf8.RuneCountInString(m.cur.res.Plain[line])
	if line < a.line || line > b.line {
		return 0, 0
	}
	lo, hi := 0, n
	if !m.visual.linewise {
		if line == a.line {
			lo = min(a.col, n)
		}
		if line == b.line {
			hi = min(b.col+1, n)
		}
	}
	return lo, hi
}

// Cut uses display cells, so wide characters do not shift the styled suffix.
func (m *Model) visualLine(line int, styled string) string {
	lo, hi := m.visualBounds(line)
	r := []rune(m.cur.res.Plain[line])
	if lo == hi {
		c := m.visual.cursor.col
		switch {
		case line != m.visual.cursor.line:
			return styled
		case len(r) == 0:
			return styleSel.Underline(true).Render(" ")
		case c < len(r):
			// Cursor only: mark the one cell under it.
			left, right := ansi.StringWidth(string(r[:c])), ansi.StringWidth(string(r[:c+1]))
			return ansi.Cut(styled, 0, left) + styleSel.Underline(true).Render(string(r[c:c+1])) + ansi.Cut(styled, right, ansi.StringWidth(styled))
		}
		return styled
	}
	left, right := ansi.StringWidth(string(r[:lo])), ansi.StringWidth(string(r[:hi]))
	selected := styleSel.Render(string(r[lo:hi]))
	if c := m.visual.cursor.col; line == m.visual.cursor.line && c >= lo && c < hi {
		selected = styleSel.Render(string(r[lo:c])) + styleSel.Underline(true).Render(string(r[c:c+1])) + styleSel.Render(string(r[c+1:hi]))
	}
	return ansi.Cut(styled, 0, left) + selected + ansi.Cut(styled, right, ansi.StringWidth(styled))
}

func (m *Model) selectionText() string {
	a, b := m.visual.anchor.line, m.visual.cursor.line
	if a > b {
		a, b = b, a
	}
	lines := make([]string, 0, b-a+1)
	for i := a; i <= b; i++ {
		lo, hi := m.visualBounds(i)
		r := []rune(m.cur.res.Plain[i])
		// Remove only renderer-owned markers, including partially selected markers.
		if !m.cfg.YankMarkers {
			keep := make([]bool, len(r))
			for j := range keep {
				keep[j] = true
			}
			for _, link := range m.cur.res.Links {
				marker := []rune(render.RefMarker(link.N))
				for j := 0; j+len(marker) <= len(r); j++ {
					if string(r[j:j+len(marker)]) == string(marker) {
						for k := j; k < j+len(marker); k++ {
							keep[k] = false
						}
					}
				}
			}
			var out strings.Builder
			for j := lo; j < hi; j++ {
				if keep[j] {
					out.WriteRune(r[j])
				}
			}
			lines = append(lines, out.String())
		} else {
			lines = append(lines, string(r[lo:hi]))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) updateVisual(key string) (tea.Model, tea.Cmd) {
	msg := tea.KeyPressMsg{}
	return m.dispatchMapped(modeVisual, key, msg, func(mm Model) (tea.Model, tea.Cmd) { return mm.updateVisualLegacy(key) })
}

func (m Model) updateVisualLegacy(key string) (tea.Model, tea.Cmd) {
	v := &m.visual
	p := &v.cursor
	plain := m.cur.res.Plain
	if (key == "d" || key == "b" || key == "r") && v.pendingG {
		v.pendingG = false
		if key == "d" {
			return m, m.gotoDefinition()
		}
		if key == "r" {
			return m, m.gotoReferences()
		}
		return m, m.blameCursor()
	}
	if key != "g" {
		v.pendingG = false
	}
	switch key {
	case "esc", "ctrl+g":
		if v.selecting {
			v.selecting = false
			m.cursorStatus()
		} else {
			m.visual = visualSelection{}
			m.setStatus("", false)
		}
		m.refresh()
		return m, nil
	case "v", "V", "shift+v":
		// v and V start a selection; the same key again drops it, the
		// other one switches between characters and lines.
		lines := key != "v"
		switch {
		case !v.selecting:
			m.startSelection(lines)
		case v.linewise == lines:
			v.selecting = false
			m.cursorStatus()
			m.refresh()
		default:
			v.linewise = lines
			m.refresh()
		}
		return m, nil
	case "y", "Y", "shift+y", "M", "shift+m", "a", "c":
		if !v.selecting {
			m.setStatus("nothing selected: v starts a selection", true)
			return m, nil
		}
	}
	switch key {
	case "y", "Y", "shift+y", "M", "shift+m":
		text := m.selectionText()
		kind := "text"
		switch key {
		case "Y", "shift+y":
			kind = "Org"
			text = export.OrgQuote(text, m.cur.url, m.cur.res.Title)
		case "M", "shift+m":
			kind = "Markdown"
			text = "> " + strings.ReplaceAll(text, "\n", "\n> ") + "\n\n[" + m.cur.res.Title + "](" + m.cur.url + ")"
		}
		m.setStatus(m.copyStatus(fmt.Sprintf("%s (%d characters)", kind, utf8.RuneCountInString(text))))
		m.visual = visualSelection{}
		m.refresh()
		return m, tea.SetClipboard(text)
	case "a":
		cmd := m.appendInbox()
		m.visual = visualSelection{}
		m.setStatus("appending to inbox…", false)
		m.refresh()
		return m, cmd
	case "c":
		cmd := m.orgProtocolCapture(m.selectionText(), true)
		m.visual = visualSelection{}
		m.refresh()
		return m, cmd
	case "h", "left":
		p.col = max(0, p.col-1)
	case "l", "right":
		p.col++
	case "j", "down":
		p.line++
	case "k", "up":
		p.line--
	case "0", "home":
		p.col = 0
	case "$", "end":
		p.col = utf8.RuneCountInString(plain[p.line]) - 1
	case "g":
		if v.pendingG {
			p.line = 0
			p.col = 0
			v.pendingG = false
		} else {
			v.pendingG = true
		}
	case "G", "shift+g":
		p.line = len(plain) - 1
		p.col = utf8.RuneCountInString(plain[p.line]) - 1
	case "ctrl+d":
		p.line += max(1, m.vp.Height()/2)
	case "ctrl+u":
		p.line -= max(1, m.vp.Height()/2)
	case "w", "b", "e":
		m.visualWord(key)
	case "/":
		return m, m.startInput(inputFind, "/", "")
	case "n":
		m.findNext(1, false)
	case "N", "shift+n":
		m.findNext(-1, false)
	}
	p.line = min(max(p.line, 0), len(plain)-1)
	p.col = min(max(p.col, 0), max(0, utf8.RuneCountInString(plain[p.line])-1))
	row := p.line + m.headerLines()
	if row < m.vp.YOffset() {
		m.vp.SetYOffset(row)
	}
	if row >= m.vp.YOffset()+m.vp.Height() {
		m.vp.SetYOffset(row - m.vp.Height() + 1)
	}
	m.refresh()
	return m, nil
}

func wordClass(r rune) int {
	if unicode.IsSpace(r) {
		return 0
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return 1
	}
	return 2
}
func (m *Model) visualWord(key string) {
	lines := m.cur.res.Plain
	r := []rune(strings.Join(lines, "\n"))
	if len(r) == 0 {
		return
	}
	pos := m.visual.cursor.col
	for i := 0; i < m.visual.cursor.line; i++ {
		pos += utf8.RuneCountInString(lines[i]) + 1
	}
	pos = min(pos, len(r)-1)
	switch key {
	case "w":
		c := wordClass(r[pos])
		for pos < len(r)-1 && wordClass(r[pos]) == c {
			pos++
		}
		for pos < len(r)-1 && wordClass(r[pos]) == 0 {
			pos++
		}
	case "b":
		pos = max(0, pos-1)
		for pos > 0 && wordClass(r[pos]) == 0 {
			pos--
		}
		c := wordClass(r[pos])
		for pos > 0 && wordClass(r[pos-1]) == c {
			pos--
		}
	case "e":
		pos = min(pos+1, len(r)-1)
		for pos < len(r)-1 && wordClass(r[pos]) == 0 {
			pos++
		}
		c := wordClass(r[pos])
		for pos < len(r)-1 && wordClass(r[pos+1]) == c {
			pos++
		}
	}
	line := 0
	for line < len(lines)-1 && pos > utf8.RuneCountInString(lines[line]) {
		pos -= utf8.RuneCountInString(lines[line]) + 1
		line++
	}
	m.visual.cursor = textPoint{line, pos}
}
