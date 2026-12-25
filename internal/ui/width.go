package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/history"
)

const minReadingWidth = 40
const readingWidthStep = 4

type widthStatusExpired uint64

func (m *Model) textWidth() int {
	if m.cur != nil && m.cur.page != nil && m.cur.page.Doc.Kind == docs.Image && m.width > 0 {
		return m.width
	}
	if m.width <= 0 {
		return max(m.readingWidth, minReadingWidth)
	}
	return min(max(m.readingWidth, minReadingWidth), m.width)
}

func (m *Model) textLeft() int {
	spare := max(m.width-m.textWidth(), 0)
	if m.centered {
		return spare / 2
	}
	return min(marginLeft, spare)
}

type readingPosition struct {
	y, line, matchLine  int
	off                 int // text offset of the top line, -1 at the top
	anchor, matchAnchor string
	onPage              bool
}

func (m *Model) readingPosition() readingPosition {
	p := readingPosition{y: m.vp.YOffset(), matchLine: -1, off: -1}
	if m.cur == nil || m.cur.res == nil || m.showHelp || m.showInfo || m.form != nil || m.pick != nil {
		return p
	}
	p.onPage = true
	p.line, p.anchor = m.position()
	if p.anchor != "" {
		// Reuse the exact place from the last reflow while it is still
		// in the top line. Starting again from the top line's start would
		// move back a little with every width change.
		plain := m.cur.res.Plain
		p.off = history.TextOffset(plain, p.line)
		if m.reflowOff > p.off && history.InLine(plain, p.line, m.reflowOff) {
			p.off = m.reflowOff
		}
		p.anchor = history.TextAt(plain, p.off)
	}
	if m.matchLine >= 0 {
		match := m.cur.res.Plain[m.matchLine]
		for i := range match {
			if _, ok := foldMatchAt(match, i, m.findTerm); ok {
				p.matchLine = m.matchLine
				_, p.matchAnchor = history.Anchor([]string{match[i:]}, 0)
				break
			}
		}
	}
	return p
}

func (m *Model) reflow(p readingPosition) {
	m.rerender()
	y := p.y
	if p.onPage {
		if y >= m.headerLines() {
			// The text is the same at any width, so the text offset says
			// which copy of a repeated anchor is the right one.
			line, at := history.LocateOffset(m.cur.res.Plain, p.off, p.anchor)
			if line < 0 {
				line, at = history.Locate(m.cur.res.Plain, p.line, p.anchor), -1
			}
			y = line + m.headerLines()
			m.reflowOff = at
		}
		if p.matchLine >= 0 && len(m.cur.res.Plain) > 0 {
			i := history.Locate(m.cur.res.Plain, p.matchLine, p.matchAnchor)
			if strings.Contains(strings.ToLower(m.cur.res.Plain[i]), strings.ToLower(m.findTerm)) {
				m.matchLine = i
				m.refresh()
			}
		}
	}
	m.vp.SetYOffset(y)
}

type readingLayoutChange int

const (
	widenView readingLayoutChange = iota
	narrowView
	resetWidth
	centerView
)

func (m Model) cmdWidenView() (tea.Model, tea.Cmd) {
	return m, m.changeReadingLayout(widenView)
}

func (m Model) cmdNarrowView() (tea.Model, tea.Cmd) {
	return m, m.changeReadingLayout(narrowView)
}

func (m Model) cmdResetWidth() (tea.Model, tea.Cmd) {
	return m, m.changeReadingLayout(resetWidth)
}

func (m Model) cmdCenterView() (tea.Model, tea.Cmd) {
	return m, m.changeReadingLayout(centerView)
}

func (m *Model) changeReadingLayout(change readingLayoutChange) tea.Cmd {
	pos := m.readingPosition()
	width := m.textWidth()
	switch change {
	case widenView:
		next := width + readingWidthStep
		if m.width > 0 {
			next = min(next, m.width)
		}
		if next > width {
			m.readingWidth = next
		}
	case narrowView:
		if width > minReadingWidth {
			m.readingWidth = max(width-readingWidthStep, minReadingWidth)
		}
	case resetWidth:
		m.readingWidth = m.cfg.MaxWidth
	case centerView:
		m.centered = !m.centered
	}
	m.reflow(pos)
	m.setStatus(fmt.Sprintf("width %d", m.textWidth()), false)
	version := m.statusVersion
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return widthStatusExpired(version) })
}
