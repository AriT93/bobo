package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/history"
	resumestore "git.turetzky.org/bobo/bobo/internal/resume"
)

// longLoader serves a long page at /long and a short one elsewhere.
type longLoader struct{}

func (longLoader) Load(_ context.Context, url string) (*browser.Page, error) {
	if !strings.HasSuffix(url, "/long") {
		return page(url, "<html><head><title>Short</title></head><body><p>short page at "+url+"</p></body></html>"), nil
	}
	var sb strings.Builder
	sb.WriteString("<html><head><title>Long</title></head><body>")
	for i := range 200 {
		fmt.Fprintf(&sb, "<p>paragraph number %d with some words to read</p>", i)
	}
	sb.WriteString("</body></html>")
	return page(url, sb.String()), nil
}

func newHistModel(t *testing.T, store *history.Store, width int) Model {
	t.Helper()
	m := New(Config{Loader: longLoader{}, History: store, BookmarkPath: filepath.Join(t.TempDir(), "bookmarks.json")})
	mm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: width, Height: 30})
	return mm.(Model)
}

func tempStore(t *testing.T) *history.Store {
	return history.New(filepath.Join(t.TempDir(), "bobo", "history.tsv"), false)
}

func TestResumeReadingPosition(t *testing.T) {
	store := tempStore(t)
	m := newHistModel(t, store, 100)
	m = visit(m, "https://a.test/long")
	m.vp.SetYOffset(120)
	top := m.cur.res.Plain[120-m.headerLines()]
	m = visit(m, "https://a.test/other") // leaving saves the position

	// A new session at another width reopens the page at the same text.
	m2 := newHistModel(t, store, 50)
	m2 = visit(m2, "https://a.test/long")
	got := m2.cur.res.Plain[m2.vp.YOffset()-m2.headerLines()]
	if got != top {
		t.Fatalf("resumed at %q, want %q", got, top)
	}
	if !strings.HasPrefix(m2.status, "resumed at ") || !strings.HasSuffix(m2.status, "%") {
		t.Errorf("status = %q", m2.status)
	}
	// g still goes to the top.
	m2, _ = press(m2, "g")
	if m2.vp.YOffset() != 0 {
		t.Errorf("g left offset %d", m2.vp.YOffset())
	}
}

func TestQuitSavesPosition(t *testing.T) {
	store := tempStore(t)
	m := newHistModel(t, store, 100)
	m = visit(m, "https://a.test/long")
	m.vp.SetYOffset(50)
	m, _ = press(m, "q")
	e, ok := store.Last("https://a.test/long")
	if !ok || e.Line != 50-m.headerLines() || e.Anchor == "" || e.Title != "Long" {
		t.Fatalf("saved %+v %v", e, ok)
	}
}

func TestResumeFileTracksNavigationAndIsDeletedOnQuit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resume")
	m := New(Config{Loader: longLoader{}, ResumeID: "0123456789abcdef", ResumeDir: dir})
	m = visit(m, "https://user:pass@example.com/path?token=secret")
	got, err := resumestore.New(dir).Load("0123456789abcdef")
	if err != nil || got != "https://example.com/path" {
		t.Fatalf("saved URL = %q, %v", got, err)
	}
	press(m, "q")
	if _, err := resumestore.New(dir).Load("0123456789abcdef"); err == nil {
		t.Fatal("resume file survived quit")
	}
}

func TestPrivateSessionDoesNotWriteResumeFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resume")
	m := New(Config{Loader: longLoader{}, ResumeID: "0123456789abcdef", ResumeDir: dir, Private: true})
	visit(m, "https://example.com/private")
	if _, err := resumestore.New(dir).Load("0123456789abcdef"); err == nil {
		t.Fatal("private session wrote resume file")
	}
}

func TestBadResumeNoticeShowsOnStartPage(t *testing.T) {
	m := New(Config{ResumeNotice: "resume unavailable: missing file"})
	if m.cur != nil || !strings.Contains(m.status, "resume unavailable") {
		t.Fatalf("start page/status = %#v / %q", m.cur, m.status)
	}
}

func TestNoResumeAtTop(t *testing.T) {
	store := tempStore(t)
	m := newHistModel(t, store, 100)
	m = visit(m, "https://a.test/long")
	m = visit(m, "https://a.test/other")
	m = visit(m, "https://a.test/long")
	if m.vp.YOffset() != 0 || strings.Contains(m.status, "resumed") {
		t.Fatalf("resumed a page left at the top: offset %d status %q", m.vp.YOffset(), m.status)
	}
}

func TestJoinStatusOmitsSeparatorForEmptySide(t *testing.T) {
	for _, tc := range []struct{ current, addition, want string }{
		{"", "resumed at 2%", "resumed at 2%"},
		{"cached 14s ago", "resumed at 2%", "cached 14s ago; resumed at 2%"},
		{"loaded", "", "loaded"},
	} {
		if got := joinStatus(tc.current, tc.addition); got != tc.want {
			t.Errorf("joinStatus(%q, %q) = %q, want %q", tc.current, tc.addition, got, tc.want)
		}
	}
}

