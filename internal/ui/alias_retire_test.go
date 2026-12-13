package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Each shift+letter alias here reports a status in the test model, so an
// inert key leaves the status empty.
var shiftAliasProbes = map[rune]string{
	'a': "archive.open",
	'b': "auth.visible-browser",
	'c': "org.export-open",
	'p': "auth.password-manager",
}

func pressShift(t *testing.T, m Model, r rune) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(tea.KeyPressMsg{Code: r, Mod: tea.ModShift})
	return next.(Model), cmd
}

func TestUnbindingUppercaseKeyRetiresShiftAlias(t *testing.T) {
	for r, command := range shiftAliasProbes {
		upper := string(r - 'a' + 'A')
		t.Run(upper, func(t *testing.T) {
			m, _ := pressShift(t, followModel(t), r)
			if m.status == "" {
				t.Fatalf("default shift+%c did not reach %s", r, command)
			}

			for _, mode := range []string{"normal", "diff"} {
				km, err := ConfiguredKeymap(nil, map[string]map[string]string{mode: {upper: "none"}})
				if err != nil {
					t.Fatal(err)
				}
				m := followModel(t)
				m.cfg.Keymap = km
				if mode == "diff" {
					m = diffTestModel(t, 100)
					m.cfg.Keymap = km
				}
				m, cmd := pressShift(t, m, r)
				if m.status != "" || cmd != nil {
					t.Fatalf("%s.%s = none left shift+%c live: status=%q cmd=%v", mode, upper, r, m.status, cmd != nil)
				}
			}

			km, err := ConfiguredKeymap(nil, map[string]map[string]string{"normal": {upper: "none", "shift+" + string(r): command}})
			if err != nil {
				t.Fatal(err)
			}
			m = followModel(t)
			m.cfg.Keymap = km
			if m, _ = pressShift(t, m, r); m.status == "" {
				t.Fatalf("explicit shift+%c binding to %s did not run", r, command)
			}
		})
	}
}
