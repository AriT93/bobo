package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

func sourceModel(t *testing.T, raw string) Model {
	t.Helper()
	m := New(Config{MaxWidth: 80})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	parsed, err := reader.Parse(raw, "https://example.org/a", "A Title")
	if err != nil {
		t.Fatal(err)
	}
	m.show(&entry{url: "https://example.org/a", parsed: parsed, mode: reader.Page}, 0)
	return m
}

func TestSourceViewToggleAndSearch(t *testing.T) {
	m := sourceModel(t, "<body><p class=\"lede\">Hello <a href=\"/x\">link</a></p><div id=\"evil\">a\x1b]52;c;cHduZWQ=\x07b\x1b[2Jc</div></body>")
	if len(m.cur.res.Links) != 1 {
		t.Fatal("rendered view should have a link")
	}
	m, _ = press(m, `\`)
	if !m.cur.source || len(m.cur.res.Links) != 0 {
		t.Fatal("source view not shown")
	}
	view := m.View().Content
	if !strings.Contains(view, `<p class="lede">`) || !strings.Contains(view, "source (DOM)") {
		t.Fatalf("source view missing markup or title:\n%s", view)
	}
	for _, l := range m.cur.res.Lines {
		if strings.ContainsFunc(l, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r < 0xa0) }) {
			t.Fatalf("control character reached the source view: %q", l)
		}
	}
	m, _ = press(m, "/")
	m = typeText(m, `id="evil"`)
	m, _ = press(m, "enter")
	if m.matchLine < 0 || !strings.Contains(m.cur.res.Plain[m.matchLine], `id="evil"`) {
		t.Fatalf("search in source view: line %d, status %q", m.matchLine, m.status)
	}
	m, _ = press(m, `\`)
	if m.cur.source || len(m.cur.res.Links) != 1 || strings.Contains(m.View().Content, "<p") {
		t.Fatal(`\ did not return to the rendered view`)
	}
}

func TestSaveSourceKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOBO_EXPORT_DIR", dir)
	m := New(Config{})
	if _, cmd := pressSeq(m, ",", "p", "s"); cmd != nil {
		t.Fatal("S without a page should not prompt")
	}
	m = sourceModel(t, `<body><p>Saved <b>DOM</b></p></body>`)
	m, _ = pressSeq(m, ",", "p", "s")
	want := filepath.Join(dir, "a-title.html")
	if m.inputKind != inputSaveSource || m.input.Value() != want {
		t.Fatalf("prompt %v %q, want %q", m.inputKind, m.input.Value(), want)
	}
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("no save command")
	}
	msg := cmd().(sourceSavedMsg)
	if msg.err != nil || msg.path != want {
		t.Fatalf("%+v", msg)
	}
	fi, err := os.Stat(want)
	if err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("mode %v %v", fi, err)
	}
	if b, _ := os.ReadFile(want); !strings.Contains(string(b), "<p>Saved <b>DOM</b></p>") {
		t.Fatalf("saved %q", b)
	}
	mm, _ := m.Update(msg)
	if s := mm.(Model).status; !strings.Contains(s, want) {
		t.Fatalf("status %q", s)
	}

	// esc cancels without writing.
	other := filepath.Join(dir, "other.html")
	m, _ = pressSeq(m, ",", "p", "s")
	m.input.SetValue(other)
	m, _ = press(m, "esc")
	if _, err := os.Stat(other); err == nil || m.pendingSource != "" {
		t.Fatal("esc should not save")
	}
}
