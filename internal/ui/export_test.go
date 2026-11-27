package ui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/reader"
)

func TestExportKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOBO_EXPORT_DIR", dir)
	m := New(Config{})
	key := tea.KeyPressMsg{Code: 'E', Text: "E"}
	empty, cmd := m.Update(key)
	if cmd != nil || !empty.(Model).statusErr {
		t.Fatal("expected no-page status")
	}
	parsed, err := reader.Parse(`<p>Saved body</p>`, "https://example.org", "Title")
	if err != nil {
		t.Fatal(err)
	}
	m.cur = &entry{url: "https://example.org", parsed: parsed, mode: reader.Page}
	_, cmd = m.Update(key)
	if cmd == nil {
		t.Fatal("missing export command")
	}
	msg := cmd().(exportedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	data, err := os.ReadFile(msg.path)
	if err != nil || !strings.Contains(string(data), "Saved body") {
		t.Fatalf("%s: %v", data, err)
	}
	updated, _ := m.Update(msg)
	if updated.(Model).statusErr || !strings.Contains(updated.(Model).status, msg.path) {
		t.Fatal("missing saved-path status")
	}
}
