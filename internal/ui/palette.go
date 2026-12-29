package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/history"
	"github.com/AriT93/bobo/internal/keymap"
	"github.com/AriT93/bobo/internal/render"
	"github.com/AriT93/bobo/internal/tour"
	"github.com/charmbracelet/x/ansi"
)

type commandPalette struct {
	mode          string
	cursor        int
	full          bool
	step          string
	steps         []paletteRow
	pages         []openCandidate
	pageRows      []paletteRow
	sourceQuery   string
	sourceMatches []int // indexes into pageRows, before per-group display limits
	commandRows   []paletteRow
	commandsValid bool
	later         []tour.Item
	recent        []string
	rows          []paletteRow
	query         string
	valid         bool
}

type paletteRow struct {
	command   keymap.Command
	keys      []string
	rank      int
	kind      string
	label     string
	url       string
	line      int
	tab       int
	link      int
	order     int
	score     int
	match     []int
	matchText string
	folded    string
}

func (m *Model) openPalette(mode string) tea.Cmd {
	if m.img != nil {
		m.img.hide()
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
	p := m.palette
	if !p.commandsValid {
		p.commandRows = m.buildPaletteRows()
		p.commandsValid = true
	}
	query = strings.TrimSpace(query)
	rows := make([]paletteRow, 0, len(p.commandRows))
	for _, base := range p.commandRows {
		row := base
		if query != "" {
			row.kind = "command"
			row.label, row.score, row.matchText = paletteCommandMatch(query, row.command)
			if row.score < 0 {
				continue
			}
		}
		rows = append(rows, row)
	}
	sortPaletteRows(rows, query)
	return rows
}

func (m Model) buildPaletteRows() []paletteRow {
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
	var rows []paletteRow
	for _, command := range km.Commands() {
		if command.ID == "palette.open" || command.ID == "palette.open-all" || !m.commandAvailable(command.ID) {
			continue
		}
		keys := keysByID[command.ID]
		if len(keys) == 0 && !defaults[command.ID] {
			continue
		}
		kind := "command"
		rank := 0
		if slices.Contains(m.palette.recent, command.ID) {
			kind = "recent"
			rank = slices.Index(m.palette.recent, command.ID)
		}
		sort.Strings(keys)
		label := command.Desc
		rows = append(rows, paletteRow{command: command, keys: keys, kind: kind, label: label, rank: rank})
	}
	sortPaletteRows(rows, "")
	return rows
}

// allPaletteRows combines command rows with the open prompt's page candidates
// and its ranker, then adds the current document's links and anchors.
func (m Model) allPaletteRows(query string) []paletteRow {
	var rows []paletteRow
	for _, row := range m.paletteRows("") {
		if query != "" {
			row.kind = "command"
			row.label, row.score, row.matchText = paletteCommandMatch(query, row.command)
		}
		if query == "" || row.score >= 0 {
			rows = append(rows, row)
		}
	}
	foldedQuery := strings.ToLower(strings.TrimSpace(query))
	later := make(map[string]tour.Item, len(m.palette.later))
	for _, item := range m.palette.later {
		if _, exists := later[item.URL]; !exists {
			later[item.URL] = item
		}
	}
	if m.palette.pageRows == nil && len(m.palette.pages) > 0 {
		m.palette.pageRows = make([]paletteRow, 0, len(m.palette.pages))
		for _, page := range m.palette.pages {
			label := page.label()
			row := paletteRow{kind: paletteSourceKind(page.source), label: label, url: page.URL, tab: page.tabIndex, score: 0, matchText: label, folded: strings.ToLower(label)}
			m.palette.pageRows = append(m.palette.pageRows, row)
		}
	}
	pageGroups := make(map[string][]paletteRow)
	pageIndexes := m.palette.sourceMatches
	usePreviousMatches := query != "" && m.palette.sourceQuery != "" && strings.HasPrefix(query, m.palette.sourceQuery) && len(query) > len(m.palette.sourceQuery)
	candidateCount := len(m.palette.pageRows)
	if usePreviousMatches {
		candidateCount = len(pageIndexes)
	}
	var nextSourceMatches []int
	if query != "" {
		nextSourceMatches = make([]int, 0, candidateCount)
	}
	for i := 0; i < candidateCount; i++ {
		pageIndex := i
		if usePreviousMatches {
			pageIndex = pageIndexes[i]
		}
		indexed := m.palette.pageRows[pageIndex]
		page := openCandidate{URL: indexed.url, source: indexed.kind, tabIndex: indexed.tab}
		if query == "" && page.source != "tab" {
			continue
		}
		if _, savedForLater := later[page.URL]; savedForLater {
			continue
		}
		label, folded := indexed.label, indexed.folded
		score := paletteMatchScoreFolded(foldedQuery, folded)
		if query == "" || score >= 0 {
			kind := indexed.kind
			matched := paletteRow{kind: kind, label: label, url: page.URL, tab: page.tabIndex, score: score, matchText: label, folded: folded}
			if query != "" {
				nextSourceMatches = append(nextSourceMatches, pageIndex)
			}
			pageGroups[kind] = insertPaletteRow(pageGroups[kind], matched, maxCompletions)
		}
	}
	var pageRows []paletteRow
	for _, group := range pageGroups {
		pageRows = append(pageRows, group...)
	}
	sortPaletteRows(pageRows, query)
	if query != "" {
		m.palette.sourceQuery = query
		m.palette.sourceMatches = nextSourceMatches
	} else {
		m.palette.sourceQuery = ""
		m.palette.sourceMatches = nil
	}
	rows = append(rows, pageRows...)
	for url, it := range later {
		if query == "" {
			continue
		}
		label := openCandidate{URL: url, Title: it.Title}.label()
		score := paletteMatchScore(query, label)
		if query == "" || score >= 0 {
			rows = append(rows, paletteRow{kind: "later", label: label, url: url, score: score, matchText: label})
		}
	}
	if m.cur != nil && m.cur.res != nil {
		for i, link := range m.cur.res.Links {
			if query == "" {
				continue
			}
			if link.URL == "" {
				continue
			}
			label := openLabel(link.Text) + " — " + openLabel(link.URL)
			score := paletteMatchScore(query, label)
			if query == "" || score >= 0 {
				rows = append(rows, paletteRow{kind: "link", label: label, url: link.URL, line: link.Line, link: i, score: score, matchText: label})
			}
		}
		for _, heading := range m.cur.res.Headings {
			label := openLabel(heading.Text)
			score := paletteMatchScore(query, label)
			if query == "" || score >= 0 {
				rows = append(rows, paletteRow{kind: "heading", label: label, url: heading.ID, line: heading.Line, order: len(rows), score: score, matchText: label})
			}
		}
	}
	sortPaletteRows(rows, query)
	return rows
}

func insertPaletteRow(rows []paletteRow, row paletteRow, limit int) []paletteRow {
	index := sort.Search(len(rows), func(i int) bool {
		if rows[i].score != row.score {
			return rows[i].score < row.score
		}
		return paletteRowFolded(rows[i]) >= paletteRowFolded(row)
	})
	if index >= limit {
		return rows
	}
	rows = append(rows, paletteRow{})
	copy(rows[index+1:], rows[index:])
	rows[index] = row
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func paletteMatchScoreFolded(q, text string) int {
	if q == "" {
		return 0
	}
	switch {
	case text == q:
		return 4_000_000
	case strings.HasPrefix(text, q):
		return 3_000_000
	case paletteWordPrefix(text, q):
		return 3_000_000 - strings.Index(text, q)
	case strings.Contains(text, q):
		return 2_000_000 - strings.Index(text, q)
	}
	if score, ok := paletteFuzzyScore(q, text); ok {
		return 1_000_000 + score
	}
	return -1
}

func paletteFuzzyScore(query, candidate string) (int, bool) {
	byteAt, runeAt, last, score := 0, 0, -2, 0
	matched := false
	previous := rune(0)
	for _, q := range query {
		if unicode.IsSpace(q) {
			continue
		}
		found := false
		for byteAt < len(candidate) {
			r, size := utf8.DecodeRuneInString(candidate[byteAt:])
			if unicode.ToLower(r) == q {
				score += 12 - min(runeAt, 40)
				if runeAt == 0 || !unicode.IsLetter(previous) && !unicode.IsDigit(previous) {
					score += 16
				}
				if last == runeAt-1 {
					score += 20
				}
				last, matched, found, previous = runeAt, true, true, r
				byteAt += size
				runeAt++
				break
			}
			previous = r
			byteAt += size
			runeAt++
		}
		if !found {
			return 0, false
		}
	}
	if matched {
		return score, true
	}
	return 0, false
}

func paletteSourceKind(source string) string {
	switch source {
	case "tab":
		return "tab"
	case "bm":
		return "bookmark"
	case "hist":
		return "history"
	default:
		return source
	}
}

func paletteMatch(query, candidate string) (int, []int) {
	q := strings.ToLower(strings.TrimSpace(query))
	text := strings.ToLower(candidate)
	score := paletteMatchScoreFolded(q, text)
	if score < 0 || q == "" {
		return score, nil
	}
	return score, paletteMatchPositionsFolded(q, text)
}

func paletteMatchPositionsFolded(query, candidate string) []int {
	if query == "" || candidate == "" {
		return nil
	}
	if strings.HasPrefix(candidate, query) {
		return sequentialPalettePositions(0, utf8.RuneCountInString(query))
	}
	if paletteWordPrefix(candidate, query) {
		for i := range candidate {
			if (i == 0 || !unicode.IsLetter(runeAtByte(candidate, i-1)) && !unicode.IsDigit(runeAtByte(candidate, i-1))) && strings.HasPrefix(candidate[i:], query) {
				return sequentialPalettePositions(utf8.RuneCountInString(candidate[:i]), utf8.RuneCountInString(query))
			}
		}
	}
	if at := strings.Index(candidate, query); at >= 0 {
		first := utf8.RuneCountInString(candidate[:at])
		return sequentialPalettePositions(first, utf8.RuneCountInString(query))
	}
	positions := make([]int, 0, utf8.RuneCountInString(query))
	byteAt, runeAt := 0, 0
	for _, q := range query {
		if unicode.IsSpace(q) {
			continue
		}
		found := false
		for byteAt < len(candidate) {
			r, size := utf8.DecodeRuneInString(candidate[byteAt:])
			if r == q {
				positions = append(positions, runeAt)
				byteAt += size
				runeAt++
				found = true
				break
			}
			byteAt += size
			runeAt++
		}
		if !found {
			return nil
		}
	}
	return positions
}

func sequentialPalettePositions(start, count int) []int {
	positions := make([]int, count)
	for i := range positions {
		positions[i] = start + i
	}
	return positions
}

func runeAtByte(text string, byteIndex int) rune {
	if byteIndex <= 0 || byteIndex > len(text) {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(text[:byteIndex])
	return r
}

func paletteWordPrefix(text, query string) bool {
	var previous rune
	for i, r := range text {
		if (i == 0 || !unicode.IsLetter(previous) && !unicode.IsDigit(previous)) && strings.HasPrefix(text[i:], query) {
			return true
		}
		previous = r
	}
	return false
}

func paletteBestMatch(query string, candidates []string) (int, string) {
	best := -1
	var matchedText string
	for _, candidate := range candidates {
		score := paletteMatchScore(query, candidate)
		if score > best {
			best, matchedText = score, candidate
		}
	}
	return best, matchedText
}

func paletteMatchScore(query, candidate string) int {
	return paletteMatchScoreFolded(strings.ToLower(strings.TrimSpace(query)), strings.ToLower(candidate))
}

func paletteCommandMatch(query string, command keymap.Command) (label string, score int, matchText string) {
	label = command.Desc
	score, matchText = paletteBestMatch(query, []string{command.Desc, command.ID, command.Group})
	if score >= 0 && strings.EqualFold(matchText, command.ID) {
		label += "  " + command.ID
	} else if score >= 0 && strings.EqualFold(matchText, command.Group) {
		label += "  " + command.Group
	}
	if score >= 0 {
		matchText = label
	}
	return
}

func sortPaletteRows(rows []paletteRow, query string) {
	if query == "" {
		order := map[string]int{"recent": 0, "tab": 1, "heading": 2, "command": 3, "bookmark": 4, "later": 5, "history": 6, "link": 7, "file": 8}
		sort.SliceStable(rows, func(i, j int) bool {
			if order[rows[i].kind] != order[rows[j].kind] {
				return order[rows[i].kind] < order[rows[j].kind]
			}
			if rows[i].kind == "recent" && rows[i].rank != rows[j].rank {
				return rows[i].rank < rows[j].rank
			}
			if rows[i].kind == "heading" && rows[i].order != rows[j].order {
				return rows[i].order < rows[j].order
			}
			return paletteRowFolded(rows[i]) < paletteRowFolded(rows[j])
		})
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].score != rows[j].score {
			return rows[i].score > rows[j].score
		}
		return paletteRowFolded(rows[i]) < paletteRowFolded(rows[j])
	})
	// Give each matching kind a chance to appear before showing its long tail.
	groups := make([]string, 0)
	seen := make(map[string]bool)
	for _, row := range rows {
		if !seen[row.kind] {
			seen[row.kind] = true
			groups = append(groups, row.kind)
		}
	}
	if len(groups) < 2 {
		return
	}
	buckets := make(map[string][]paletteRow, len(groups))
	for _, row := range rows {
		buckets[row.kind] = append(buckets[row.kind], row)
	}
	ordered := make([]paletteRow, 0, len(rows))
	starts := make(map[string]int, len(groups))
	active := append([]string(nil), groups...)
	for len(active) > 1 {
		next := active[:0]
		for _, group := range active {
			end := min(starts[group]+5, len(buckets[group]))
			ordered = append(ordered, buckets[group][starts[group]:end]...)
			starts[group] = end
			if end < len(buckets[group]) {
				next = append(next, group)
			}
		}
		active = next
	}
	if len(active) == 1 {
		group := active[0]
		ordered = append(ordered, buckets[group][starts[group]:]...)
	}
	copy(rows, ordered)
}

func paletteRowFolded(row paletteRow) string {
	if row.folded != "" {
		return row.folded
	}
	return strings.ToLower(row.label)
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

type paletteBoxLayout struct {
	left, top, width, height, chrome int
	lines                            []string
	rowLines                         map[int]int
}

func paletteGroupName(kind string) string {
	switch kind {
	case "recent":
		return "Recent"
	case "command":
		return "Commands"
	case "tab":
		return "Tabs"
	case "bookmark":
		return "Bookmarks"
	case "later":
		return "Read later"
	case "history":
		return "History"
	case "link", "step-link":
		return "Links"
	case "heading":
		return "Headings"
	case "file":
		return "Files"
	default:
		return "Choices"
	}
}

func (p *commandPalette) layout(rows []paletteRow, input string, width, terminalHeight, bodyHeight, chrome int) paletteBoxLayout {
	boxWidth := min(width, 76)
	maxBoxHeight := bodyHeight
	if width >= 60 && terminalHeight >= 16 {
		maxBoxHeight = min(bodyHeight, max(6, terminalHeight*3/5))
	}
	contentCap := max(maxBoxHeight-2, 1)
	title := "Commands"
	if p.full {
		title = "Search"
	}
	if p.step != "" {
		title = p.step
	}
	lines := []string{styleBold(title), input}
	hint := "↑/↓ select · enter runs · esc closes"
	if p.full {
		hint += " · > commands · @ files"
	}
	lines = append(lines, styleDim.Render(hint))
	maxResults := min(14, max(contentCap-3, 1))
	start := max(0, min(p.cursor-maxResults/2, max(len(rows)-maxResults, 0)))
	end := min(len(rows), start+maxResults)
	for end > p.cursor+1 {
		if paletteDisplayCost(rows, start, end) <= contentCap-3 {
			break
		}
		end--
	}
	for start < p.cursor && paletteDisplayCost(rows, start, end) > contentCap-3 {
		start++
	}
	if start > p.cursor {
		start = p.cursor
	}
	if end < p.cursor+1 && p.cursor < len(rows) {
		end = p.cursor + 1
	}
	rowLines := make(map[int]int)
	lastGroup := ""
	inner := max(boxWidth-4, 1)
	keyWidth := min(24, max(8, inner/3))
	query := strings.TrimSpace(p.query)
	if strings.HasPrefix(query, ">") {
		query = strings.TrimSpace(strings.TrimPrefix(query, ">"))
	} else if strings.HasPrefix(query, "@") {
		query = strings.TrimSpace(strings.TrimPrefix(query, "@"))
	}
	for i := start; i < end; i++ {
		row := rows[i]
		group := paletteGroupName(row.kind)
		if group != lastGroup {
			lines = append(lines, styleDim.Render(group))
			lastGroup = group
		}
		label := render.Sanitize(row.label)
		keys := row.keys
		if len(keys) > 2 {
			keys = keys[:2]
		}
		rowKeyWidth := keyWidth
		if len(keys) == 0 {
			rowKeyWidth = 0
		}
		rowNameWidth := max(inner-rowKeyWidth-1, 1)
		positions := row.match
		if len(positions) == 0 && query != "" && row.score >= 0 {
			_, positions = paletteMatch(query, label)
		}
		nameRendered := ansi.Truncate(renderPaletteMatch(paletteMatchPositions(label, row.matchText, positions), i == p.cursor), max(rowNameWidth-2, 1), "…")
		keyText := ansi.Truncate(strings.Join(keys, ", "), rowKeyWidth, "…")
		namePad := max(rowNameWidth-2-ansi.StringWidth(nameRendered), 0)
		keyPad := max(rowKeyWidth-ansi.StringWidth(keyText), 0)
		selected := i == p.cursor
		marker := "  "
		if selected {
			marker = "› "
		}
		line := marker + nameRendered + strings.Repeat(" ", namePad+1) + strings.Repeat(" ", keyPad) + styleDim.Render(keyText)
		if selected {
			line = styleSel.Render(marker) + nameRendered + styleSel.Render(strings.Repeat(" ", namePad+1+keyPad)) + styleSel.Render(keyText)
		}
		rowLines[i] = len(lines)
		lines = append(lines, line)
	}
	if len(rows) == 0 {
		lines = append(lines, styleDim.Render("No results"))
	}
	if len(lines) > contentCap {
		lines = lines[:contentCap]
	}
	boxHeight := min(len(lines)+2, bodyHeight)
	top := max(0, min(bodyHeight-boxHeight, terminalHeight/3-chrome-boxHeight/2))
	return paletteBoxLayout{left: (width - boxWidth) / 2, top: top, width: boxWidth, height: boxHeight, chrome: chrome, lines: lines, rowLines: rowLines}
}

func paletteDisplayCost(rows []paletteRow, start, end int) int {
	cost, last := 0, ""
	for i := start; i < end; i++ {
		group := paletteGroupName(rows[i].kind)
		if group != last {
			cost++
			last = group
		}
		cost++
	}
	return cost
}

type paletteMatchPart struct {
	text  string
	match bool
}

func paletteMatchPositions(label, matchedText string, positions []int) []paletteMatchPart {
	if matchedText != label || len(positions) == 0 {
		return []paletteMatchPart{{text: label}}
	}
	marked := make(map[int]bool, len(positions))
	for _, pos := range positions {
		marked[pos] = true
	}
	runes := []rune(label)
	parts := make([]paletteMatchPart, 0, len(runes))
	for i, r := range runes {
		match := marked[i]
		if len(parts) > 0 && parts[len(parts)-1].match == match {
			parts[len(parts)-1].text += string(r)
		} else {
			parts = append(parts, paletteMatchPart{text: string(r), match: match})
		}
	}
	return parts
}

func renderPaletteMatch(parts []paletteMatchPart, selected bool) string {
	var out strings.Builder
	for _, part := range parts {
		if selected {
			style := styleSel
			if part.match {
				style = style.Underline(true).Bold(true)
			}
			out.WriteString(style.Render(part.text))
		} else if part.match {
			out.WriteString(styleMatch.Render(part.text))
		} else {
			out.WriteString(part.text)
		}
	}
	return out.String()
}

func (m Model) currentPaletteRows() []paletteRow {
	if m.palette == nil {
		return nil
	}
	raw := m.input.Value()
	p := m.palette
	if p.valid && p.query == raw {
		return p.rows
	}
	query := strings.TrimSpace(raw)
	var rows []paletteRow
	if p.step != "" {
		for _, row := range p.steps {
			if fuzzy(row.label, query) {
				rows = append(rows, row)
			}
		}
	} else if strings.HasPrefix(query, ">") {
		rows = m.paletteRows(strings.TrimSpace(strings.TrimPrefix(query, ">")))
	} else if strings.HasPrefix(query, "@") {
		fileQuery := strings.TrimSpace(strings.TrimPrefix(query, "@"))
		rows = make([]paletteRow, 0, len(m.compl.matches))
		for _, file := range m.compl.matches {
			label := file.label()
			score := paletteMatchScore(fileQuery, label)
			if fileQuery == "" || score >= 0 {
				rows = append(rows, paletteRow{kind: "file", label: label, url: file.URL, score: score, matchText: label})
			}
		}
		sortPaletteRows(rows, fileQuery)
	} else if p.full {
		rows = m.allPaletteRows(query)
	} else {
		rows = m.paletteRows(query)
	}
	p.query, p.rows, p.valid = raw, rows, true
	return p.rows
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
	boxWidth := min(width, 76)
	boxHeight := min(len(lines)+2, height)
	return overlayPaletteAt(body, width, height, lines, (width-boxWidth)/2, max(0, (height-boxHeight)/2))
}

func overlayPaletteAt(body string, width, height int, lines []string, left, top int) string {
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
	left = max(0, min(left, width-boxWidth))
	top = max(0, min(top, height-len(box)))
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
		return m.choosePaletteRow(rows[p.cursor])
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
	if (row.kind == "command" || row.kind == "recent" || row.kind == "") && (row.command.ID == "link.follow" || row.command.ID == "tab.select") {
		p := m.palette
		p.step = "Choose a link"
		if row.command.ID == "tab.select" {
			p.step = "Choose a tab"
		}
		p.steps = nil
		if row.command.ID == "link.follow" && m.cur != nil && m.cur.res != nil {
			for i, link := range m.cur.res.Links {
				if link.URL != "" {
					p.steps = append(p.steps, paletteRow{kind: "step-link", label: openLabel(link.Text) + " — " + openLabel(link.URL), url: link.URL, line: link.Line, link: i})
				}
			}
		}
		if row.command.ID == "tab.select" {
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
		p.valid = false
		m.refresh()
		return m, nil
	}
	mode := m.palette.mode
	if row.kind == "command" || row.kind == "recent" || row.kind == "" {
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
	chrome := 1
	if len(m.tabs) > 1 {
		chrome++
	}
	layout := m.palette.layout(rows, m.input.View(), m.width, m.height, height, chrome)
	inside := msg.X >= layout.left && msg.X < layout.left+layout.width && msg.Y >= chrome+layout.top && msg.Y < chrome+layout.top+layout.height
	if !inside {
		m.closeCompletion()
		m.palette = nil
		m.inputKind = inputNone
		m.input.Blur()
		m.input.SetValue("")
		m.refresh()
		return m, nil
	}
	lineAt := msg.Y - chrome - layout.top - 1
	for index, line := range layout.rowLines {
		if line == lineAt && index >= 0 && index < len(rows) {
			return m.choosePaletteRow(rows[index])
		}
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
			cmd := m.switchTab(row.tab)
			return m, cmd
		}
	case "heading":
		m.vp.SetYOffset(max(row.line+m.headerLines(), 0))
		m.refresh()
		return m, nil
	case "link", "step-link":
		if m.cur != nil && m.cur.res != nil && row.link >= 0 && row.link < len(m.cur.res.Links) {
			m.selected = row.link + 1
			return m.invokeCommand("link.open", commandArgs{mode: m.keyMode()})
		}
	}
	if row.url != "" {
		return m, m.load(row.url, false)
	}
	return m, nil
}
