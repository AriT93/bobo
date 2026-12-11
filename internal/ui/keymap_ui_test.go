package ui

import (
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/keymap"
	"git.turetzky.org/ari/bobo/internal/reader"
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

func TestPaletteRankTiers(t *testing.T) {
	commands := []keymap.Command{
		{ID: "view.center", Desc: "toggle centered text", Group: "View"},
		{ID: "nav.open-current", Desc: "open with current URL", Group: "Navigation"},
		{ID: "tab.new", Desc: "open a new tab", Group: "Tabs"},
		{ID: "org.export", Desc: "export view as Org", Group: "Org"},
	}
	wants := []struct {
		query, id string
		rank      int
	}{
		{"center", "view.center", 1}, {"center", "nav.open-current", 3},
		{"ce", "view.center", 1}, {"ce", "nav.open-current", 3},
		{"tab", "tab.new", 1}, {"org", "org.export", 0},
	}
	for _, tc := range wants {
		t.Run(tc.query+"/"+tc.id, func(t *testing.T) {
			var c keymap.Command
			for _, candidate := range commands {
				if candidate.ID == tc.id {
					c = candidate
					break
				}
			}
			if got := paletteRank(c, tc.query); got != tc.rank {
				t.Fatalf("rank=%d want %d", got, tc.rank)
			}
		})
	}
}

func TestPaletteCenterOrdering(t *testing.T) {
	m := New(Config{})
	m.palette = &commandPalette{mode: modeReading}
	rows := m.paletteRows("center")
	index := func(id string) int {
		for i, row := range rows {
			if row.command.ID == id {
				return i
			}
		}
		return -1
	}
	center, current := index("view.center"), index("nav.open-current")
	if center < 0 || current < 0 || center >= current {
		t.Fatalf("center row %d, open-current row %d", center, current)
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
	for _, key := range []string{"  g go to top", "  h go to home page", "  l show local file history"} {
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
