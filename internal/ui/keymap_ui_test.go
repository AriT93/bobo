package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/history"
	"github.com/AriT93/bobo/internal/reader"
	"github.com/AriT93/bobo/internal/render"
	"github.com/AriT93/bobo/internal/tour"
	"github.com/charmbracelet/x/ansi"
)

func TestRuntimeHelpUsesCommandRegistry(t *testing.T) {
	for _, want := range []string{"nav.home", "g h", "git.history", "g l", "help.toggle", ", ?", "source.definition", "[visual] g d"} {
		if !strings.Contains(mustRuntimeHelp(t), want) {
			t.Errorf("runtime help is missing %q", want)
		}
	}
}

func TestDisplayedAliasesHideShiftLetters(t *testing.T) {
	for _, entry := range DefaultKeymapEntries() {
		for _, key := range entry.Keys {
			if key == "shift+h" || key == "shift+o" || key == "shift+g" || key == "shift+v" || key == "shift+n" || key == "shift+y" || key == "shift+m" {
				t.Errorf("display bindings include redundant alias %q for %s", key, entry.ID)
			}
		}
	}
	// These remain valid input bindings; only their displayed spellings are hidden.
	for _, tc := range []struct{ mode, alias, uppercase string }{{modeReading, "shift+o", "O"}, {modeVisual, "shift+v", "V"}, {modeVisual, "shift+n", "N"}} {
		foundAlias, foundUpper := false, false
		for _, b := range currentUIKeymap().mapping.Bindings(tc.mode) {
			if len(b.Keys) == 1 && b.Keys[0] == tc.alias {
				foundAlias = true
			}
			if len(b.Keys) == 1 && b.Keys[0] == tc.uppercase {
				foundUpper = true
			}
		}
		if !foundAlias || !foundUpper {
			t.Errorf("underlying alias %s / uppercase %s missing in %s", tc.alias, tc.uppercase, tc.mode)
		}
	}
	help := mustRuntimeHelp(t)
	if strings.Contains(help, "shift+o") || strings.Contains(help, "shift+v") || strings.Contains(help, "shift+n") {
		t.Fatal("runtime help displays redundant shift alias")
	}
}

func mustRuntimeHelp(t *testing.T) string {
	t.Helper()
	return (Model{}).runtimeHelp()
}

func TestCommandPaletteFiltersAndRanks(t *testing.T) {
	m := New(Config{})
	m.palette = &commandPalette{mode: modeReading}
	rows := m.paletteRows("history")
	if len(rows) == 0 || rows[0].command.ID != "git.history" {
		t.Fatalf("history results = %#v", rows)
	}
	rows = m.paletteRows("nav")
	if len(rows) < 2 {
		t.Fatalf("nav results = %#v", rows)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].rank < rows[i-1].rank {
			t.Fatalf("rank order = %#v", rows)
		}
	}
}

func TestPaletteMatchUsesOneScoreForRowsAndHighlights(t *testing.T) {
	for _, tc := range []struct{ query, text string }{
		{"center", "toggle centered text"},
		{"ce", "toggle centered text"},
		{"tab", "open a new tab"},
		{"org", "export view as Org"},
	} {
		score := paletteMatchScore(tc.query, tc.text)
		matchedScore, positions := paletteMatch(tc.query, tc.text)
		if score < 0 || matchedScore != score || len(positions) == 0 {
			t.Errorf("%q in %q: score=%d matchedScore=%d positions=%v", tc.query, tc.text, score, matchedScore, positions)
		}
	}
}

