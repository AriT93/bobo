package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/history"
	"github.com/AriT93/bobo/internal/keymap"
	"github.com/AriT93/bobo/internal/render"
	"github.com/AriT93/bobo/internal/tour"
	"github.com/charmbracelet/x/ansi"
)

type commandPalette struct {
	mode   string
	cursor int
	full   bool
	step   string
	steps  []paletteRow
	pages  []openCandidate
	later  []tour.Item
	recent []string
}

type paletteRow struct {
	command keymap.Command
	keys    []string
	rank    int
	kind    string
	label   string
	url     string
	line    int
	tab     int
}

func (m *Model) openPalette(mode string) tea.Cmd {
	if m.img != nil {
		m.img.deleteAll()
	}
	m.palette = &commandPalette{mode: mode}
	if !m.cfg.Private && m.cfg.History != nil {
		m.palette.recent = readRecentCommands()
	}
	m.showHelp = false
	m.showInfo = false
	cmd := m.startInput(inputPalette, ": ", "")
	m.setStatus("", false)
	m.refresh()
	return cmd
}

func (m *Model) openAllPalette(mode string) tea.Cmd {
	cmd := m.openPalette(mode)
	m.palette.full = true
	m.palette.pages = m.newCompletion().pages
	if m.cfg.Tour != nil {
		m.palette.later, _ = m.cfg.Tour.List()
	}
	return cmd
}

func (m Model) paletteRows(query string) []paletteRow {
	if m.palette == nil {
		return nil
	}
	km := m.keyMapping()
	defaults := make(map[string]bool)
	defaultMap := currentUIKeymap().mapping
	for _, b := range defaultMap.Bindings(m.palette.mode) {
		defaults[b.Command] = true
	}
	if modeInheritsReading(m.palette.mode) {
		for _, b := range defaultMap.Bindings(modeReading) {
			defaults[b.Command] = true
		}
	}
	bindings := km.DisplayBindings(m.palette.mode)
	keysByID := make(map[string][]string)
	for _, b := range bindings {
		sequence := strings.Join(b.Keys, " ")
		if !containsString(keysByID[b.Command], sequence) {
			keysByID[b.Command] = append(keysByID[b.Command], sequence)
		}
	}
	query = strings.TrimSpace(query)
	var rows []paletteRow
	for _, command := range km.Commands() {
		if command.ID == "palette.open" || command.ID == "palette.open-all" || !m.commandAvailable(command.ID) {
			continue
		}
		keys := keysByID[command.ID]
		if len(keys) == 0 && !defaults[command.ID] {
			continue
		}
		haystack := strings.Join([]string{command.Desc, command.ID, command.Group}, " ")
		if query != "" && !fuzzy(haystack, query) {
			continue
		}
		rank := paletteRank(command, query)
		if query == "" {
			if i := slices.Index(m.palette.recent, command.ID); i >= 0 {
				rank = i - len(m.palette.recent)
			}
		}
		sort.Strings(keys)
		rows = append(rows, paletteRow{command: command, keys: keys, rank: rank})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].rank != rows[j].rank {
			return rows[i].rank < rows[j].rank
		}
		if rows[i].command.Desc != rows[j].command.Desc {
			return rows[i].command.Desc < rows[j].command.Desc
		}
		return rows[i].command.ID < rows[j].command.ID
	})
	return rows
}

