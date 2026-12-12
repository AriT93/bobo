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

func (m Model) updateVisualLegacy(key string) (tea.Model, tea.Cmd) {
	if key != "g" {
		pendingG := m.visual.pendingG
		m.visual.pendingG = false
		if pendingG {
			switch key {
			case "d":
				return m, m.gotoDefinition()
			case "r":
				return m, m.gotoReferences()
			case "b":
				return m, m.blameCursor()
			}
		}
	}
	switch key {
	case "esc", "ctrl+g":
		return m.cmdExitVisual()
	case "v":
		return m.cmdVisualCursor()
	case "V", "shift+v":
		return m.cmdSelectLines()
	case "y":
		return m.cmdCopyVisual()
	case "Y", "shift+y":
		return m.cmdCopyVisualOrg()
	case "M", "shift+m":
		return m.cmdCopyVisualMarkdown()
	case "a":
		return m.cmdAppendInbox()
	case "c":
		return m.cmdCaptureOrgProtocol()
	case "h", "left":
		return m.cmdMoveVisualLeft()
	case "l", "right":
		return m.cmdMoveVisualRight()
	case "j", "down":
		return m.cmdMoveVisualDown(0)
	case "k", "up":
		return m.cmdMoveVisualUp()
	case "0", "home":
		return m.cmdVisualEdge(false)
	case "$", "end":
		return m.cmdVisualEdge(true)
	case "g":
		if m.visual.pendingG {
			m.visual.cursor = textPoint{}
			m.visual.pendingG = false
		} else {
			m.visual.pendingG = true
		}
	case "G", "shift+g":
		return m.cmdVisualBottom()
	case "ctrl+d":
		return m.cmdMoveVisualDown(1)
	case "ctrl+u":
		return m.cmdMoveVisualDown(-1)
	case "w":
		return m.cmdVisualWord(nextWord)
	case "b":
		return m.cmdVisualWord(previousWord)
	case "e":
		return m.cmdVisualWord(endWord)
	case "/":
		return m.cmdOpenFind()
	case "n":
		m.findNext(1, false)
	case "N", "shift+n":
		m.findNext(-1, false)
	}
	return m.finishVisualMotion()
}

func (m Model) cmdExitVisual() (tea.Model, tea.Cmd) {
	if m.visual.selecting {
		m.visual.selecting = false
		m.cursorStatus()
	} else {
		m.visual = visualSelection{}
		m.setStatus("", false)
	}
	m.refresh()
	return m, nil
}

func (m Model) cmdVisualCursor() (tea.Model, tea.Cmd) {
	if !m.visual.active {
		m.startVisual(false)
		return m, nil
	}
	return m.cmdSelectVisual()
}

func (m Model) cmdSelectVisual() (tea.Model, tea.Cmd) {
	if !m.visual.active {
		m.startVisual(false)
	}
	return m.toggleVisualSelection(false)
}

func (m Model) cmdSelectLines() (tea.Model, tea.Cmd) {
	if !m.visual.active {
		m.startVisual(true)
		return m, nil
	}
	return m.toggleVisualSelection(true)
}

func (m Model) toggleVisualSelection(lines bool) (tea.Model, tea.Cmd) {
	if !m.visual.active {
		return m, nil
	}
	v := &m.visual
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
}

func (m *Model) requireSelection() bool {
	if m.visual.selecting {
		return true
	}
	m.setStatus("nothing selected: v starts a selection", true)
	return false
}

func (m Model) cmdCopyVisual() (tea.Model, tea.Cmd) {
	if !m.requireSelection() {
		return m, nil
	}
	return m.copyVisualText("text", m.selectionText())
}

func (m Model) cmdCopyVisualOrg() (tea.Model, tea.Cmd) {
	if !m.requireSelection() {
		return m, nil
	}
	return m.copyVisualText("Org", export.OrgQuote(m.selectionText(), m.cur.url, m.cur.res.Title))
}

func (m Model) cmdCopyVisualMarkdown() (tea.Model, tea.Cmd) {
	if !m.requireSelection() {
		return m, nil
	}
	text := "> " + strings.ReplaceAll(m.selectionText(), "\n", "\n> ") + "\n\n[" + m.cur.res.Title + "](" + m.cur.url + ")"
	return m.copyVisualText("Markdown", text)
}

func (m Model) copyVisualText(kind, text string) (tea.Model, tea.Cmd) {
	m.setStatus(m.copyStatus(fmt.Sprintf("%s (%d characters)", kind, utf8.RuneCountInString(text))))
	m.visual = visualSelection{}
	m.refresh()
	return m, tea.SetClipboard(text)
}

func (m Model) cmdAppendInbox() (tea.Model, tea.Cmd) {
	if !m.requireSelection() {
		return m, nil
	}
	cmd := m.appendInbox()
	m.visual = visualSelection{}
	m.setStatus("appending to inbox…", false)
	m.refresh()
	return m, cmd
}

func (m Model) cmdCaptureOrgProtocol() (tea.Model, tea.Cmd) {
	if !m.visual.active {
		return m, m.orgProtocolCapture("", false)
	}
	if !m.requireSelection() {
		return m, nil
	}
	cmd := m.orgProtocolCapture(m.selectionText(), true)
	m.visual = visualSelection{}
	m.refresh()
	return m, cmd
}

func (m Model) cmdMoveVisualLeft() (tea.Model, tea.Cmd) {
	m.visual.cursor.col--
	return m.finishVisualMotion()
}

func (m Model) cmdMoveVisualRight() (tea.Model, tea.Cmd) {
	m.visual.cursor.col++
	return m.finishVisualMotion()
}

func (m Model) cmdMoveVisualUp() (tea.Model, tea.Cmd) {
	m.visual.cursor.line--
	return m.finishVisualMotion()
}

// halfPages is zero for a one-line move and ±1 for a half-page move.
func (m Model) cmdMoveVisualDown(halfPages int) (tea.Model, tea.Cmd) {
	delta := 1
	if halfPages != 0 {
		delta = halfPages * max(1, m.vp.Height()/2)
	}
	m.visual.cursor.line += delta
	return m.finishVisualMotion()
}

func (m Model) cmdVisualEdge(end bool) (tea.Model, tea.Cmd) {
	m.visual.cursor.col = 0
	if end {
		m.visual.cursor.col = utf8.RuneCountInString(m.cur.res.Plain[m.visual.cursor.line]) - 1
	}
	return m.finishVisualMotion()
}

func (m Model) cmdVisualBottom() (tea.Model, tea.Cmd) {
	m.visual.cursor.line = len(m.cur.res.Plain) - 1
	return m.cmdVisualEdge(true)
}

type wordMotion int

const (
	nextWord wordMotion = iota
	previousWord
	endWord
)

func (m Model) cmdVisualWord(motion wordMotion) (tea.Model, tea.Cmd) {
	m.visualWord(motion)
	return m.finishVisualMotion()
}

func (m Model) finishVisualMotion() (tea.Model, tea.Cmd) {
	p := &m.visual.cursor
	plain := m.cur.res.Plain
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
func (m *Model) visualWord(motion wordMotion) {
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
	switch motion {
	case nextWord:
		c := wordClass(r[pos])
		for pos < len(r)-1 && wordClass(r[pos]) == c {
			pos++
		}
		for pos < len(r)-1 && wordClass(r[pos]) == 0 {
			pos++
		}
	case previousWord:
		pos = max(0, pos-1)
		for pos > 0 && wordClass(r[pos]) == 0 {
			pos--
		}
		c := wordClass(r[pos])
		for pos > 0 && wordClass(r[pos-1]) == c {
			pos--
		}
	case endWord:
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
