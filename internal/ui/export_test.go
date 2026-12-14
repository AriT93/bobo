package ui

import (
	"os"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

func TestExportKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOBO_EXPORT_DIR", dir)
	t.Setenv("BOBO_ORG_FILETAGS", "research")
	t.Setenv("BOBO_ORG_SETUPFILE", "pdf-export-template.setup")
	m := New(Config{})
	empty, cmd := updateSeq(m, ",", "o", "e")
	if cmd != nil || !empty.(Model).statusErr {
		t.Fatal("expected no-page status")
	}
	parsed, err := reader.Parse(`<p>Saved body</p>`, "https://example.org", "Title")
	if err != nil {
		t.Fatal(err)
	}
	m.cur = &entry{url: "https://example.org", parsed: parsed, mode: reader.Page}
	_, cmd = updateSeq(m, ",", "o", "e")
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
	if !strings.HasPrefix(string(data), ":PROPERTIES:\n:ID: ") || !strings.Contains(string(data), "#+filetags: :research:\n#+SETUPFILE: pdf-export-template.setup\n") {
		t.Fatalf("TUI export ignored BOBO_ORG_* env: %s", data)
	}
	updated, _ := m.Update(msg)
	if updated.(Model).statusErr || !strings.Contains(updated.(Model).status, msg.path) {
		t.Fatal("missing saved-path status")
	}
}
