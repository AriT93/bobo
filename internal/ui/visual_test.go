package ui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/render"
	"github.com/charmbracelet/x/ansi"
)

func visualModel(lines ...string) Model {
	m := New(Config{Images: ImagesOff})
	m.width, m.height = 80, 24
	m.layout()
	m.cur = &entry{url: "https://example.org/", res: &reader.Result{Title: "Title", Doc: &render.Doc{Plain: lines, Lines: lines}}}
	m.refresh()
	return m
}
func keys(m Model, ks ...string) Model {
	for _, k := range ks {
		if strings.HasPrefix(k, "ctrl+") {
			mm, _ := m.Update(tea.KeyPressMsg{Code: rune(k[len(k)-1]), Mod: tea.ModCtrl})
			m = mm.(Model)
		} else {
			m, _ = press(m, k)
		}
	}
	return m
}
func TestVisualMotions(t *testing.T) {
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"v", "v", "l", "j"}, "abc\nde"},
		{[]string{"V", "j"}, "abc\ndef"},
		{[]string{"v", "v", "G", "0"}, "abc\nd"},
		{[]string{"v", "v", "j", "l", "g", "g"}, "a"},
		{[]string{"v", "v", "$"}, "abc"},
	} {
		m := keys(visualModel("abc", "def"), tc.keys...)
		if got := m.selectionText(); got != tc.want {
			t.Errorf("%v: %q want %q", tc.keys, got, tc.want)
		}
	}
	for _, tc := range []struct {
		k    string
		want string
	}{{"w", "one t"}, {"e", "one"}} {
		m := keys(visualModel("one two"), "v", "v", tc.k)
		if got := m.selectionText(); got != tc.want {
			t.Errorf("%s: %q", tc.k, got)
		}
	}
	m := keys(visualModel("one two"), "v", "$", "b")
	if m.visual.cursor.col != 4 {
		t.Fatal(m.visual.cursor)
	}
	m = keys(m, "esc")
	if m.visual.active {
		t.Fatal("still visual")
	}
}
func TestVisualClipboard(t *testing.T) {
	t.Setenv("TMUX", "")
	for _, tc := range []struct{ k, want string }{
		{"y", "hello\nworld"},
		{"Y", "#+begin_quote\nhello\nworld\n#+end_quote\n[[https://example.org/][Title]]"},
		{"M", "> hello\n> world\n\n[Title](https://example.org/)"},
	} {
		m := visualModel("hello[1]", "world")
		m.cur.res.Links = []render.Link{{N: 1}}
		m = keys(m, "V", "j")
		m, cmd := press(m, tc.k)
		if cmd == nil || !reflect.DeepEqual(cmd(), tea.SetClipboard(tc.want)()) {
			t.Fatalf("%s clipboard mismatch", tc.k)
		}
		if m.visual.active || !strings.Contains(m.status, "characters") {
			t.Fatal(m.status)
		}
	}
	m := visualModel("hello[1]")
	m.cur.res.Links = []render.Link{{N: 1}}
	m.cfg.YankMarkers = true
	m = keys(m, "V")
	if m.selectionText() != "hello[1]" {
		t.Fatal(m.selectionText())
	}
	t.Setenv("TMUX", "test")
	m.cfg.TmuxClipboard = func() (string, error) { return "external", nil }
	m, _ = press(m, "y")
	if !strings.Contains(m.status, fixText) {
		t.Fatal(m.status)
	}
}
func TestVisualStyledCJK(t *testing.T) {
	m := keys(visualModel("a中文z"), "v", "l", "l")
	styled := "\x1b[1ma中文z\x1b[0m"
	got := m.visualLine(0, styled)
	if ansi.Strip(got) != "a中文z" || ansi.StringWidth(got) != 6 {
		t.Fatalf("width/text changed: %q", got)
	}
	if !strings.Contains(got, "\x1b[") {
		t.Fatal("no highlight")
	}
}
func TestVisualFind(t *testing.T) {
	m := keys(visualModel("abc", "target"), "v", "v", "/")
	mm, _ := m.Update(tea.PasteMsg{Content: "target"})
	m = keys(mm.(Model), "enter")
	if m.selectionText() != "abc\nt" {
		t.Fatal(m.selectionText())
	}
}

func TestVisualViewportAndReverse(t *testing.T) {
	m := visualModel("a", "b", "c", "d", "e", "f")
	m.vp.SetHeight(3)
	m = keys(m, "v", "ctrl+d", "ctrl+d", "ctrl+d", "ctrl+d")
	if m.visual.cursor.line != 4 || m.vp.YOffset() == 0 {
		t.Fatal("cursor did not scroll into view")
	}
	m = keys(m, "ctrl+u")
	if m.visual.cursor.line != 3 {
		t.Fatal(m.visual.cursor)
	}
	m = keys(m, "esc")
	m.vp.SetYOffset(4)
	m = keys(m, "v", "v", "k", "0")
	if m.selectionText() != "b\nc" {
		t.Fatal(m.selectionText())
	}
}

// v alone is a cursor: moving and finding select nothing until v or V
// anchors a selection at the cursor. esc drops a selection, then exits.
func TestVisualCursorMode(t *testing.T) {
	m := keys(visualModel("abc", "def", "target here"), "v", "/")
	mm, _ := m.Update(tea.PasteMsg{Content: "here"})
	m = keys(mm.(Model), "enter")
	if m.hasSelection() || m.visual.cursor != (textPoint{2, 7}) {
		t.Fatalf("cursor mode selected or missed the match: %v %+v", m.hasSelection(), m.visual.cursor)
	}
	if got := m.visualLine(0, "abc"); got != "abc" {
		t.Errorf("a line away from the cursor is styled: %q", got)
	}
	if got := ansi.Strip(m.visualLine(2, "target here")); got != "target here" {
		t.Errorf("cursor line text changed: %q", got)
	}
	m, cmd := press(m, "y")
	if cmd != nil || !m.statusErr || !strings.Contains(m.status, "nothing selected") {
		t.Fatalf("y without a selection: %q", m.status)
	}
	m = keys(m, "v", "e")
	if got := m.selectionText(); got != "here" {
		t.Fatalf("selection from the cursor = %q", got)
	}
	m = keys(m, "V")
	if got := m.selectionText(); got != "target here" || !m.visual.linewise {
		t.Fatalf("V should switch to lines: %q", got)
	}
	m = keys(m, "esc")
	if !m.visual.active || m.hasSelection() || m.visual.cursor != (textPoint{2, 10}) {
		t.Fatalf("esc should keep the cursor: %+v", m.visual)
	}
	m = keys(m, "esc")
	if m.visual.active {
		t.Fatal("second esc did not exit")
	}
	if m = keys(m, "V"); !m.hasSelection() || m.selectionText() != "abc" {
		t.Fatalf("V from reading selects the top line: %q", m.selectionText())
	}
}
