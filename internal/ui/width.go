package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/history"
)

const minReadingWidth = 40
const readingWidthStep = 4

type widthStatusExpired uint64

func (m *Model) textWidth() int {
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
	anchor, matchAnchor string
	onPage              bool
}

func (m *Model) readingPosition() readingPosition {
	p := readingPosition{y: m.vp.YOffset(), matchLine: -1}
	if m.cur == nil || m.cur.res == nil || m.showHelp || m.showInfo || m.form != nil || m.pick != nil {
		return p
	}
	p.onPage = true
	p.line, p.anchor = m.position()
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
			y = history.Locate(m.cur.res.Plain, p.line, p.anchor) + m.headerLines()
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

func (m *Model) changeReadingLayout(key string) tea.Cmd {
	pos := m.readingPosition()
	width := m.textWidth()
	switch key {
	case "+":
		next := width + readingWidthStep
		if m.width > 0 {
			next = min(next, m.width)
		}
		if next > width {
			m.readingWidth = next
		}
	case "-":
		if width > minReadingWidth {
			m.readingWidth = max(width-readingWidthStep, minReadingWidth)
		}
	case "=":
		m.readingWidth = m.cfg.MaxWidth
	case "c":
		m.centered = !m.centered
	}
	m.reflow(pos)
	m.setStatus(fmt.Sprintf("width %d", m.textWidth()), false)
	version := m.statusVersion
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return widthStatusExpired(version) })
}
