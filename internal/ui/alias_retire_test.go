package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The migrated actions no longer have shift+letter spellings, so these are
// the aliases that remain. Each reports a status or starts a command in the
// test model, so an inert key leaves both empty.
var shiftAliasProbes = map[rune]string{
	'r': "view.refresh",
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
			if m, cmd := pressShift(t, followModel(t), r); m.status == "" && cmd == nil {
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
			m := followModel(t)
			m.cfg.Keymap = km
			if m, cmd := pressShift(t, m, r); m.status == "" && cmd == nil {
				t.Fatalf("explicit shift+%c binding to %s did not run", r, command)
			}
		})
	}
}
