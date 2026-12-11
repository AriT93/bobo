package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/render"
)

const bracketWindow = 500 * time.Millisecond

func (m *Model) followPage(key string) tea.Cmd {
	if m.cur != nil && m.cur.res.DocType == docs.PDF {
		m.jumpPDFPage(key)
		return nil
	}
	if m.cur != nil && m.cur.res.DocType == docs.Diff {
		m.jumpDiff(key, "file")
		return nil
	}
	label := "next page"
	if key == "[" {
		label = "previous page"
	}
	var url string
	if m.cur != nil {
		url = m.cur.res.NextURL
		if key == "[" {
			url = m.cur.res.PrevURL
		}
	}
	if url == "" {
		m.setStatus("no "+label, false)
		return nil
	}
	cmd := m.load(url, false)
	m.followedPage = label + " " + url
	return cmd
}

func (m *Model) jumpDiff(key, kind string) {
	lines := m.cur.res.FileLines
	label := "file"
	if kind == "hunk" {
		lines = m.cur.res.HunkLines
		label = "change"
	}
	header := m.headerLines()
	y := m.vp.YOffset() - header
	next := -1
	for _, line := range lines {
		if (key == "]" || key == "}") && line > y {
			next = line
			break
		}
		if (key == "[" || key == "{") && line < y {
			next = line
		}
	}
	if next < 0 {
		m.setStatus("no next "+label, false)
		return
	}
	m.selected = 0
	m.refresh()
	m.vp.SetYOffset(next + header)
}

func (m *Model) jumpPDFPage(key string) {
	headings := m.cur.res.PageHeadings
	header := m.headerLines()
	y := m.bracketY - header
	next := -1
	for _, line := range headings {
		if key == "]" && line > y {
			next = line
			break
		}
		if key == "[" && line < y {
			next = line
		}
	}
	if next < 0 {
		next = y
	}
	m.selected = 0
	m.matchLine = -1
	m.refresh()
	m.vp.SetYOffset(next + header)
}

func (m Model) followMatches() []render.Link {
	if m.cur == nil || m.cur.res == nil {
		return nil
	}
	links := m.cur.res.Links
	if m.inputKind == inputFollow && m.input.Prompt == "commit: " && m.cur.page != nil {
		meta := m.cur.page.Doc.Meta
		allURL := m.cur.url
		if meta.PR != nil && meta.PR.URL != "" {
			allURL = meta.PR.URL
		} else if meta.OverviewURL != "" {
			allURL = meta.OverviewURL
		}
		links = []render.Link{{N: 1, URL: allURL, Text: "All changes"}}
		for _, c := range meta.Commits {
			links = append(links, render.Link{N: len(links) + 1, URL: c.URL, Text: c.Label})
		}
		for _, v := range meta.Versions {
			links = append(links, render.Link{N: len(links) + 1, URL: v.URL, Text: v.Label})
		}
		if m.input.Value() == "" {
			return links
		}
	}
	if m.inputKind == inputDiffFiles {
		links = slices.DeleteFunc(slices.Clone(links), func(l render.Link) bool { return !strings.HasPrefix(l.URL, "bobo-diff-file:") })
	}
	query := strings.ToLower(strings.TrimSpace(m.input.Value()))
	if query == "" {
		return links
	}
	if n, err := strconv.Atoi(query); err == nil {
		if i := linkIndex(links, n); i >= 0 {
			return links[i : i+1]
		}
		return nil
	}
	var matches []render.Link
	for _, link := range links {
		if strings.Contains(strings.ToLower(link.Text), query) || strings.Contains(strings.ToLower(link.URL), query) {
			matches = append(matches, link)
		}
	}
	return matches
}

func (m Model) updateFollow(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	return m.dispatchMapped(modeFollow, msg.String(), msg, func(mm Model) (tea.Model, tea.Cmd) { return mm.updateFollowLegacy(msg) })
}

func (m Model) updateFollowLegacy(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	return m.updateFollowKey(msg.String(), &msg)
}

func (m Model) updateFollowCommand(key string) (tea.Model, tea.Cmd) {
	return m.updateFollowKey(key, nil)
}

func (m Model) updateFollowKey(key string, msg *tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key {
	case "shift+enter", "alt+enter":
		matches := m.followMatches()
		if len(matches) == 0 {
			return m, nil
		}
		i := min(m.followCursor, len(matches)-1)
		if n, err := strconv.Atoi(strings.TrimSpace(m.input.Value())); err == nil {
			if found := linkIndex(matches, n); found >= 0 {
				i = found
			}
		}
		link := matches[i]
		m.closeFollow()
		return m, m.newBackgroundTab(link.URL)
	case "esc", "ctrl+g", "ctrl+c":
		m.closeFollow()
		return m, nil
	case "enter":
		if n, err := strconv.Atoi(strings.TrimSpace(m.input.Value())); err == nil {
			if m.input.Prompt == "commit: " {
				matches := m.followMatches()
				i := linkIndex(matches, n)
				m.closeFollow()
				if i >= 0 {
					return m, m.openLink(matches[i])
				}
				return m, nil
			}
			m.closeFollow()
			return m, m.follow(n)
		}
		matches := m.followMatches()
		if len(matches) == 0 {
			return m, nil
		}
		n := matches[min(m.followCursor, len(matches)-1)].N
		if m.input.Prompt == "commit: " {
			link := matches[min(m.followCursor, len(matches)-1)]
			m.closeFollow()
			return m, m.openLink(link)
		}
		m.closeFollow()
		return m, m.follow(n)
	case "tab", "down", "shift+tab", "up":
		count := len(m.followMatches())
		if count > 0 {
			delta := 1
			if key == "shift+tab" || key == "up" {
				delta = -1
			}
			m.followCursor = (m.followCursor + delta + count) % count
		}
		return m, nil
	}
	if msg != nil {
		return m, m.editInput(*msg)
	}
	return m, nil
}

func (m *Model) editInput(msg tea.Msg) tea.Cmd {
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if (m.inputKind == inputFollow || m.inputKind == inputDiffFiles) && m.input.Value() != before {
		m.followCursor = 0
	}
	return cmd
}

func (m *Model) closeFollow() {
	m.inputKind = inputNone
	m.input.Blur()
}

func (m Model) followView() string {
	height := m.vp.Height()
	rows := make([]string, height)
	matches := m.followMatches()
	if len(matches) == 0 {
		rows[0] = styleDim.Render(truncate(" no matches", m.width))
		return strings.Join(rows, "\n")
	}
	cursor := min(m.followCursor, len(matches)-1)
	start := cursor / height * height
	for i, link := range matches[start:min(start+height, len(matches))] {
		row := fmt.Sprintf("  %d %s", link.N, link.Text)
		if link.URL != "" {
			target := m.linkLabel(link)
			if target != link.Text {
				row += "  " + target
			}
		}
		if start+i == cursor {
			row = styleSel.Render(truncate(">"+row[1:], m.width))
		} else {
			row = truncate(row, m.width)
		}
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}

// linkIndex finds the displayed link number, which can have gaps after selection.
func linkIndex(links []render.Link, n int) int {
	return slices.IndexFunc(links, func(link render.Link) bool { return link.N == n })
}
