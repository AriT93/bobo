package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Terminal status reports are escape sequences, not lines. Sending them with
// tea.Println makes Bubble Tea insert a blank line above the view, which on
// the alternate screen shifts the whole page down a row and leaves text from
// the previous page on screen.
func TestTerminalStatusIsRawNotPrinted(t *testing.T) {
	t.Setenv("OSC7577_TOKEN", "")
	m := New(Config{Loader: &fakeBrowser{}, TerminalStatus: true})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)

	var raws []string
	queue := []tea.Cmd{m.load("https://ex.test/", false)}
	for steps := 0; len(queue) > 0 && steps < 100; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case tea.RawMsg:
			raws = append(raws, fmt.Sprint(msg.Msg))
		case nil:
		default:
			if name := fmt.Sprintf("%T", msg); strings.Contains(name, "printLine") {
				t.Fatalf("terminal status sent as a printed line (%s)", name)
			}
			if s := sequenceCmds(msg); s != nil {
				queue = append(queue, s...)
				continue
			}
			var next tea.Model
			next, c = m.Update(msg)
			m = next.(Model)
			queue = append(queue, c)
		}
	}
	all := strings.Join(raws, "")
	for _, want := range []string{"\x1b]7501;state=working", "\x1b]7501;state=idle"} {
		if !strings.Contains(all, want) {
			t.Fatalf("raw output %q missing %q", all, want)
		}
	}
}
