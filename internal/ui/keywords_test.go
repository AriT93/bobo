package ui

import (
	"maps"
	"strings"
	"testing"
)

func TestExpandKeyword(t *testing.T) {
	for _, tt := range []struct {
		in, want string
		ok       bool
	}{
		{"wk: typewriter", "https://en.wikipedia.org/w/index.php?search=typewriter", true},
		{"wk:   two  words ", "https://en.wikipedia.org/w/index.php?search=two++words", true},
		{"WK: Typewriter", "https://en.wikipedia.org/w/index.php?search=Typewriter", true},
		{"gh: a&b", "https://github.com/search?q=a%26b", true},
		{"go: net/http", "https://pkg.go.dev/search?q=net%2Fhttp", true},
		{"ddg: x", "https://html.duckduckgo.com/html/?q=x", true},
		{"wk:", "https://en.wikipedia.org/", true},
		{"wk:  ", "https://en.wikipedia.org/", true},
		{"wk:\ttab", "https://en.wikipedia.org/w/index.php?search=tab", true},
		// Not keywords.
		{"wk:typewriter", "", false},
		{"http: x", "", false},
		{"mailto:a@example.org", "", false},
		{"https://example.org/", "", false},
		{"localhost:8080", "", false},
		{"example.org:443/x", "", false},
		{"nope: x", "", false},
		{"two words: x", "", false},
		{": x", "", false},
		{"note: wk: x", "", false},
		{"typewriter", "", false},
		{"", "", false},
	} {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := ExpandKeyword(tt.in)
			if got != tt.want || ok != tt.ok {
				t.Errorf("ExpandKeyword(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestNormalizeKeyword(t *testing.T) {
	for in, want := range map[string]string{
		"wk: typewriter":   "https://en.wikipedia.org/w/index.php?search=typewriter",
		"wk:typewriter":    "https://html.duckduckgo.com/html/?q=wk%3Atypewriter",
		"http: x":          "https://html.duckduckgo.com/html/?q=http%3A+x",
		"https://wk.org/a": "https://wk.org/a",
		"localhost:8080":   "https://localhost:8080",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSetKeywords(t *testing.T) {
	t.Cleanup(func() { keywords = maps.Clone(DefaultKeywords) })
	if err := SetKeywords(map[string]string{"so": "https://stackoverflow.com/search?q=%s", "Wk": ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := ExpandKeyword("so: go"); got != "https://stackoverflow.com/search?q=go" {
		t.Errorf("so: got %q", got)
	}
	if _, ok := ExpandKeyword("wk: x"); ok {
		t.Error("wk was removed but still expands")
	}
	if _, ok := ExpandKeyword("gh: x"); !ok {
		t.Error("gh default lost")
	}
	if got := Keywords(); got["wk"] != "" || got["so"] == "" {
		t.Errorf("Keywords() = %v", got)
	}

	before := Keywords()
	for _, bad := range []map[string]string{
		{"x": "https://example.org/"},
		{"x": "ftp://example.org/%s"},
		{"bad name": "https://example.org/?q=%s"},
		{"a:b": "https://example.org/?q=%s"},
	} {
		err := SetKeywords(bad)
		if err == nil {
			t.Errorf("SetKeywords(%v) accepted", bad)
			continue
		}
		for name := range bad {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("error %q does not name %q", err, name)
			}
		}
	}
	if !maps.Equal(before, Keywords()) {
		t.Error("a failed SetKeywords changed the table")
	}
}
