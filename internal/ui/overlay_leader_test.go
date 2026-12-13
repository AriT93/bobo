package ui

import (
	"slices"
	"testing"
)

// Inside the help and info overlays a reader leader sequence is matched as
// a whole. It never splits so that its last key runs on its own (#182).
func TestOverlayLeaderSequencesDoNotSplit(t *testing.T) {
	for _, overlay := range []struct {
		name, open string
		mode       string
	}{
		{"help", "?", modeHelp},
		{"info", "i", modeInfo},
	} {
		for _, keys := range [][]string{
			{",", "o", "d"}, // invalid group continuation; d would close the tab
			{",", "p", "q"}, // q would quit
			{",", "o", "c"}, // a complete reader command: consumed, not run
			{",", "e", "n"},
		} {
			t.Run(overlay.name+"/"+keys[0]+keys[1]+keys[2], func(t *testing.T) {
				m := followModel(t)
				m.newTab("")
				m = pressNames(m, "esc", "Z", overlay.open)
				if got := m.keyMode(); got != overlay.mode {
					t.Fatalf("overlay did not open: mode=%s", got)
				}
				invoked := recordCommands(t)
				m = pressNames(m, keys...)
				if got := invoked(); len(got) != 0 {
					t.Fatalf("%v ran %v", keys, got)
				}
				if len(m.tabs) != 2 || len(m.pendingSeq) != 0 || m.keyMode() != overlay.mode {
					t.Fatalf("%v: tabs=%d pending=%v mode=%s", keys, len(m.tabs), m.pendingSeq, m.keyMode())
				}
				m = pressNames(m, "j")
				if got := invoked(); !slices.Equal(got, []string{"view.scroll-down"}) {
					t.Fatalf("fresh j after %v ran %v", keys, got)
				}
			})
		}
	}
}

func TestOverlayKeepsItsOwnLeaderBindings(t *testing.T) {
	for _, tc := range []struct{ open, want string }{{"?", "help.toggle"}, {"i", "help.toggle"}} {
		m := pressNames(followModel(t), tc.open)
		invoked := recordCommands(t)
		pressNames(m, ",", "?")
		if got := invoked(); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s then , ?: ran %v", tc.open, got)
		}
		m = pressNames(followModel(t), tc.open)
		invoked()
		pressNames(m, ",", ",")
		if got := invoked(); !slices.Equal(got, []string{"palette.open"}) {
			t.Errorf("%s then , ,: ran %v", tc.open, got)
		}
	}
}