func TestFullPaletteIncrementalMatchesKeepUnshownCandidates(t *testing.T) {
	makeModel := func() Model {
		m := New(Config{Private: true})
		m.palette = &commandPalette{mode: modeReading, full: true, pages: make([]openCandidate, 1000)}
		for i := range m.palette.pages {
			m.palette.pages[i] = openCandidate{URL: fmt.Sprintf("https://history.example/%04d", i), Title: fmt.Sprintf("Research record %04d", i), source: "hist"}
		}
		m.palette.pages[997].Title = "River restoration project"
		m.palette.pages[997].URL = "https://history.example/river-restoration"
		return m
	}
	rowsEqual := func(a, b []paletteRow) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i].kind != b[i].kind || a[i].url != b[i].url || a[i].score != b[i].score {
				return false
			}
		}
		return true
	}
	for _, query := range []string{"river restoration", "river restoration project", "restoration"} {
		m := makeModel()
		for i := 1; i <= len(query); i++ {
			got := m.allPaletteRows(query[:i])
			want := makeModel().allPaletteRows(query[:i])
			if !rowsEqual(got, want) {
				t.Fatalf("incremental query %q differs from direct results", query[:i])
			}
		}
		for i := len(query) - 1; i >= 1; i-- {
			got := m.allPaletteRows(query[:i])
			want := makeModel().allPaletteRows(query[:i])
			if !rowsEqual(got, want) {
				t.Fatalf("backspace query %q differs from direct results", query[:i])
			}
		}
	}
}

func TestFullPalettePreservesHeadingAndTabOrder(t *testing.T) {
	m := New(Config{Private: true})
	m.cur = &entry{res: &reader.Result{Doc: &render.Doc{Headings: []render.Heading{{Text: "Zulu", Line: 8}, {Text: "Alpha", Line: 2}}}}}
	m.palette = &commandPalette{full: true, pages: []openCandidate{
		{URL: "https://same.example/", source: "tab", tabIndex: 1},
		{URL: "https://same.example/", source: "tab", tabIndex: 2},
	}}
	rows := m.allPaletteRows("")
	var headings, tabs []paletteRow
	for _, row := range rows {
		switch row.kind {
		case "heading":
			headings = append(headings, row)
		case "tab":
			tabs = append(tabs, row)
		}
	}
	if len(headings) != 2 || headings[0].label != "Zulu" || headings[1].label != "Alpha" {
		t.Fatalf("headings sorted by name instead of page order: %#v", headings)
	}
	gotTabs := map[int]bool{}
	for _, row := range tabs {
		gotTabs[row.tab] = true
	}
	if len(tabs) != 2 || !gotTabs[1] || !gotTabs[2] {
		t.Fatalf("same-URL tabs lost their indices: %#v", tabs)
	}
}

func TestRunPaletteTabSavesCurrentTabState(t *testing.T) {
	m := New(Config{})
	m.tabs = []tabState{{id: 1, input: textinput.New()}, {id: 2, input: textinput.New()}}
	m.activeTab = 0
	m.cur = mustEntry(t, "https://first.example/", "<html><body>first</body></html>")
	m.tabs[0].cur = m.cur
	m.tabs[1].cur = mustEntry(t, "https://second.example/", "<html><body>second</body></html>")
	m.width, m.height = 80, 24
	m.layout()
	m.selected = 4
	m.tabs[1].changed = true
	updated, _ := m.runPaletteItem(paletteRow{kind: "tab", tab: 1})
	m = updated.(Model)
	if m.activeTab != 1 || m.tabs[0].selected != 4 {
		t.Fatalf("palette tab switch active=%d saved selection=%d, want active 1 and saved 4", m.activeTab, m.tabs[0].selected)
	}
	if m.tabs[1].changed {
		t.Fatal("the chosen tab is still marked as changed")
	}
}

func TestPaletteRowsWithoutKeysUseAvailableWidth(t *testing.T) {
	p := &commandPalette{}
	label := "https://example.test/a-long-page-address-that-needs-room"
	layout := p.layout([]paletteRow{{kind: "history", label: label}}, ": ", 76, 24, 20, 0)
	if !strings.Contains(strings.Join(layout.lines, "\n"), label) {
		t.Fatalf("keyless row was clipped with unused key space: %#v", layout.lines)
	}
}

func TestPaletteCenterOrdering(t *testing.T) {
	m := New(Config{})
	m.palette = &commandPalette{mode: modeReading}
	rows := m.paletteRows("current")
	index := func(id string) int {
		for i, row := range rows {
			if row.command.ID == id {
				return i
			}
		}
		return -1
	}
	if got := index("nav.open-current"); got != 0 {
		t.Fatalf("open-current row = %d, rows=%#v", got, rows)
	}
}

