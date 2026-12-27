package sheet

import (
	"fmt"
	"strings"
	"testing"
)

func TestMedia(t *testing.T) {
	env := DefaultEnvironment()
	for query, want := range map[string]bool{
		"":                                 true,
		"all":                              true,
		"screen":                           true,
		"print":                            false,
		"not print":                        true,
		"only screen and (color)":          true,
		"(min-width: 1024px)":              true,
		"(max-width: 1023px)":              false,
		"(width >= 600px) and (hover)":     true,
		"(400px <= width < 1024px)":        false,
		"(400px < width <= 1024px)":        true,
		"(min-width: 64em)":                true,
		"(min-width: calc(1000px + 1px))":  true,
		"(orientation: portrait)":          false,
		"(prefers-color-scheme: dark)":     false,
		"not (prefers-color-scheme: dark)": true,
		"(unknown-thing)":                  false,
		"not (unknown-thing)":              false,
		"(unknown) or (color)":             true,
		"screen and (a) or (b)":            false,
		"print, screen":                    true,
		"and":                              false,
		"(aspect-ratio > 1/1)":             true,
		"(grid: 0)":                        true,
		"(scripting: none)":                true,
	} {
		if got := ParseMediaText(query).Matches(&env); got != want {
			t.Errorf("%q = %v, want %v", query, got, want)
		}
	}
}

func TestSupports(t *testing.T) {
	for cond, want := range map[string]bool{
		"(display: flex)":                         true,
		"display: flex":                           true,
		"(display: nope)":                         false,
		"not (display: nope)":                     true,
		"(--a: anything)":                         true,
		"(width: var(--x))":                       true,
		"(display: grid) and (not (float: nope))": true,
		"(display: nope) or (color: red)":         true,
		"selector(a > b)":                         true,
		"selector(a >> b)":                        false,
		"(unknown-property: 1)":                   false,
		"(color: red) and (color: red) or (a: b)": false,
		"future-thing(1)":                         false,
		"not future-thing(1)":                     false,
	} {
		if got := Supports(cond); got != want {
			t.Errorf("%q = %v, want %v", cond, got, want)
		}
	}
}

func dump(rules []Rule, b *strings.Builder) {
	for _, r := range rules {
		switch r := r.(type) {
		case *Style:
			fmt.Fprintf(b, "style(%s|%d", r.Selectors, len(r.Decls))
			dump(r.Nested, b)
			b.WriteString(")")
		case *Group:
			b.WriteString("group(")
			dump(r.Rules, b)
			b.WriteString(")")
		case *Layer:
			fmt.Fprintf(b, "layer(%v", r.Names)
			dump(r.Rules, b)
			b.WriteString(")")
		case *Scope:
			fmt.Fprintf(b, "scope(%s|%s", r.Start, r.End)
			dump(r.Rules, b)
			b.WriteString(")")
		case *Container:
			fmt.Fprintf(b, "container(%s", r.Name)
			dump(r.Rules, b)
			b.WriteString(")")
		case *Import:
			fmt.Fprintf(b, "import(%s %v)", r.URL, r.Layer)
		}
	}
}

func TestRules(t *testing.T) {
	for src, want := range map[string]string{
		"a { color: red; nope: 1; width: nope }":          "style(a|1)",
		"a { color: red; & b { top: 0 } left: 0 }":        "style(a|1style(& b|1)style(a|1))",
		"a { @media screen { color: red } }":              "style(a|0group(style(a|1)))",
		"@supports (nope: 1) { a {} }":                    "group(style(a|0))",
		"@layer a, b.c; @layer { p {} }":                  "layer([[a] [b c]])layer([[]]style(p|0))",
		"@import 'a.css' layer(x); @import url(b.css);":   "import(a.css [x])import(b.css [])",
		"p {} @import 'late.css';":                        "style(p|0)",
		"@scope (.a) to (.b) { img { top: 0 } left: 0 }":  "scope(.a|.b" + "style(img|1)style(:where(:scope)|1))",
		"@container card (width > 1px) { p {} }":          "container(cardstyle(p|0))",
		"a:nope { color: red } b {}":                      "style(b|0)",
		"@unknown { a {} } @starting-style { a {} } b {}": "style(b|0)",
	} {
		var b strings.Builder
		dump(Parse(src, Options{}).Rules, &b)
		got := b.String()
		if strings.Contains(want, "import(b.css [])") {
			want = strings.Replace(want, "(b.css [])", "(b.css [])", 1)
		}
		if got != want {
			t.Errorf("%q\n got %s\nwant %s", src, got, want)
		}
	}
}

func TestDescriptors(t *testing.T) {
	s := Parse(`@font-face { font-family: x; src: url(a) }
		@keyframes k { from { opacity: 0 } 50%, to { opacity: 1 } 120% {} }
		@property --a { syntax: "<length>"; inherits: false; initial-value: 1px }
		@property --bad { syntax: "<length>"; inherits: false }
		@media print { @property --p { syntax: "*"; inherits: true } }`, Options{})
	if len(s.Rules) != 4 {
		t.Fatalf("%d rules", len(s.Rules))
	}
	if f, ok := s.Rules[0].(*Descriptors); !ok || f.Get("src") != "url(a)" {
		t.Errorf("font face %v", s.Rules[0])
	}
	if k, ok := s.Rules[1].(*Keyframes); !ok || len(k.Frames) != 2 {
		t.Errorf("keyframes %v", s.Rules[1])
	}
	if p, ok := s.Rules[2].(*RegisteredProperty); !ok || p.Name != "--a" {
		t.Errorf("property %v", s.Rules[2])
	}
}

func TestImportLimits(t *testing.T) {
	// Every sheet imports two new ones and itself.
	n := 0
	fetch := func(from, ref string) (string, string, bool) {
		n++
		return ref, fmt.Sprintf("@import '%s'; @import '%sa'; @import '%sb';", ref, ref, ref), true
	}
	s := Parse("@import 'x';", Options{})
	LoadImports(s, "base", Options{}, fetch)
	if n > MaxImports || n == 0 {
		t.Errorf("%d requests", n)
	}
}
