package ui

import (
	"strings"
	"testing"

	"git.turetzky.org/ari/bobo/internal/keymap"
)

func TestRuntimeHelpUsesCommandRegistry(t *testing.T) {
	for _, want := range []string{"nav.home", "g h", "git.history", "g l", "help.toggle", ", ?", "source.definition", "[visual] g d"} {
		if !strings.Contains(mustRuntimeHelp(t), want) {
			t.Errorf("runtime help is missing %q", want)
		}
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
	if got := []int{
		paletteRank(keymap.Command{ID: "nav.top", Desc: "go to top", Group: "Navigation"}, "nav.top"),
		paletteRank(keymap.Command{ID: "nav.top", Desc: "go to top", Group: "Navigation"}, "nav"),
		paletteRank(keymap.Command{ID: "nav.top", Desc: "go to top", Group: "Navigation"}, "top"),
	}; got[0] != 0 || got[1] != 1 || got[2] != 2 {
		t.Fatalf("exact/prefix/fuzzy ranks = %v", got)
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