func TestCommandPaletteHidesWrongViewRows(t *testing.T) {
	m := New(Config{})
	m.palette = &commandPalette{mode: modeReading}
	for _, row := range m.paletteRows("") {
		if strings.HasPrefix(row.command.ID, "source.") || strings.HasPrefix(row.command.ID, "diff.") || strings.HasPrefix(row.command.ID, "pr.") || strings.HasPrefix(row.command.ID, "feed.") {
			t.Errorf("wrong-view row visible: %s", row.command.ID)
		}
	}
}

func TestPaletteOverlayFitsTerminalAndKeepsWideCells(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {140, 40}} {
		got := overlayPalette(strings.Repeat("背景ページ\n", size[1]), size[0], size[1], []string{"Commands", "filter: 日本語", "very long title with a control\x1b[31m character"})
		lines := strings.Split(got, "\n")
		if len(lines) != size[1] {
			t.Fatalf("overlay rows at %dx%d = %d", size[0], size[1], len(lines))
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w > size[0] {
				t.Errorf("overlay line %d width = %d at terminal width %d", i, w, size[0])
			}
		}
	}
}

func TestPaletteAndHintsShareViewApplicability(t *testing.T) {
	m := New(Config{})
	m.cur = &entry{url: "file:///tmp/readme.md", res: &reader.Result{DocType: docs.Markdown}}
	m.palette = &commandPalette{mode: modeReading}
	ids := map[string]bool{}
	for _, row := range m.paletteRows("") {
		ids[row.command.ID] = true
	}
	for _, id := range []string{"org.protocol", "source.definition", "source.references", "diff.next-file", "pr.next-commit"} {
		if ids[id] {
			t.Errorf("inapplicable palette row %s is visible", id)
		}
	}
	m, _ = press(m, "g")
	for _, key := range []string{"  c ", "  d ", "  r "} {
		if strings.Contains(m.status, key) {
			t.Errorf("inapplicable key hint %q in %q", key, m.status)
		}
	}
	for _, key := range []string{"  g go to top", "  h go to home page"} {
		if !strings.Contains(m.status, key) {
			t.Errorf("applicable key hint %q missing from %q", key, m.status)
		}
	}
	m, _ = press(m, "esc")
	m, _ = pressSeq(m, ",", "g")
	for _, key := range []string{"  l show local file history", "  d show local changes"} {
		if !strings.Contains(m.status, key) {
			t.Errorf("applicable key hint %q missing from %q", key, m.status)
		}
	}
}

func TestCommandPaletteRunsCommandAndOpensByBindings(t *testing.T) {
	m := New(Config{MaxWidth: 100})
	m.readingWidth = 80
	mm, cmd := m.runPaletteCommand(modeReading, "view.width-more")
	m = mm.(Model)
	if m.readingWidth != 84 {
		t.Fatalf("palette width command set width %d, cmd=%v", m.readingWidth, cmd != nil)
	}
	m, _ = press(New(Config{MaxWidth: 100}), ":")
	m.readingWidth = 80
	for _, r := range "widen" {
		m, _ = press(m, string(r))
	}
	m, cmd = press(m, "enter")
	if m.palette != nil || m.inputKind != inputNone || m.readingWidth != 84 {
		t.Fatalf("palette command did not run: width=%d palette=%v kind=%v cmd=%v", m.readingWidth, m.palette, m.inputKind, cmd != nil)
	}
	m, _ = press(New(Config{}), ",")
	m, cmd = press(m, ",")
	if cmd == nil || m.palette == nil || m.inputKind != inputPalette {
		t.Fatalf(",, did not open palette: palette=%v kind=%v", m.palette, m.inputKind)
	}
	m = New(Config{})
	mm, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = mm.(Model)
	if m.palette == nil || !m.palette.full {
		t.Fatal("ctrl+k did not open the full palette")
	}
}

