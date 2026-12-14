package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

// copyModel returns a loaded model whose page has no links, with the tmux
// query replaced by query. calls counts how often the query runs.
func copyModel(t *testing.T, query func() (string, error), calls *int) Model {
	t.Helper()
	m := New(Config{TmuxClipboard: func() (string, error) {
		*calls++
		return query()
	}})
	var mm tea.Model = m
	mm, _ = mm.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	parsed, err := reader.Parse(`<p>Body</p>`, "https://example.org/", "Title")
	if err != nil {
		t.Fatal(err)
	}
	m.cur = &entry{url: "https://example.org/", parsed: parsed, mode: reader.Page}
	return m
}

const fixText = "set -g set-clipboard on in tmux.conf"

func TestCopyStatusTmuxOn(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	calls := 0
	m, cmd := press(copyModel(t, func() (string, error) { return "on\n", nil }, &calls), "y")
	if cmd == nil {
		t.Fatal("missing clipboard command")
	}
	if m.status != "copied https://example.org/" || m.statusErr {
		t.Errorf("status %q err=%v, want plain copy status", m.status, m.statusErr)
	}
	m, _ = press(m, "y")
	if calls != 1 {
		t.Errorf("query ran %d times, want 1", calls)
	}
}

func TestCopyStatusTmuxExternal(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	calls := 0
	m, cmd := press(copyModel(t, func() (string, error) { return "external", nil }, &calls), "y")
	if cmd == nil {
		t.Fatal("missing clipboard command")
	}
	if !strings.Contains(m.status, "tmux set-clipboard is external") || !strings.Contains(m.status, fixText) ||
		!strings.Contains(m.status, "copied https://example.org/") || !m.statusErr {
		t.Errorf("status %q err=%v", m.status, m.statusErr)
	}
	// The check is cached: a second copy does not query tmux again.
	m, _ = press(m, "y")
	if calls != 1 {
		t.Errorf("query ran %d times, want 1", calls)
	}
}

func TestCopyStatusTmuxQueryError(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	calls := 0
	m, cmd := press(copyModel(t, func() (string, error) { return "", errors.New("exec: tmux: not found") }, &calls), "y")
	if cmd == nil {
		t.Fatal("missing clipboard command")
	}
	if !strings.Contains(m.status, fixText) || !strings.Contains(m.status, "copied https://example.org/") {
		t.Errorf("status %q", m.status)
	}
	if m.statusErr {
		t.Error("query failure should be a soft warning, not an error status")
	}
	if strings.Contains(m.status, "tmux set-clipboard is") {
		t.Errorf("query failure should not report a set-clipboard value: %q", m.status)
	}
}

func TestCopyStatusNoTmuxNoQuery(t *testing.T) {
	t.Setenv("TMUX", "")
	calls := 0
	m, cmd := press(copyModel(t, func() (string, error) { return "external", nil }, &calls), "y")
	if cmd == nil {
		t.Fatal("missing clipboard command")
	}
	if calls != 0 {
		t.Errorf("query ran %d times outside tmux, want 0", calls)
	}
	if m.status != "copied https://example.org/" || m.statusErr {
		t.Errorf("status %q err=%v", m.status, m.statusErr)
	}
}
