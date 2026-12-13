package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func withTestLeader(t *testing.T, m Model, leader string) Model {
	t.Helper()
	if leader != "," {
		var err error
		m.cfg.Keymap, err = ConfiguredKeymap(&leader, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestLiteralLeaderInPickerFilters(t *testing.T) {
	for _, picker := range []struct {
		name, open, prompt string
		model              func(*testing.T) Model
	}{
		{"follow", "f", "follow: ", followModel},
		{"diff files", "F", "file: ", func(t *testing.T) Model { return diffTestModel(t, 100) }},
		{"PR commits", "p", "commit: ", prDiffKeyModel},
	} {
		t.Run(picker.name, func(t *testing.T) {
			for _, leader := range []string{",", ";", "é"} {
				t.Run(leader, func(t *testing.T) {
					for _, tc := range []struct {
						name, text string
						paste      bool
					}{
						{"typed", "a" + leader + "b", false},
						{"pasted", "a" + leader + "b", true},
						{"leading", leader + "b", false},
						{"alone", leader, false},
						{"help chord in text", "a" + leader + "?b", false},
						{"pasted help chord", leader + "?", true},
					} {
						t.Run(tc.name, func(t *testing.T) {
							m := withTestLeader(t, picker.model(t), leader)
							m, _ = press(m, picker.open)
							if m.inputKind == inputNone || m.input.Prompt != picker.prompt {
								t.Fatalf("picker did not open: kind=%v prompt=%q", m.inputKind, m.input.Prompt)
							}
							m = enterTestText(m, tc.text, tc.paste)
							if got := m.input.Value(); got != tc.text || m.showHelp {
								t.Fatalf("filter=%q help=%v, want literal %q", got, m.showHelp, tc.text)
							}
						})
					}
				})
			}
		})
	}
}

func TestPickerLeaderHelpFromEmptyFilter(t *testing.T) {
	for _, leader := range []string{",", ";", "é"} {
		t.Run(leader, func(t *testing.T) {
			m := withTestLeader(t, followModel(t), leader)
			m, _ = press(m, "f")
			m = typeText(m, leader+"?")
			if !m.showHelp || m.inputKind != inputNone {
				t.Fatalf("help=%v input=%v", m.showHelp, m.inputKind)
			}
		})
	}
}

func TestPickerPasteBreaksLeaderHelpChord(t *testing.T) {
	m, _ := press(followModel(t), "f")
	m = typeText(m, ",")
	m = enterTestText(m, "abc", true)
	m = typeText(m, "?")
	if got := m.input.Value(); got != ",abc?" || m.showHelp {
		t.Fatalf("filter=%q help=%v", got, m.showHelp)
	}
}

func TestLiteralLeaderInPromptsAndForms(t *testing.T) {
	for _, leader := range []string{",", ";", "é"} {
		t.Run(leader, func(t *testing.T) {
			for _, tc := range []struct {
				open []string
				kind inputKind
			}{
				{[]string{"o"}, inputOpen}, {[]string{"/"}, inputFind}, {[]string{":"}, inputPalette},
				{[]string{"<leader>", "p", "s"}, inputSaveSource}, {[]string{"|"}, inputPipe},
			} {
				t.Run(strings.Join(tc.open, ""), func(t *testing.T) {
					for _, paste := range []bool{false, true} {
						m := withTestLeader(t, followModel(t), leader)
						for _, k := range tc.open {
							if k == "<leader>" {
								k = leader
							}
							m = typeText(m, k)
						}
						if m.inputKind != tc.kind {
							t.Fatalf("input kind=%v, want %v", m.inputKind, tc.kind)
						}
						m.input.CursorEnd()
						want := m.input.Value() + leader
						m = enterTestText(m, leader, paste)
						if got := m.input.Value(); got != want {
							t.Errorf("paste=%v input=%q, want %q", paste, got, want)
						}
					}
				})
			}
			for _, field := range []string{"text", "password", "textarea"} {
				t.Run(field, func(t *testing.T) {
					for _, paste := range []bool{false, true} {
						m, fb := formModel(t, field)
						m = withTestLeader(t, m, leader)
						m = run(m, m.openControl(fb.fields[0].Selector))
						if m.form == nil {
							t.Fatal("form editor did not open")
						}
						if field == "textarea" {
							m.form.area.SetValue("")
						} else {
							m.form.text.SetValue("")
						}
						m = enterTestText(m, leader, paste)
						got := m.form.text.Value()
						if field == "textarea" {
							got = m.form.area.Value()
						}
						if got != leader {
							t.Errorf("paste=%v: leader did not survive in %s field", paste, field)
						}
					}
				})
			}
		})
	}
}

func enterTestText(m Model, text string, paste bool) Model {
	if paste {
		next, _ := m.Update(tea.PasteMsg{Content: text})
		return next.(Model)
	}
	return typeText(m, text)
}
