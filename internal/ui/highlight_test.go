package ui

import "testing"

// Each case changes UTF-8 length or rune offset under lower-casing, so
// slicing the lower-cased string used to panic or split a rune.
func TestHighlightUnicodeCaseMappings(t *testing.T) {
	mark := func(s string) string { return styleMatch.Render(s) }
	cases := []struct {
		name, plain, term, want string
	}{
		{"dotted capital I lowers to a shorter form", "i", "İ", mark("i")},
		{"dotted capital I after multibyte text", "İxİ", "i", mark("İ") + "x" + mark("İ")},
		{"capital sharp s lowers to a shorter form", "aẞb", "ß", "a" + mark("ẞ") + "b"},
		{"kelvin sign lowers to ASCII k", "Kc", "k", mark("K") + "c"},
		{"no match leaves text unchanged", "héllo", "z", "héllo"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := highlight(c.plain, c.plain, c.term); got != c.want {
				t.Fatalf("highlight(%q, %q) = %q, want %q", c.plain, c.term, got, c.want)
			}
		})
	}
}
