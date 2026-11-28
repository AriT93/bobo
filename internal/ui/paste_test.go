package ui

import (
	tea "charm.land/bubbletea/v2"
	"testing"
)

func TestPastePrompts(t *testing.T) {
	for _, kind := range []inputKind{inputOpen, inputFind, inputFollow, inputAuthUser, inputAuthPass} {
		m := New(Config{Images: ImagesOff})
		m.startInput(kind, "", "ab")
		m.input.SetCursor(1)
		mm, _ := m.Update(tea.PasteMsg{Content: "one\r\ntwo\nthree\rfour"})
		if got := mm.(Model).input.Value(); got != "aone two three fourb" {
			t.Errorf("prompt %d: %q", kind, got)
		}
	}
	for _, typ := range []string{"text", "password", "textarea"} {
		m, fb := formModel(t, typ)
		m = run(m, m.openControl(fb.fields[0].Selector))
		m.form.text.SetValue("")
		m.form.area.SetValue("")
		mm, _ := m.Update(tea.PasteMsg{Content: "one\ntwo"})
		m = mm.(Model)
		got, want := m.form.text.Value(), "one two"
		if typ == "textarea" {
			got, want = m.form.area.Value(), "one\ntwo"
		}
		if got != want {
			t.Errorf("%s: %q want %q", typ, got, want)
		}
	}
}
func TestPasteNavigation(t *testing.T) {
	m := newNavModel(t)
	for _, s := range []string{"words to search", "https://example.org/ extra", "javascript:alert(1)"} {
		mm, cmd := m.Update(tea.PasteMsg{Content: s})
		if cmd != nil || mm.(Model).loading {
			t.Fatalf("loaded %q", s)
		}
	}
	mm, cmd := m.Update(tea.PasteMsg{Content: " https://example.org/\n"})
	if cmd == nil || mm.(Model).status != "opened pasted URL: https://example.org/" {
		t.Fatal("URL not opened")
	}
	mm, _ = mm.Update(cmd())
	if mm.(Model).cur.url != "https://example.org/" {
		t.Fatal("wrong URL")
	}
}