func TestFullPaletteIncludesPageAndReadLaterRows(t *testing.T) {
	m := New(Config{Private: true})
	m.cur = &entry{url: "https://page.example/", res: &reader.Result{Doc: &render.Doc{Plain: []string{"Page heading"}, Headings: []render.Heading{{Text: "Page heading", Line: 0, ID: "heading"}}, Links: []render.Link{{URL: "https://target.example/", Text: "Target link", Line: 0}}}}}
	m.palette = &commandPalette{mode: modeReading, full: true, later: []tour.Item{{URL: "https://later.example/", Title: "Read later item"}}}
	rows := m.allPaletteRows("")
	want := map[string]bool{"heading": false}
	for _, row := range rows {
		if _, ok := want[row.kind]; ok {
			want[row.kind] = true
		}
	}
	for kind, found := range want {
		if !found {
			t.Errorf("missing %s row: %#v", kind, rows)
		}
	}
	rows = m.allPaletteRows("target")
	foundLink := false
	for _, row := range rows {
		if row.kind == "link" {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("missing link result: %#v", rows)
	}
	rows = m.allPaletteRows("read")
	foundLater := false
	for _, row := range rows {
		if row.kind == "later" {
			foundLater = true
		}
	}
	if !foundLater {
		t.Fatalf("missing read-later result: %#v", rows)
	}
}

func TestRecentPaletteCommandsAreBoundedAndPrivateDoesNotRead(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for id := range currentUIKeymap().commands {
		writeRecentCommand(id)
	}
	path := recentCommandFile()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("recent mode = %o", info.Mode().Perm())
	}
	m := New(Config{History: history.New(t.TempDir()+"/history.tsv", false)})
	m, _ = press(m, ":")
	if got := m.palette.recent; len(got) != recentCommandLimit {
		t.Fatalf("recent count = %d", len(got))
	}
	private := New(Config{Private: true, History: history.New(t.TempDir()+"/history.tsv", true)})
	private, _ = press(private, ":")
	if len(private.palette.recent) != 0 {
		t.Fatalf("private read recents: %v", private.palette.recent)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("private palette altered recent file: %v", err)
	}
}

func TestPaletteChoiceStepsAndCtrlKEditingPrecedence(t *testing.T) {
	m := New(Config{Private: true})
	m.cur = &entry{url: "https://page.example/", res: &reader.Result{Doc: &render.Doc{Links: []render.Link{{URL: "https://target.example/", Text: "Target"}}}}}
	m, _ = press(m, ":")
	for _, r := range "follow" {
		m, _ = press(m, string(r))
	}
	rows := m.currentPaletteRows()
	for i, row := range rows {
		if row.command.ID == "link.follow" {
			m.palette.cursor = i
			break
		}
	}
	m, _ = press(m, "enter")
	if m.palette == nil || m.palette.step != "Choose a link" || m.inputKind != inputPalette {
		t.Fatalf("choice step = %+v, input=%v", m.palette, m.inputKind)
	}
	m, _ = press(m, "esc")
	if m.palette == nil || m.palette.step != "" {
		t.Fatal("esc did not return to palette")
	}

	field := New(Config{Private: true})
	field.startInput(inputOpen, "open: ", "")
	field.input.SetValue("abc")
	field.input.SetCursor(1)
	mm, _ := field.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	field = mm.(Model)
	if field.input.Value() != "a" {
		t.Fatalf("ctrl+k in text field left %q", field.input.Value())
	}

	km, err := ConfiguredKeymap(nil, map[string]map[string]string{"normal": {"ctrl+k": "nav.open"}})
	if err != nil {
		t.Fatal(err)
	}
	custom := New(Config{Keymap: km, Private: true})
	mm, _ = custom.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	custom = mm.(Model)
	if custom.inputKind != inputOpen {
		t.Fatalf("user ctrl+k binding lost: input=%v", custom.inputKind)
	}
}

