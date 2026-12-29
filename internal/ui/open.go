package ui

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AriT93/bobo/internal/bookmarks"
	fuzzymatch "github.com/AriT93/bobo/internal/fuzzy"
	"github.com/AriT93/bobo/internal/history"
	"github.com/AriT93/bobo/internal/render"
)

const maxCompletions = 15

type completionMode int

const (
	completePages completionMode = iota
	completePath
	completeFiles
)

type openCandidate struct {
	URL, Title string
	source     string
	tabIndex   int
	time       time.Time
	visits     int
	name       string // path segment or relative path
	dir        bool
	readable   bool
}

func openLabel(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	return strings.ReplaceAll(singleLine(render.Sanitize(s)), "\t", " ")
}

func (row openCandidate) label() string {
	switch {
	case row.dir:
		return openLabel(row.name) + "/"
	case row.name != "":
		return openLabel(row.name)
	case row.Title != "":
		return openLabel(row.Title) + " — " + openLabel(row.URL)
	default:
		return openLabel(row.URL)
	}
}

type completion struct {
	upload        *formEditor
	finderWaiting bool
	id            uint64
	files         openFiles
	pages         []openCandidate
	matches       []openCandidate
	mode          completionMode
	sel           int // -1 leaves the typed text selected
	query         fuzzymatch.Query
	now           time.Time

	pathPrefix  string
	pathEntries []openCandidate
	pathCommon  string
	pathCycling bool
}

func (m *Model) newCompletion() completion {
	m.openPromptID++
	c := completion{id: m.openPromptID, sel: -1, now: time.Now()}
	stats := make(map[string]history.Stats)
	if !m.cfg.Private {
		recent, _ := m.cfg.History.Stats()
		for _, e := range recent {
			stats[e.URL] = e
			c.pages = append(c.pages, openCandidate{URL: e.URL, Title: e.Title, time: e.Time, visits: e.Visits, source: "hist"})
		}
		for i, tab := range m.tabs {
			if i == m.activeTab {
				continue
			}
			row := openCandidate{URL: firstSet(tab.pendingURL, tab.loadingTo), source: "tab", tabIndex: i}
			if tab.cur != nil {
				row.URL = tab.cur.url
				if tab.cur.res != nil {
					row.Title = tab.cur.res.Title
				}
			}
			if history.Recordable(row.URL) {
				c.pages = append(c.pages, row)
			}
		}
	}
	path := m.cfg.BookmarkPath
	if path == "" {
		path, _ = bookmarks.DefaultPath()
	}
	saved, _ := bookmarks.New(path, m.cfg.Private).List()
	for _, b := range saved {
		c.pages = append(c.pages, openCandidate{URL: b.URL, Title: b.Title, time: b.Added, source: "bm"})
	}
	for i, row := range c.pages {
		if e, ok := stats[row.URL]; ok {
			if e.Time.After(row.time) {
				c.pages[i].time = e.Time
			}
			c.pages[i].visits = e.Visits
		}
	}
	slices.SortStableFunc(c.pages, func(a, b openCandidate) int { return b.time.Compare(a.time) })
	return c
}

type rankedCandidate struct {
	row      openCandidate
	match    fuzzymatch.Result
	frecency float64
}

func frecency(row openCandidate, now time.Time) float64 {
	weeks := max(0, now.Sub(row.time).Hours()/168)
	return math.Log2(1+float64(row.visits)) + 2/(1+weeks)
}