// allPaletteRows combines command rows with the open prompt's page candidates
// and its ranker, then adds the current document's links and anchors.
func (m Model) allPaletteRows(query string) []paletteRow {
	var rows []paletteRow
	for _, row := range m.paletteRows("") {
		if fuzzy(row.command.Desc+" "+row.command.ID+" "+row.command.Group, query) {
			row.kind, row.label, row.rank = "command", row.command.Desc, paletteRank(row.command, query)
			rows = append(rows, row)
		}
	}
	c := completion{pages: m.palette.pages, now: time.Now()}
	c.mode = completePages
	c.rank(context.Background(), c.pages, query)
	for _, page := range c.matches {
		idx := -1
		if page.source == "tab" {
			for i := range m.tabs {
				u := firstSet(m.tabs[i].pendingURL, m.tabs[i].loadingTo)
				if m.tabs[i].cur != nil {
					u = m.tabs[i].cur.url
				}
				if u == page.URL {
					idx = i
					break
				}
			}
		}
		rank := map[string]int{"tab": 10, "bm": 11, "later": 12, "hist": 13}[page.source]
		rows = append(rows, paletteRow{kind: page.source, label: page.label(), url: page.URL, tab: idx, rank: rank})
	}
	{
		for _, it := range m.palette.later {
			label := openCandidate{URL: it.URL, Title: it.Title}.label()
			if fuzzy(label, query) {
				rows = append(rows, paletteRow{kind: "later", label: label, url: it.URL, rank: 12})
			}
		}
	}
	if m.cur != nil && m.cur.res != nil {
		for _, link := range m.cur.res.Links {
			if link.URL == "" {
				continue
			}
			label := openLabel(link.Text) + " — " + openLabel(link.URL)
			if fuzzy(label, query) {
				rows = append(rows, paletteRow{kind: "link", label: label, url: link.URL, line: link.Line, rank: 14})
			}
		}
		for anchor, line := range m.cur.res.Anchors {
			label := anchor
			if line >= 0 && line < len(m.cur.res.Plain) && strings.TrimSpace(m.cur.res.Plain[line]) != "" {
				label = strings.TrimSpace(m.cur.res.Plain[line])
			}
			if fuzzy(label, query) {
				rows = append(rows, paletteRow{kind: "heading", label: openLabel(label), url: anchor, line: line, rank: 15})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].rank != rows[j].rank {
			return rows[i].rank < rows[j].rank
		}
		return strings.ToLower(rows[i].label) < strings.ToLower(rows[j].label)
	})
	return rows
}

func paletteRank(command keymap.Command, query string) int {
	if query == "" {
		return 0
	}
	q := strings.ToLower(query)
	fields := []string{strings.ToLower(command.Desc), strings.ToLower(command.ID), strings.ToLower(command.Group)}
	for _, field := range fields {
		if field == q {
			return 0
		}
	}
	for _, field := range fields[:2] {
		for _, word := range strings.FieldsFunc(field, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if strings.HasPrefix(word, q) {
				return 1
			}
		}
	}
	for _, field := range fields {
		if strings.Contains(field, q) {
			return 2
		}
	}
	return 3
}

func (m Model) commandAvailable(id string) bool {
	switch {
	case strings.HasPrefix(id, "source."):
		return m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Source
	case strings.HasPrefix(id, "diff."):
		return m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff
	case strings.HasPrefix(id, "pr."):
		return m.cur != nil && m.cur.page != nil && m.cur.page.Doc.Meta.PR != nil
	case strings.HasPrefix(id, "feed."):
		return m.feedPage
	case strings.HasPrefix(id, "page.feed-"):
		if id == "page.feed-subscribe-source" {
			return m.cur != nil && m.cur.feedSource != nil
		}
		return m.showInfo && m.cur != nil && m.cur.res != nil && len(m.cur.res.Feeds) > 0
	case id == "command.slot":
		return len(m.cfg.Commands) > 0
	case id == "org.protocol":
		return m.cur != nil && m.cur.res != nil && isWebCaptureURL(m.cur.url) != ""
	}
	return true
}

