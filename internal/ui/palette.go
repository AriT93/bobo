package ui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/keymap"
)

type commandPalette struct {
	mode   string
	cursor int
}

type paletteRow struct {
	command keymap.Command
	keys    []string
	rank    int
}

func (m *Model) openPalette(mode string) tea.Cmd {
	m.palette = &commandPalette{mode: mode}
	m.showHelp = false
	m.showInfo = false
	cmd := m.startInput(inputPalette, ": ", "")
	m.setStatus("", false)
	m.refresh()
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
		if command.ID == "palette.open" || !m.commandAvailable(command.ID) {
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

func (p *commandPalette) lines(rows []paletteRow, filter string) []string {
	labels := make([]string, 0, len(rows))
	for _, row := range rows {
		label := fmt.Sprintf("%-32s %s", row.command.Desc, row.command.ID)
		if len(row.keys) > 0 {
			label += "  " + strings.Join(row.keys, ", ")
		}
		labels = append(labels, label)
	}
	return pickerListLines("Command palette", "type to filter · ↑/↓ select · enter runs · esc closes", filter, labels, p.cursor, "no matching commands")
}

func (m Model) updatePalette(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.palette
	switch msg.String() {
	case "esc", "ctrl+g", "ctrl+c":
		m.palette = nil
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		m.pendingSeq = nil
		m.refresh()
		return m, nil
	case "enter":
		rows := m.paletteRows(m.input.Value())
		if len(rows) == 0 {
			return m, nil
		}
		p.cursor = min(p.cursor, len(rows)-1)
		id, mode := rows[p.cursor].command.ID, p.mode
		m.palette = nil
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		m.pendingSeq = nil
		return m.runPaletteCommand(mode, id)
	case "up", "ctrl+p", "shift+tab":
		p.cursor = max(0, p.cursor-1)
	case "down", "ctrl+n", "tab":
		p.cursor = min(p.cursor+1, max(len(m.paletteRows(m.input.Value()))-1, 0))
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
	rows := m.paletteRows(m.input.Value())
	if len(rows) == 0 {
		p.cursor = 0
	} else if p.cursor >= len(rows) {
		p.cursor = len(rows) - 1
	}
	m.refresh()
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
