package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestBotCheckPageSetsHint(t *testing.T) {
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: mustEntry(t, "https://www.google.com/sorry", "<html><body><p>Our systems have detected unusual traffic from your network.</p></body></html>")})
	got := mm.(Model)
	if !got.statusErr || !strings.Contains(got.status, "-search") || strings.Contains(got.status, "loaded in") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
}

func TestNormalPageKeepsLoadedStatus(t *testing.T) {
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: mustEntry(t, "https://ex.test/", "<html><body><p>A plain article about Go generics.</p></body></html>")})
	got := mm.(Model)
	if got.statusErr || !strings.HasPrefix(got.status, "loaded in") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
}