func TestPaletteMouseRunsRowsAndClosesOutside(t *testing.T) {
	m := New(Config{MaxWidth: 100, Private: true})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = mm.(Model)
	m.readingWidth = 80
	m, _ = press(m, ":")
	m.input.SetValue("widen")
	rows := m.currentPaletteRows()
	if len(rows) == 0 || rows[0].command.ID != "view.width-more" {
		t.Fatalf("rows = %#v", rows)
	}
	layout := m.palette.layout(rows, m.input.View(), m.width, m.height, m.vp.Height(), 1)
	y := 1 + layout.top + 1 + layout.rowLines[0]
	mm, _ = m.Update(tea.MouseClickMsg{X: layout.left + 2, Y: y, Button: tea.MouseLeft})
	m = mm.(Model)
	if m.palette != nil || m.readingWidth != 84 {
		t.Fatalf("mouse selection: palette=%v width=%d", m.palette, m.readingWidth)
	}

	m = New(Config{Private: true})
	mm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = mm.(Model)
	m, _ = press(m, ":")
	mm, _ = m.Update(tea.MouseClickMsg{X: 0, Y: 23, Button: tea.MouseLeft})
	m = mm.(Model)
	if m.palette != nil || m.inputKind != inputNone {
		t.Fatal("outside click did not close palette")
	}
}

func TestPaletteCtrlKKeepsEditingAndMouseUsesChoiceStep(t *testing.T) {
	for _, kind := range []inputKind{inputOpen, inputFind} {
		m := New(Config{Private: true})
		m.startInput(kind, "prompt: ", "abc")
		m.input.SetCursor(1)
		mm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		m = mm.(Model)
		if got := m.input.Value(); got != "a" {
			t.Errorf("ctrl+k in input %v left %q", kind, got)
		}
	}
	m, fb := formModel(t, "text")
	m = run(m, m.openControl(fb.fields[0].Selector))
	m.form.text.SetValue("abc")
	m.form.text.SetCursor(1)
	mm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = mm.(Model)
	if m.form.text.Value() != "a" {
		t.Fatalf("ctrl+k in page form left %q", m.form.text.Value())
	}
	_ = fb

	m = New(Config{Private: true})
	mm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = mm.(Model)
	m.cur = &entry{url: "https://page.example/", res: &reader.Result{Doc: &render.Doc{Links: []render.Link{{URL: "https://target.example/", Text: "Target link", Line: 0}}}}}
	m, _ = press(m, ":")
	m.input.SetValue("follow")
	rows := m.currentPaletteRows()
	for i, row := range rows {
		if row.command.ID == "link.follow" {
			m.palette.cursor = i
			break
		}
	}
	layout := m.palette.layout(rows, m.input.View(), m.width, m.height, m.vp.Height(), 1)
	y := 1 + layout.top + 1 + layout.rowLines[m.palette.cursor]
	mm, _ = m.Update(tea.MouseClickMsg{X: layout.left + 2, Y: y, Button: tea.MouseLeft})
	m = mm.(Model)
	if m.palette == nil || m.palette.step != "Choose a link" {
		t.Fatal("mouse click skipped the choice step")
	}
}

func TestPaletteLayoutGroupsAndKeyColumns(t *testing.T) {
	p := &commandPalette{mode: modeReading, full: true}
	rows := []paletteRow{
		{kind: "recent", label: "Recently used", keys: []string{"ctrl+r", "r", "extra"}},
		{kind: "tab", label: "A very long Japanese title 背景ページ \x1b]0;bad\a that is clipped before keys", keys: []string{"alt+1", "alt+2", "alt+3"}},
		{kind: "heading", label: "relevant heading"},
	}
	layout := p.layout(rows, ": re", 80, 24, 22, 1)
	plain := ansi.Strip(strings.Join(layout.lines, "\n"))
	for _, want := range []string{"Search", ": re", "Recent", "Tabs", "Headings", "ctrl+r, r"} {
		if !strings.Contains(plain, want) {
			t.Errorf("palette lines lack %q: %s", want, plain)
		}
	}
	if strings.Contains(plain, "[tab]") || strings.Contains(plain, "filter:") || strings.Contains(plain, "extra") {
		t.Fatalf("old prefix/filter/third key shown: %s", plain)
	}
	for _, line := range layout.lines {
		line = ansi.Strip(line)
		if strings.ContainsRune(line, '\x1b') || strings.ContainsRune(line, '\a') {
			t.Fatalf("untrusted title control character survived: %q", line)
		}
	}
	if layout.height > 14 || layout.top > 5 {
		t.Fatalf("palette too large or not near top third: %+v", layout)
	}
	ordered := []paletteRow{{kind: "command", label: "zulu"}, {kind: "command", label: "Alpha"}}
	sortPaletteRows(ordered, "")
	if ordered[0].label != "Alpha" {
		t.Fatalf("case-insensitive order = %q, %q", ordered[0].label, ordered[1].label)
	}

	m := New(Config{Private: true})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = mm.(Model)
	m, _ = press(m, ":")
	view := ansi.Strip(m.View().Content)
	if strings.Contains(view, "filter:") || strings.Count(view, ": ") != 1 {
		t.Fatalf("palette does not show one input line in the box: %q", view)
	}
	mm, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = mm.(Model)
	if m.palette == nil || len(strings.Split(m.View().Content, "\n")) != 40 {
		t.Fatal("palette did not survive terminal resize")
	}
}

