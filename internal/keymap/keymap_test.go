package keymap

import "testing"

func fixture(t *testing.T) *Map {
	t.Helper()
	m, e := New([]Command{{ID: "nav.top", Desc: "Top"}, {ID: "git.history", Desc: "History"}}, []string{"normal"}, []Binding{{Mode: "normal", Keys: []string{"g"}, Command: "nav.top"}, {Mode: "normal", Keys: []string{"g", "l"}, Command: "git.history"}, {Mode: "normal", Keys: []string{"<leader>", "?"}, Command: "nav.top"}}, ",")
	if e != nil {
		t.Fatal(e)
	}
	return m
}
func TestFeedRunAndPrefix(t *testing.T) {
	m := fixture(t)
	r := m.Feed("normal", nil, "g")
	if r.Kind != Run || r.Command != "nav.top" || !r.More {
		t.Fatalf("g = %#v", r)
	}
	r = m.Feed("normal", []string{"g"}, "l")
	if r.Kind != Run || r.Command != "git.history" {
		t.Fatalf("gl = %#v", r)
	}
	if r = m.Feed("normal", nil, "z"); r.Kind != NoMatch {
		t.Fatalf("z = %#v", r)
	}
}
func TestLeaderHints(t *testing.T) {
	m := fixture(t)
	r := m.Feed("normal", nil, ",")
	if r.Kind != Pending {
		t.Fatal(r)
	}
	h := m.Hints("normal", r.Prefix)
	if len(h) != 1 || h[0].Key != "?" || h[0].Desc != "Top" {
		t.Fatal(h)
	}
}
func TestValidation(t *testing.T) {
	cs := []Command{{ID: "nav.top"}}
	cases := []Binding{{Mode: "bad", Keys: []string{"x"}, Command: "nav.top"}, {Mode: "normal", Keys: []string{"x"}, Command: "missing"}, {Mode: "normal", Keys: []string{"x"}, Command: "nav.top"}, {Mode: "normal", Keys: []string{"x"}, Command: "nav.top"}}
	for i, b := range cases {
		bs := []Binding{b}
		if i == 3 {
			bs = append(bs, b)
		}
		if i == 2 {
			continue
		}
		if _, err := New(cs, []string{"normal"}, bs, ","); err == nil {
			t.Errorf("case %d: expected validation error", i)
		}
	}
}

func TestDisplayBindingsAndHintsSuppressShiftAliasButKeepBinding(t *testing.T) {
	m, err := New(
		[]Command{{ID: "nav.upper", Desc: "Upper", Group: "Navigation"}, {ID: "nav.shift", Desc: "Shift", Group: "Navigation"}},
		[]string{"normal"},
		[]Binding{{Mode: "normal", Keys: []string{"G"}, Command: "nav.upper"}, {Mode: "normal", Keys: []string{"shift+g"}, Command: "nav.shift"}},
		",",
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Bindings("normal"); len(got) != 2 {
		t.Fatalf("underlying bindings = %#v", got)
	}
	for _, b := range m.DisplayBindings("normal") {
		if b.Keys[0] == "shift+g" {
			t.Fatal("shift alias shown despite uppercase binding")
		}
	}
	for _, h := range m.Hints("normal", nil) {
		if h.Key == "shift+g" {
			t.Fatal("shift alias shown in hints")
		}
	}
}

func TestBindingArgumentSurvivesSequenceMatching(t *testing.T) {
	m, err := New(
		[]Command{{ID: "tab.select"}}, []string{"normal"},
		[]Binding{{Mode: "normal", Keys: []string{"<leader>", "t"}, Command: "tab.select", Argument: 3}}, ",",
	)
	if err != nil {
		t.Fatal(err)
	}
	prefix := m.Feed("normal", nil, ",")
	result := m.Feed("normal", prefix.Prefix, "t")
	if result.Kind != Run || result.Command != "tab.select" || result.Argument != 3 {
		t.Fatalf("sequence result = %#v", result)
	}
	if bindings := m.Bindings("normal"); len(bindings) != 1 || bindings[0].Argument != 3 {
		t.Fatalf("bindings = %#v", bindings)
	}
}
