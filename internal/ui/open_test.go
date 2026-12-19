package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"git.turetzky.org/bobo/bobo/internal/bookmarks"
	"git.turetzky.org/bobo/bobo/internal/history"
)

func openTestModel(cfg Config) Model {
	cfg.Loader = longLoader{}
	m, _ := New(cfg).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m.(Model)
}

func openTestKey(m Model, key tea.KeyPressMsg) Model {
	next, _ := m.Update(key)
	return next.(Model)
}

func TestOpenFuzzyFrecency(t *testing.T) {
	store := tempStore(t)
	now := time.Now()
	for _, e := range []history.Entry{
		{Time: now.AddDate(0, 0, -4), URL: "https://one.test/", Title: "Go Language"},
		{Time: now.AddDate(0, 0, -3), URL: "https://one.test/", Title: "Go Language"},
		{Time: now.AddDate(0, 0, -2), URL: "https://one.test/", Title: "Go Language"},
		{Time: now.Add(-time.Hour), URL: "https://two.test/", Title: "Go Language"},
		{Time: now, URL: "https://low.test/", Title: "xGyOz LaxN"},
	} {
		if err := store.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	m := openTestModel(Config{History: store})
	m, _ = press(m, "o")
	m = typeText(m, "lan go")
	if len(m.compl.matches) != 3 || m.compl.matches[0].URL != "https://one.test/" || m.compl.matches[1].URL != "https://two.test/" {
		t.Fatalf("ranked matches = %+v", m.compl.matches)
	}
	styled := m.View().Content
	if !strings.Contains(styled, "[hist]") || !strings.Contains(styled, "\x1b[1m") {
		t.Fatalf("source or match styles missing from %q", styled)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "o")
	m = typeText(m, "gage go")
	if len(m.compl.matches) != 2 || m.compl.matches[0].Title != "Go Language" {
		t.Fatalf("gapped title matches = %+v", m.compl.matches)
	}

	// With equal visit counts, the more recent page ranks first.
	rows := []openCandidate{
		{Title: "Guide", URL: "https://one.test/", time: now.Add(-time.Hour), visits: 1},
		{Title: "Guide", URL: "https://two.test/", time: now, visits: 1},
	}
	m.compl.rank(rows, "gde")
	if m.compl.matches[0].URL != rows[1].URL {
		t.Fatalf("recency order = %+v", m.compl.matches)
	}
}

func TestOpenPrivateSources(t *testing.T) {
	store := seeded(t)
	bp := filepath.Join(t.TempDir(), "bookmarks.json")
	if _, err := bookmarks.New(bp, false).Add(bookmarks.Item{URL: "https://saved.test/", Title: "Saved"}); err != nil {
		t.Fatal(err)
	}
	m := openTestModel(Config{History: store, Private: true, BookmarkPath: bp,
		ResumeTabs: []string{"https://active.test/", "https://restored.test/"}})
	m.tabs[1].cur = &entry{url: "https://restored.test/"}
	m, _ = press(m, "o")
	m = openTestKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if len(m.compl.matches) != 1 || m.compl.matches[0].source != "bm" {
		t.Fatalf("private entries = %+v", m.compl.matches)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "o")
	m = typeText(m, "go.dev")
	if len(m.compl.matches) != 0 {
		t.Fatalf("private history matches = %+v", m.compl.matches)
	}
}

func TestOpenTabSource(t *testing.T) {
	m := openTestModel(Config{ResumeTabs: []string{"https://active.test/", "https://other.test/"}})
	m.tabs[1].cur = &entry{url: "https://other.test/"}
	m, _ = press(m, "o")
	m = typeText(m, "oth")
	if len(m.compl.matches) != 1 || m.compl.matches[0].source != "tab" {
		t.Fatalf("tab matches = %+v", m.compl.matches)
	}
}

func makeOpenFile(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenPathCompletion(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	file := filepath.Join(root, "Documents", "ré sumé #1.md")
	makeOpenFile(t, file)
	makeOpenFile(t, filepath.Join(root, ".hidden.md"))
	m := openTestModel(Config{WorkingDir: root})
	m, _ = press(m, "o")
	m = typeText(m, "~/Doc")
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	m = openTestKey(m, tab)
	if m.input.Value() != "~/Documents/" || !strings.Contains(ansi.Strip(m.View().Content), "ré sumé #1.md") {
		t.Fatalf("directory completion = %q, %+v", m.input.Value(), m.compl.matches)
	}
	m = openTestKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = press(m, "enter")
	if m.loadingTo != localFileURL(file) {
		t.Fatalf("Enter opened %q", m.loadingTo)
	}
	m, _ = press(m, "o")
	m = typeText(m, "~/")
	if len(m.compl.matches) != 1 || m.compl.matches[0].name != "Documents" {
		t.Fatalf("visible entries = %+v", m.compl.matches)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "o")
	m = typeText(m, "~/.")
	if len(m.compl.matches) != 1 || m.compl.matches[0].name != ".hidden.md" {
		t.Fatalf("hidden entries = %+v", m.compl.matches)
	}

	makeOpenFile(t, filepath.Join(root, "paper.md"))
	makeOpenFile(t, filepath.Join(root, "papers.org"))
	m, _ = press(m, "esc")
	m, _ = press(m, "o")
	m = typeText(m, "./pa")
	m = openTestKey(m, tab)
	if m.input.Value() != "./paper" {
		t.Fatalf("longest common prefix = %q", m.input.Value())
	}
	m = openTestKey(m, tab)
	first := m.compl.chosen()
	m = openTestKey(m, tab)
	if first == "" || m.compl.chosen() == "" || m.compl.chosen() == first {
		t.Fatalf("Tab did not cycle through the matches")
	}
	m = openTestKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	m = openTestKey(m, tab)
	if m.input.Value() != "./paper.md" {
		t.Fatalf("Tab did not complete the selected row: %q", m.input.Value())
	}
}

func TestOpenListFitsHeight(t *testing.T) {
	m := openTestModel(Config{History: seeded(t)})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 4})
	m = next.(Model)
	m, _ = press(m, "o")
	m = openTestKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := len(strings.Split(m.View().Content, "\n")); got != 4 {
		t.Fatalf("view height = %d, want 4", got)
	}
	m = openTestKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.compl.chosen() != "" {
		t.Fatalf("selected an invisible row: %s", m.compl.chosen())
	}
}