func (p *commandPalette) lines(rows []paletteRow, filter string, height int) []string {
	labels := make([]string, 0, len(rows))
	for _, row := range rows {
		label := render.Sanitize(row.command.Desc)
		if row.kind != "" && row.kind != "command" {
			label = "[" + row.kind + "] " + render.Sanitize(row.label)
		}
		if filter != "" {
			label = highlightPaletteMatch(label, filter)
		}
		if len(row.keys) > 0 {
			label += "  " + styleDim.Render(strings.Join(row.keys, ", "))
		}
		if row.kind == "command" && filter != "" && fuzzy(row.command.ID, filter) {
			label += "  " + styleDim.Render(row.command.ID)
		}
		labels = append(labels, label)
	}
	visible := max(height-6, 1)
	start := max(0, p.cursor-visible+1)
	if start > len(labels)-visible {
		start = max(0, len(labels)-visible)
	}
	end := min(len(labels), start+visible)
	shown := labels[start:end]
	title := "Commands"
	if p.step != "" {
		title = p.step
	}
	if p.full {
		title = "Search"
	}
	return paletteBoxLines(title, filter, shown, p.cursor-start)
}

func (m Model) currentPaletteRows() []paletteRow {
	query := strings.TrimSpace(m.input.Value())
	if m.palette != nil && m.palette.step != "" {
		var rows []paletteRow
		for _, row := range m.palette.steps {
			if fuzzy(row.label, query) {
				rows = append(rows, row)
			}
		}
		return rows
	}
	if strings.HasPrefix(query, ">") {
		return m.paletteRows(strings.TrimSpace(strings.TrimPrefix(query, ">")))
	}
	if strings.HasPrefix(query, "@") {
		rows := make([]paletteRow, 0, len(m.compl.matches))
		for _, file := range m.compl.matches {
			rows = append(rows, paletteRow{kind: "file", label: file.label(), url: file.URL})
		}
		return rows
	}
	if m.palette != nil && m.palette.full {
		return m.allPaletteRows(query)
	}
	return m.paletteRows(query)
}

const recentCommandLimit = 20

func recentCommandFile() string {
	dir, err := history.StateDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "palette-recent")
}

