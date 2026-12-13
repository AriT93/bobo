package ui

import (
	"slices"
	"strings"
	"testing"
)

func TestInvalidLeaderContinuationDoesNotRunStandaloneKey(t *testing.T) {
	for _, leader := range []string{",", ";"} {
		for _, continuation := range []string{"d", "q", "esc"} {
			t.Run(leader+"/"+continuation, func(t *testing.T) {
				m := followModel(t)
				if leader != "," {
					var err error
					m.cfg.Keymap, err = ConfiguredKeymap(&leader, nil)
					if err != nil {
						t.Fatal(err)
					}
				}
				m.newTab("")
				m, _ = press(m, "esc")
				m.loading = true
				m.loadingTo = "https://example.test/"
				m, cmd := press(m, leader)
				if !slices.Equal(m.pendingSeq, []string{leader}) || cmd != nil {
					t.Fatalf("leader: pending=%v cmd=%v", m.pendingSeq, cmd != nil)
				}

				m, cmd = press(m, continuation)
				if cmd != nil || len(m.tabs) != 2 || len(m.pendingSeq) != 0 || !m.loading {
					t.Fatalf("continuation: pending=%v tabs=%d loading=%v cmd=%v", m.pendingSeq, len(m.tabs), m.loading, cmd != nil)
				}
				if continuation == "esc" {
					if m.status != "" {
						t.Fatalf("cancel status = %q", m.status)
					}
				} else if !strings.Contains(m.status, "unknown sequence") {
					t.Fatalf("unknown sequence status = %q", m.status)
				}
				m, _ = press(m, "d")
				if len(m.tabs) != 1 {
					t.Fatalf("fresh d left %d tabs", len(m.tabs))
				}
			})
		}
	}
}

func TestEagerGSequences(t *testing.T) {
	for _, continuation := range []string{"g", "h", "d"} {
		t.Run("g"+continuation, func(t *testing.T) {
			m := followModel(t)
			m.cfg.Home = "https://example.test/home"
			m.vp.SetContent(strings.Repeat("line\n", 20))
			m.vp.SetYOffset(5)
			m, cmd := press(m, "g")
			if cmd != nil || m.vp.YOffset() != 0 || !slices.Equal(m.pendingSeq, []string{"g"}) {
				t.Fatalf("first g: offset=%d pending=%v cmd=%v", m.vp.YOffset(), m.pendingSeq, cmd != nil)
			}
			m.vp.SetYOffset(5)
			m, cmd = press(m, continuation)
			if len(m.pendingSeq) != 0 {
				t.Fatalf("pending after g%s = %v", continuation, m.pendingSeq)
			}
			switch continuation {
			case "g":
				if cmd != nil || m.vp.YOffset() != 0 {
					t.Fatalf("gg: offset=%d cmd=%v", m.vp.YOffset(), cmd != nil)
				}
			case "h":
				if cmd == nil || m.loadingTo != "https://example.test/home" {
					t.Fatalf("gh: target=%q cmd=%v", m.loadingTo, cmd != nil)
				}
			case "d":
				if len(m.tabs) != 1 || m.loading {
					t.Fatalf("gd fell through: tabs=%d loading=%v", len(m.tabs), m.loading)
				}
			}
		})
	}
}

func TestInvalidLeaderContinuationDoesNotArmBrackets(t *testing.T) {
	for _, key := range []string{"[", "]"} {
		t.Run(key, func(t *testing.T) {
			m, _ := press(followModel(t), ",")
			m, cmd := press(m, key)
			if cmd != nil || m.bracketKey != "" || m.selected != 0 {
				t.Fatalf("invalid continuation: bracket=%q selected=%d cmd=%v", m.bracketKey, m.selected, cmd != nil)
			}
			m, cmd = press(m, key)
			if cmd != nil || m.bracketKey != key || m.selected == 0 {
				t.Fatalf("fresh bracket: bracket=%q selected=%d cmd=%v", m.bracketKey, m.selected, cmd != nil)
			}
			m, cmd = press(m, key)
			if cmd == nil || !m.loading {
				t.Fatalf("double bracket: loading=%v cmd=%v", m.loading, cmd != nil)
			}
		})
	}
}