func (c *completion) rank(ctx context.Context, rows []openCandidate, query string) {
	c.query = fuzzymatch.Compile(query)
	c.sel = -1
	c.matches = nil
	var ranked []rankedCandidate
	c.pathCommon = ""
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if c.mode == completeFiles && !c.files.all && !row.readable {
			continue
		}
		if c.mode == completePath && strings.HasPrefix(row.name, ".") && !strings.HasPrefix(query, ".") {
			continue
		}
		if match, ok := c.query.Score(row.label()); ok {
			if c.mode == completePath {
				if len(ranked) == 0 {
					c.pathCommon = row.name
				} else {
					c.pathCommon = commonPrefix(c.pathCommon, row.name)
				}
			}
			item := rankedCandidate{row: row, match: match}
			if c.mode == completePages {
				item.frecency = frecency(row, c.now)
			}
			ranked = append(ranked, item)
		}
	}
	slices.SortStableFunc(ranked, func(a, b rankedCandidate) int {
		if order := cmp.Compare(b.match.Score, a.match.Score); order != 0 {
			return order
		}
		if order := cmp.Compare(b.frecency, a.frecency); order != 0 {
			return order
		}
		if a.row.dir != b.row.dir {
			if a.row.dir {
				return -1
			}
			return 1
		}
		if order := cmp.Compare(a.match.Length, b.match.Length); order != 0 {
			return order
		}
		return strings.Compare(a.row.name, b.row.name)
	})
	for _, item := range ranked[:min(len(ranked), maxCompletions)] {
		c.matches = append(c.matches, item.row)
	}
}

func (m *Model) updateOpen() tea.Cmd {
	value := m.input.Value()
	if strings.HasPrefix(value, "@") {
		m.compl.mode = completeFiles
		return tea.Batch(m.findFiles(), m.rankFiles())
	}
	m.compl.stopRankingFiles()
	m.compl.pathCycling = false
	if pathQuery(value) {
		m.compl.mode = completePath
		m.updatePath(value)
	} else {
		m.compl.mode = completePages
		if strings.TrimSpace(value) == "" {
			m.compl.matches, m.compl.sel = nil, -1
		} else {
			m.compl.rank(context.Background(), m.compl.pages, value)
		}
	}
	return nil
}

func (m *Model) openLimit() int {
	height := m.vp.Height() - 1
	if m.compl.hint() != "" {
		height--
	}
	return min(maxCompletions, max(0, height))
}

func (c *completion) move(dir, limit int) {
	n := min(len(c.matches), limit) + 1 // include the typed text
	c.sel = ((c.sel+1+dir)%n+n)%n - 1
}

func (c *completion) chosenRow() (openCandidate, bool) {
	if c.sel < 0 || c.sel >= len(c.matches) {
		return openCandidate{}, false
	}
	return c.matches[c.sel], true
}

func (c *completion) chosen() string {
	row, _ := c.chosenRow()
	return row.URL
}

func (c *completion) lines(width, limit int) []string {
	var out []string
	for i, row := range c.matches[:min(len(c.matches), limit)] {
		style := lipgloss.NewStyle()
		tagStyle := styleDim
		marker := "  "
		if i == c.sel {
			style = style.Reverse(true)
			tagStyle = tagStyle.Reverse(true)
			marker = "> "
		}
		tag := ""
		if row.source != "" {
			tag = tagStyle.Render("[" + row.source + "] ")
		}
		label := row.label()
		match, _ := c.query.Match(label)
		var highlighted strings.Builder
		rs := []rune(label)
		start := 0
		for i := 0; i < len(match.Positions); {
			lo, hi := match.Positions[i], match.Positions[i]+1
			i++
			for i < len(match.Positions) && match.Positions[i] == hi {
				hi++
				i++
			}
			highlighted.WriteString(style.Render(string(rs[start:lo])))
			highlighted.WriteString(style.Bold(true).Render(string(rs[lo:hi])))
			start = hi
		}
		highlighted.WriteString(style.Render(string(rs[start:])))
		out = append(out, ansi.Truncate(style.Render(marker)+tag+highlighted.String(), width, "…"))
	}
	return out
}

func (m *Model) completionKey(key string) bool {
	switch key {
	case "down", "tab", "ctrl+n", "up", "shift+tab", "ctrl+p":
	default:
		return false
	}
	c := &m.compl
	if c.mode == completePages && strings.TrimSpace(m.input.Value()) == "" {
		c.query = fuzzymatch.Compile("")
		c.matches = c.pages[:min(len(c.pages), maxCompletions)]
	}
	if c.mode == completePath && key == "tab" {
		m.completePath()
		return true
	}
	c.pathCycling = false
	switch key {
	case "down", "tab", "ctrl+n":
		c.move(1, m.openLimit())
	default:
		c.move(-1, m.openLimit())
	}
	return true
}