func TestNilHistoryRecordsNothing(t *testing.T) {
	m := newHistModel(t, nil, 100)
	m = visit(m, "https://a.test/long")
	m.vp.SetYOffset(50)
	m = visit(m, "https://a.test/other")
	m, _ = press(m, "o")
	m = typeText(m, "a.test")
	if len(m.compl.matches) != 0 {
		t.Fatalf("completions without history: %d", len(m.compl.matches))
	}
}

func seeded(t *testing.T) *history.Store {
	store := tempStore(t)
	for i, e := range []history.Entry{
		{URL: "https://go.dev/doc/", Title: "Documentation"},
		{URL: "https://example.com/", Title: "Example Domain"},
		{URL: "https://go.dev/blog/go1.22", Title: "Go 1.22 is released"},
	} {
		e.Time = time.Unix(int64(i+1), 0)
		if err := store.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestOpenCompletionList(t *testing.T) {
	m := newHistModel(t, seeded(t), 100)
	m, _ = press(m, "o")
	if len(m.compl.matches) != 0 {
		t.Fatal("matches before typing")
	}
	m = typeText(m, "go.dev")
	if len(m.compl.matches) != 2 || m.compl.matches[0].Title != "Go 1.22 is released" || m.compl.matches[1].Title != "Documentation" {
		t.Fatalf("matches = %+v", m.compl.matches)
	}
	view := ansi.Strip(m.View().Content)
	lines := strings.Split(view, "\n")
	if len(lines) != 30 {
		t.Fatalf("view has %d lines, want 30", len(lines))
	}
	if !strings.Contains(lines[27], "go.dev") || !strings.Contains(lines[28], "Go 1.22 is released") || !strings.Contains(lines[29], "Documentation") {
		t.Fatalf("list not below the prompt:\n%s", strings.Join(lines[26:], "\n"))
	}
	m = typeText(m, "blog")
	if len(m.compl.matches) != 1 {
		t.Fatalf("narrowed matches = %d", len(m.compl.matches))
	}
	m = typeText(m, "zzz")
	if len(m.compl.matches) != 0 || strings.Contains(m.View().Content, "Go 1.22") {
		t.Fatal("stale list after no match")
	}
}

func TestOpenCompletionSelect(t *testing.T) {
	down := tea.KeyPressMsg{Code: tea.KeyDown}
	up := tea.KeyPressMsg{Code: tea.KeyUp}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	m := newHistModel(t, seeded(t), 100)
	m, _ = press(m, "o")
	m = typeText(m, "go")
	step := func(k tea.KeyPressMsg) {
		mm, _ := m.Update(k)
		m = mm.(Model)
	}
	step(down)
	if m.compl.chosen() != "https://go.dev/blog/go1.22" {
		t.Fatalf("down chose %q", m.compl.chosen())
	}
	step(tab)
	if m.compl.chosen() != "https://go.dev/doc/" {
		t.Fatalf("tab chose %q", m.compl.chosen())
	}
	step(down) // past the end: back to the typed text
	if m.compl.chosen() != "" {
		t.Fatalf("wrapped to %q", m.compl.chosen())
	}
	step(up)
	if m.compl.chosen() != "https://go.dev/doc/" {
		t.Fatalf("up chose %q", m.compl.chosen())
	}
	if m.input.Value() != "go" {
		t.Fatalf("selection changed the typed text: %q", m.input.Value())
	}
	m, cmd := press(m, "enter")
	if cmd == nil || m.loadingTo != "https://go.dev/doc/" {
		t.Fatalf("enter opened %q", m.loadingTo)
	}
	if m.inputKind != inputNone || len(m.compl.matches) != 0 {
		t.Fatal("prompt still open")
	}
}

func TestOpenCompletionEnterTyped(t *testing.T) {
	m := newHistModel(t, seeded(t), 100)
	m, _ = press(m, "o")
	m = typeText(m, "example.com/x")
	m, _ = press(m, "enter")
	if m.loadingTo != "https://example.com/x" {
		t.Fatalf("enter opened %q, want the typed text", m.loadingTo)
	}
}

func TestPrefillKeepsValue(t *testing.T) {
	m := newHistModel(t, seeded(t), 100)
	m = visit(m, "https://go.dev/doc/")
	mm, _ := m.Update(tea.KeyPressMsg{Code: 'O', Text: "O"})
	m = mm.(Model)
	if m.input.Value() != "https://go.dev/doc/" || len(m.compl.matches) != 0 {
		t.Fatalf("O prefill = %q, %d matches", m.input.Value(), len(m.compl.matches))
	}
}

func TestOpenCompletionEmptyPrompt(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyUp}, {Code: tea.KeyDown}, {Code: tea.KeyTab}} {
		m := newHistModel(t, seeded(t), 100)
		m, _ = press(m, "o")
		mm, _ := m.Update(k)
		m = mm.(Model)
		if len(m.compl.matches) == 0 {
			t.Fatalf("%s on an empty prompt lists no history", k)
		}
		if m.compl.chosen() == "" {
			t.Errorf("%s on an empty prompt selects nothing", k)
		}
		if len(m.compl.matches) > maxCompletions {
			t.Errorf("%d matches, want at most %d", len(m.compl.matches), maxCompletions)
		}
	}
}
