package keymap

import "testing"

func fixture(t *testing.T) *Map {
	t.Helper()
	m, e := New([]Command{{ID: "nav.top", Desc: "Top"}, {ID: "git.history", Desc: "History"}}, []string{"normal"}, []Binding{{"normal", []string{"g"}, "nav.top"}, {"normal", []string{"g", "l"}, "git.history"}, {"normal", []string{"<leader>", "?"}, "nav.top"}}, ",")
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
	cases := []Binding{{"bad", []string{"x"}, "nav.top"}, {"normal", []string{"x"}, "missing"}, {"normal", []string{"x"}, "nav.top"}, {"normal", []string{"x"}, "nav.top"}}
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