func readRecentCommands() []string {
	path := recentCommandFile()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var ids []string
	for _, id := range strings.Fields(string(data)) {
		if currentUIKeymap().commands[id] != nil && !containsString(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids[:min(len(ids), recentCommandLimit)]
}

func writeRecentCommand(id string) {
	path := recentCommandFile()
	if path == "" || currentUIKeymap().commands[id] == nil {
		return
	}
	ids := []string{id}
	for _, old := range readRecentCommands() {
		if old != id {
			ids = append(ids, old)
		}
	}
	ids = ids[:min(len(ids), recentCommandLimit)]
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	_ = os.WriteFile(path, []byte(strings.Join(ids, "\n")+"\n"), 0600)
	_ = os.Chmod(path, 0600)
}

func highlightPaletteMatch(label, query string) string {
	q := []rune(strings.ToLower(query))
	if len(q) == 0 {
		return label
	}
	runes := []rune(label)
	var out strings.Builder
	qi := 0
	for _, r := range runes {
		if qi < len(q) && unicode.ToLower(r) == q[qi] {
			out.WriteString(styleSel.Render(string(r)))
			qi++
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func paletteBoxLines(title, query string, labels []string, cursor int) []string {
	lines := []string{styleBold(title), "filter: " + query, styleDim.Render("↑/↓ select · enter runs · esc closes"), ""}
	if len(labels) == 0 {
		return append(lines, styleDim.Render("no matching commands"))
	}
	for i, label := range labels {
		if i == cursor {
			label = styleSel.Render("› " + label)
		} else {
			label = "  " + label
		}
		lines = append(lines, label)
	}
	return lines
}

// overlayPalette draws an opaque, ANSI-aware box on top of the current page.
func overlayPalette(body string, width, height int, lines []string) string {
	if width < 1 || height < 1 {
		return body
	}
	boxWidth := min(width, 76)
	inner := max(boxWidth-4, 1)
	maxRows := max(height-2, 1)
	if len(lines) > maxRows {
		lines = lines[:maxRows]
	}
	box := make([]string, 0, len(lines)+2)
	box = append(box, "┌"+strings.Repeat("─", boxWidth-2)+"┐")
	for _, line := range lines {
		line = ansi.Truncate(line, inner, "")
		box = append(box, "│ "+line+strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+" │")
	}
	box = append(box, "└"+strings.Repeat("─", boxWidth-2)+"┘")
	if len(box) > height {
		box = box[:height]
	}
	base := strings.Split(body, "\n")
	for len(base) < height {
		base = append(base, "")
	}
	left := (width - boxWidth) / 2
	top := max(0, (height-len(box))/2)
	for i, row := range box {
		y := top + i
		if y >= len(base) {
			break
		}
		base[y] = ansi.Cut(base[y], 0, left) + row + ansi.Cut(base[y], left+boxWidth, width)
	}
	return strings.Join(base[:min(len(base), height)], "\n")
}

func (m Model) updatePalette(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.palette
	switch msg.String() {
	case "esc", "ctrl+g", "ctrl+c":
		if p.step != "" {
			p.step, p.steps = "", nil
			m.input.SetValue("")
			p.cursor = 0
			m.refresh()
			return m, nil
		}
		m.closeCompletion()
		m.palette = nil
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		m.pendingSeq = nil
		m.refresh()
		return m, nil
	case "enter":
		rows := m.currentPaletteRows()
		if len(rows) == 0 {
			return m, nil
		}
		p.cursor = min(p.cursor, len(rows)-1)
		selected, mode := rows[p.cursor], p.mode
		if (selected.kind == "command" || selected.kind == "") && (selected.command.ID == "link.follow" || selected.command.ID == "tab.select") {
			p.step = "Choose a link"
			if selected.command.ID == "tab.select" {
				p.step = "Choose a tab"
			}
			p.steps = nil
			if selected.command.ID == "link.follow" && m.cur != nil && m.cur.res != nil {
				for _, link := range m.cur.res.Links {
					if link.URL != "" {
						p.steps = append(p.steps, paletteRow{kind: "step-link", label: openLabel(link.Text) + " — " + openLabel(link.URL), url: link.URL, line: link.Line})
					}
				}
			}
			if selected.command.ID == "tab.select" {
				for i, tab := range m.tabs {
					u := firstSet(tab.pendingURL, tab.loadingTo)
					if tab.cur != nil {
						u = tab.cur.url
					}
					p.steps = append(p.steps, paletteRow{kind: "tab", label: fmt.Sprintf("%d  %s", i+1, cleanText(u, 120)), url: u, tab: i})
				}
			}
			m.input.SetValue("")
			p.cursor = 0
			m.refresh()
			return m, nil
		}
		m.palette = nil
		m.closeCompletion()
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		m.pendingSeq = nil
		if selected.kind == "command" || selected.kind == "" {
			if !m.cfg.Private && m.cfg.History != nil {
				writeRecentCommand(selected.command.ID)
			}
			return m.runPaletteCommand(mode, selected.command.ID)
		}
		return m.runPaletteItem(selected)
	case "up", "ctrl+p", "shift+tab":
		p.cursor = max(0, p.cursor-1)
	case "down", "ctrl+n", "tab":
		p.cursor = min(p.cursor+1, max(len(m.currentPaletteRows())-1, 0))
	case "backspace":
		if r := []rune(m.input.Value()); len(r) > 0 {
			m.input.SetValue(string(r[:len(r)-1]))
			p.cursor = 0
		}
	default:
		before := m.input.Value()
		m.input, _ = m.input.Update(msg)
		if m.input.Value() != before {
			p.cursor = 0
		}
	}
	var cmd tea.Cmd
	if strings.HasPrefix(m.input.Value(), "@") && m.compl.id == 0 {
		m.openPromptID++
		m.compl = completion{id: m.openPromptID, mode: completeFiles}
		cmd = tea.Batch(m.findFiles(), m.rankFiles())
	} else if strings.HasPrefix(m.input.Value(), "@") {
		cmd = m.rankFiles()
	}
	rows := m.currentPaletteRows()
	if len(rows) == 0 {
		p.cursor = 0
	} else if p.cursor >= len(rows) {
		p.cursor = len(rows) - 1
	}
	m.refresh()
	return m, cmd
}

func (m Model) choosePaletteRow(row paletteRow) (tea.Model, tea.Cmd) {
	mode := m.palette.mode
	if row.kind == "command" || row.kind == "" {
		if !m.cfg.Private && m.cfg.History != nil {
			writeRecentCommand(row.command.ID)
		}
		m.palette = nil
		m.closeCompletion()
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		return m.runPaletteCommand(mode, row.command.ID)
	}
	m.palette = nil
	m.closeCompletion()
	m.inputKind = inputNone
	m.input.Blur()
	m.input.SetValue("")
	return m.runPaletteItem(row)
}

func (m Model) updatePaletteMouse(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if m.palette == nil {
		return m, nil
	}
	rows := m.currentPaletteRows()
	height := m.vp.Height()
	lines := m.palette.lines(rows, m.input.Value(), height)
	boxWidth := min(m.width, 76)
	left, top := (m.width-boxWidth)/2, max(0, (height-min(len(lines)+2, height))/2)
	chrome := 1
	if len(m.tabs) > 1 {
		chrome++
	}
	inside := msg.X >= left && msg.X < left+boxWidth && msg.Y >= chrome+top && msg.Y < chrome+top+len(lines)+2
	if !inside {
		m.closeCompletion()
		m.palette = nil
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		m.refresh()
		return m, nil
	}
	rowAt := msg.Y - chrome - top - 1 - 4
	visible := max(height-6, 1)
	start := max(0, m.palette.cursor-visible+1)
	if start > len(rows)-visible {
		start = max(0, len(rows)-visible)
	}
	index := start + rowAt
	if rowAt >= 0 && index >= 0 && index < len(rows) {
		return m.choosePaletteRow(rows[index])
	}
	return m, nil
}

func (m Model) runPaletteCommand(mode, id string) (tea.Model, tea.Cmd) {
	args := commandArgs{mode: mode}
	if mode == modeInfo && m.infoPrefix != "" && id != "help.toggle" {
		return m.pickInfoFeed(0)
	}
	if mode != modeVisual && mode != modeInfo && !directSequenceCommand(id) && (id != "help.toggle" || mode == modeHelp) {
		if m.feedConfirm {
			return m.answerFeedConfirmation(id == "link.copy")
		}
		m.bracketKey = ""
	}

	// Keep the palette's command variants explicit and independent of bindings.
	switch id {
	case "visual.word":
		args.value = int(previousWord)
	case "visual.edge":
		args.value = 1
	case "visual.move-down":
		args.value = 1 // half a page
	case "link.follow":
		args.value = disabledFollow
	case "link.next":
		m.armBracket(nextPage)
	case "link.previous":
		m.armBracket(previousPage)
	case "nav.next-page", "nav.previous-page":
		args.pageOrigin = &m.bracketY
	}
	return m.invokeCommand(id, args)
}

func (m Model) runPaletteItem(row paletteRow) (tea.Model, tea.Cmd) {
	switch row.kind {
	case "tab":
		if row.tab >= 0 && row.tab < len(m.tabs) {
			m.restoreTab(row.tab)
			return m, nil
		}
	case "heading":
		m.vp.SetYOffset(max(row.line+m.headerLines(), 0))
		m.refresh()
		return m, nil
	case "link", "step-link":
		if m.cur != nil && m.cur.res != nil {
			for i, link := range m.cur.res.Links {
				if link.URL == row.url {
					m.selected = i + 1
					return m.invokeCommand("link.open", commandArgs{mode: m.keyMode()})
				}
			}
		}
	}
	if row.url != "" {
		return m, m.load(row.url, false)
	}
	return m, nil
}
