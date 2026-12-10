package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTabsOpenSwitchCloseAndReopen(t *testing.T) {
	m := New(Config{})
	press := func(key string, code rune, mod tea.KeyMod) {
		mm, _ := m.Update(tea.KeyPressMsg{Code: code, Text: key, Mod: mod})
		m = mm.(Model)
	}
	press("ctrl+t", 't', tea.ModCtrl)
	if len(m.tabs) != 2 || m.activeTab != 1 {
		t.Fatalf("new tab: tabs=%d active=%d", len(m.tabs), m.activeTab)
	}
	m.inputKind = inputNone
	press("z", 'z', 0)
	if m.activeTab != 0 {
		t.Fatalf("next tab active=%d", m.activeTab)
	}
	press("d", 'd', 0)
	if len(m.tabs) != 1 || m.activeTab != 0 {
		t.Fatalf("close: tabs=%d active=%d", len(m.tabs), m.activeTab)
	}
	press("u", 'u', 0)
	if len(m.tabs) != 2 || m.activeTab != 1 {
		t.Fatalf("reopen: tabs=%d active=%d", len(m.tabs), m.activeTab)
	}
}