func TestEscapeClearsSequenceAndKeepsCancelBehavior(t *testing.T) {
	m := New(Config{})
	m.pendingSeq = []string{"g"}
	m.loading = true
	m.loadingTo = "https://example.test/"
	m, _ = press(m, "esc")
	if len(m.pendingSeq) != 0 || m.loading || m.status != "cancelled" {
		t.Fatalf("esc state: pending=%v loading=%v status=%q", m.pendingSeq, m.loading, m.status)
	}
}

func TestConfiguredKeyDispatchHelpAndPalette(t *testing.T) {
	defaultModel, _ := press(visualModel("one", "two"), "o")
	m := visualModel("one", "two")
	var err error
	m.cfg.Keymap, err = ConfiguredKeymap(new(";"), map[string]map[string]string{
		"normal": {"o": "none", "<leader>x": "nav.open", "v": "none", "z": "none"},
		"visual": {"j": "none", "m": "visual.move-down"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "o")
	m, _ = press(m, "v")
	if m.inputKind != inputNone || m.visual.active {
		t.Fatal("unbound reading key ran")
	}
	m, _ = press(m, ";")
	if !strings.Contains(m.status, "x open URL") {
		t.Fatalf("leader hint = %q", m.status)
	}
	m, _ = press(m, "x")
	if m.inputKind != defaultModel.inputKind || m.input.Prompt != defaultModel.input.Prompt {
		t.Fatalf("new binding opened %v %q, default opened %v %q",
			m.inputKind, m.input.Prompt, defaultModel.inputKind, defaultModel.input.Prompt)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, ",")
	m, _ = press(m, ",")
	if m.palette != nil {
		t.Fatal("old leader still opened palette")
	}
	m, _ = press(m, ";")
	m, _ = press(m, ";")
	if m.palette == nil {
		t.Fatal("new leader did not open palette")
	}
	rows := m.paletteRows("nav.open")
	if len(rows) == 0 || rows[0].command.ID != "nav.open" || strings.Join(rows[0].keys, ", ") != "; x" {
		t.Fatalf("palette rows = %#v", rows)
	}
	rows = m.paletteRows("tab.next")
	if len(rows) == 0 || rows[0].command.ID != "tab.next" || len(rows[0].keys) != 0 {
		t.Fatalf("unbound command rows = %#v", rows)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "?")
	help := m.runtimeHelp()
	if !m.showHelp || !strings.Contains(help, "; x  open URL") || !strings.Contains(help, "[visual] down, [visual] m") ||
		strings.Contains(help, "[visual] j") || strings.Contains(help, "[tab.next]") {
		t.Fatalf("help did not reflect configured bindings:\n%s", help)
	}

	m, _ = press(m, "?")
	m.startVisual(false)
	m, _ = press(m, "j")
	if m.visual.cursor.line != 0 {
		t.Fatal("unbound visual motion ran")
	}
	m, _ = press(m, "m")
	if m.visual.cursor.line != 1 {
		t.Fatal("rebound visual motion did not run")
	}
}
