package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/render"
)

func sourceFile(t *testing.T, lines int) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("package main\n")
	for i := 2; i <= lines; i++ {
		fmt.Fprintf(&b, "var v%d = %d\n", i, i)
	}
	path := filepath.Join(t.TempDir(), "main.go")
	writeFile(t, path, b.String())
	return path
}

func codeModel(t *testing.T, target string) Model {
	t.Helper()
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), target)
	if m.cur == nil {
		t.Fatalf("load failed: %q", m.status)
	}
	return m
}

func TestLineFragmentScrollsAndMarks(t *testing.T) {
	m := codeModel(t, fileURL(sourceFile(t, 200))+"#L120-L122")
	if m.statusErr || m.status != "lines 120-122" {
		t.Fatalf("status %q", m.status)
	}
	from, to := m.markedLines()
	if m.cur.res.Plain[from] != "120 │ var v120 = 120" || to != from+2 {
		t.Fatalf("marked %d-%d: %q", from, to, m.cur.res.Plain[from])
	}
	if want := from + m.headerLines() - fragmentContext; m.vp.YOffset() != want {
		t.Errorf("y = %d, want %d", m.vp.YOffset(), want)
	}
	if !strings.Contains(m.vp.View(), "┃") {
		t.Errorf("target gutter not drawn:\n%s", m.vp.View())
	}
}

func TestMissingFragment(t *testing.T) {
	m := codeModel(t, fileURL(sourceFile(t, 10))+"#L500")
	if !m.statusErr || m.status != "no target #L500" || m.vp.YOffset() != 0 {
		t.Fatalf("status %q err %v y %d", m.status, m.statusErr, m.vp.YOffset())
	}
}

// A link to another line of the same file moves without a load and goes
// on the back stack.
func TestSameDocumentJump(t *testing.T) {
	m := codeModel(t, fileURL(sourceFile(t, 200)))
	if cmd := m.openLink(render.Link{URL: m.cur.url + "#L150"}); cmd != nil {
		t.Fatal("same-document link started a load")
	}
	if m.cur.fragment != "L150" || m.vp.YOffset() == 0 || len(m.back) != 1 {
		t.Fatalf("fragment %q y %d back %d", m.cur.fragment, m.vp.YOffset(), len(m.back))
	}
	m.goBack()
	if m.cur.fragment != "" || m.vp.YOffset() != 0 {
		t.Fatalf("back: fragment %q y %d", m.cur.fragment, m.vp.YOffset())
	}
}

func TestNormalizeFileLine(t *testing.T) {
	path := sourceFile(t, 5)
	for in, frag := range map[string]string{
		path + ":3":       "#L3",
		path + ":3:":      "#L3",
		path + ":2-4":     "#L2-L4",
		path + "#L2-L4":   "#L2-L4",
		path + "#section": "#section",
	} {
		if got := Normalize(in); got != fileURL(path)+frag {
			t.Errorf("Normalize(%q) = %q", in, got)
		}
	}
}
