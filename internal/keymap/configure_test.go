package keymap

import (
	"slices"
	"strings"
	"testing"
)

var testCommands = []Command{{ID: "nav.top"}, {ID: "nav.open"}}
var testBindings = []Binding{
	{Mode: "normal", Keys: []string{"g"}, Command: "nav.top"},
	{Mode: "normal", Keys: []string{"g", "g"}, Command: "nav.top"},
	{Mode: "normal", Keys: []string{"o"}, Command: "nav.open"},
	{Mode: "normal", Keys: []string{"<leader>", "<leader>"}, Command: "nav.open"},
	{Mode: "normal", Keys: []string{"alt+1"}, Command: "nav.open", Argument: 1},
}

func TestConfigure(t *testing.T) {
	leader := ";"
	m, err := Configure(testCommands, []string{"normal", "diff", "visual"}, testBindings,
		map[string]string{"diff": "normal"}, &leader, map[string]map[string]string{
			"normal": {"o": "none", "<leader>oc": "nav.open", "ctrl+alt+x": "nav.top", "alt+1": "nav.open"},
			"diff":   {"ctrl+alt+x": "none"},
			"visual": {"é": "nav.top"},
		})
	if err != nil {
		t.Fatal(err)
	}
	if m.Leader() != ";" {
		t.Fatal(m.Leader())
	}
	for _, mode := range []string{"normal", "diff"} {
		if got := m.Feed(mode, nil, "o"); got.Kind != NoMatch || !m.Overridden(mode, "o") {
			t.Fatalf("%s o = %+v", mode, got)
		}
		if got := m.Feed(mode, []string{";", "o"}, "c"); got.Command != "nav.open" {
			t.Fatalf("%s leader o c = %+v", mode, got)
		}
		if got := m.Feed(mode, nil, "g"); got.Command != "nav.top" || !got.More {
			t.Fatalf("%s g = %+v", mode, got)
		}
		if got := m.Feed(mode, nil, "alt+1"); got.Argument != 1 {
			t.Fatalf("%s alt+1 = %+v", mode, got)
		}
	}
	if got := m.Feed("diff", nil, "ctrl+alt+x"); got.Kind != NoMatch {
		t.Fatalf("diff ctrl+alt+x = %+v", got)
	}
	if got := m.Feed("visual", nil, "é"); got.Command != "nav.top" {
		t.Fatalf("visual é = %+v", got)
	}
}

func TestConfigureValidation(t *testing.T) {
	for _, tt := range []struct {
		name, mode, sequence, id, want string
		leader                         *string
	}{
		{name: "mode", mode: "bad", want: "unknown mode"},
		{name: "command", mode: "normal", sequence: "x", id: "missing", want: "unknown command"},
		{name: "default prefix", mode: "normal", sequence: "gx", id: "nav.open", want: `"g" is a prefix of "g x"`},
		{name: "replace prefix", mode: "normal", sequence: "g", id: "nav.open", want: `"g" is a prefix of "g g"`},
		{name: "inherited prefix", mode: "diff", sequence: "gx", id: "nav.open", want: `"g" is a prefix of "g x"`},
		{name: "empty sequence", mode: "normal", id: "nav.open", want: "invalid key syntax"},
		{name: "bad modifier", mode: "normal", sequence: "ctl+x", id: "nav.open", want: "invalid key syntax"},
		{name: "bad named key", mode: "normal", sequence: "ctrl+wrong", id: "nav.open", want: "invalid key syntax"},
		{name: "bad leader token", mode: "normal", sequence: "<Leader>x", id: "none", want: "invalid key syntax"},
		{name: "bad leader", leader: new("gg"), want: "expected a single key"},
		{name: "ctrl+c leader", leader: new("ctrl+c"), want: "reserved for cancel"},
		{name: "esc leader", leader: new("esc"), want: "reserved for cancel"},
		{name: "leader collision", leader: new("o"), want: "conflicts with single-key binding"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			overrides := map[string]map[string]string{}
			if tt.mode != "" {
				overrides[tt.mode] = map[string]string{tt.sequence: tt.id}
			}
			_, err := Configure(testCommands, []string{"normal", "diff", "visual"}, testBindings,
				map[string]string{"diff": "normal"}, tt.leader, overrides)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseSequence(t *testing.T) {
	for seq, want := range map[string][]string{
		"<leader>oc":              {"<leader>", "o", "c"},
		"<leader><leader>":        {"<leader>", "<leader>"},
		"ctrl+alt+left shift+tab": {"ctrl+alt+left", "shift+tab"},
		"ctrl++":                  {"ctrl++"},
		"space f12 <":             {"space", "f12", "<"},
	} {
		got, err := parseSequence(seq)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q = %q, %v, want %q", seq, got, err, want)
		}
	}
}
