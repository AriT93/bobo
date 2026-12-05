package ui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/reader"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// plainView is the current document as unstyled text with its title.
func plainView(m Model) string {
	if m.cur == nil || m.cur.res == nil {
		return ""
	}
	return m.cur.res.Title + "\n" + strings.Join(m.cur.res.Plain, "\n")
}

func fileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// Local Org notes load without any browser, r toggles formatted and
// source views, and a file: link opens the linked note in bobo.
func TestOrgNoteToggleAndFollow(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.org"), "#+title: Note A\n\n* Heading\nSee [[file:b.org][note b]].\n")
	writeFile(t, filepath.Join(dir, "b.org"), "#+title: Note B\n\nBody of b.\n")

	m := New(Config{Mode: reader.Page}) // no Loader and no StartLoader
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), fileURL(filepath.Join(dir, "a.org")))
	if m.cur == nil || m.statusErr {
		t.Fatalf("load failed: %q", m.status)
	}
	view := plainView(m)
	if m.cur.res.Mode != reader.Reader || !strings.Contains(view, "Note A") || !strings.Contains(view, "Heading\n──") || strings.Contains(view, "#+title") {
		t.Fatalf("want formatted view despite -page, got mode %v:\n%s", m.cur.res.Mode, view)
	}

	m, _ = press(m, "r")
	if view := plainView(m); !strings.Contains(view, "#+title: Note A") || !strings.Contains(view, "[[file:b.org][note b]]") || m.status != "source view" {
		t.Fatalf("r should show the source, status %q:\n%s", m.status, view)
	}
	if m.mode != reader.Page {
		t.Fatalf("source toggle changed the page-view preference to %v", m.mode)
	}
	m, _ = press(m, "r")
	if strings.Contains(plainView(m), "#+title") || m.status != "formatted view" {
		t.Fatalf("second r should restore the formatted view, status %q", m.status)
	}

	mm, _ = m.Update(key("]"))
	mm, cmd := mm.Update(key("enter"))
	if cmd == nil {
		t.Fatal("enter on the link started no load")
	}
	mm, _ = mm.Update(cmd())
	m = mm.(Model)
	if m.cur == nil || !strings.HasSuffix(m.cur.url, "/b.org") || !strings.Contains(plainView(m), "Body of b.") {
		t.Fatalf("follow did not open b.org: url %v status %q", m.cur.url, m.status)
	}
}

func TestMissingLocalNoteFails(t *testing.T) {
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), fileURL(filepath.Join(t.TempDir(), "gone.md")))
	if !m.statusErr || !strings.Contains(m.status, "gone.md") {
		t.Fatalf("status %q", m.status)
	}
}
