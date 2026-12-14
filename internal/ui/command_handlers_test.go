package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/keymap"
)

func TestCommandRegistryHasHandlers(t *testing.T) {
	handlers := currentUIKeymap().commands
	commands := uiKeyCommands()
	for _, c := range commands {
		if handlers[c.ID] == nil {
			t.Errorf("%s has no handler", c.ID)
		}
	}
	if len(handlers) != len(commands) {
		t.Fatalf("%d handlers for %d commands", len(handlers), len(commands))
	}
}

func TestInvokeCommandByName(t *testing.T) {
	t.Run("pagination", func(t *testing.T) {
		m := followModel(t)
		next, cmd := m.invokeCommand("nav.next-page", commandArgs{})
		m = next.(Model)
		if cmd == nil || m.loadingTo != "https://example.com/next" {
			t.Fatalf("next-page: loading %q, has command %t", m.loadingTo, cmd != nil)
		}
	})

	t.Run("visual selection", func(t *testing.T) {
		m := followModel(t)
		next, _ := m.invokeCommand("visual.cursor", commandArgs{})
		m = next.(Model)
		next, _ = m.invokeCommand("visual.select", commandArgs{})
		m = next.(Model)
		if !m.visual.active || !m.visual.selecting || m.visual.linewise {
			t.Fatalf("visual state: %+v", m.visual)
		}
		next, _ = m.invokeCommand("visual.edge", commandArgs{value: 1})
		m = next.(Model)
		if m.visual.cursor.col == 0 {
			t.Fatalf("cursor did not move to the end of the line: %+v", m.visual.cursor)
		}
	})

	t.Run("configured slot", func(t *testing.T) {
		m := followModel(t)
		m.cfg.Commands = map[int]Command{2: {Name: "slot two", Run: "cat", Input: InputText}}
		next, cmd := m.invokeCommand("command.slot", commandArgs{value: 2})
		m = next.(Model)
		if cmd == nil || m.cmdRun == nil || m.cmdRun.name != "slot two" {
			t.Fatalf("configured slot did not start: status %q", m.status)
		}
		m.cmdRun.cancel()
	})
}

func TestMappedArgumentIsIndependentOfKey(t *testing.T) {
	km, err := keymap.New(uiKeyCommands(), []string{modeReading}, []keymap.Binding{
		{Mode: modeReading, Keys: []string{"x", "p"}, Command: "link.follow", Argument: 3},
	}, ",")
	if err != nil {
		t.Fatal(err)
	}
	prefix := km.Feed(modeReading, nil, "x")
	result := km.Feed(modeReading, prefix.Prefix, "p")
	m := followModel(t)
	next, cmd := m.runKeyCommand(modeReading, result, "p")
	m = next.(Model)
	if cmd == nil || m.inputKind != inputFollow || m.input.Value() != "3" {
		t.Fatalf("rebound link.follow: kind=%v, value=%q, has command=%t", m.inputKind, m.input.Value(), cmd != nil)
	}
}

func TestPaletteCanInvokeHandlerWithoutBinding(t *testing.T) {
	m := New(Config{})
	m.loading = true
	next, _ := m.runPaletteCommand(modeReading, "view.cancel")
	m = next.(Model)
	if m.loading || m.status != "cancelled" {
		t.Fatalf("named palette command did not cancel loading: loading=%t, status=%q", m.loading, m.status)
	}
}

func TestPaletteKeepsVisualMotionDefaults(t *testing.T) {
	m := followModel(t)
	m.startVisual(false)
	m.visual.cursor.col = 3
	m, _ = press(m, ":")
	m.input.SetValue("visual.word")
	next, _ := m.updatePalette(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.palette != nil || m.inputKind != inputNone || m.visual.cursor.col != 0 {
		t.Fatalf("palette word motion: input %v, cursor %+v", m.inputKind, m.visual.cursor)
	}
}
