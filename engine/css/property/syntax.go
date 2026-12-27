package property

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// Syntax is the syntax of a registered custom property.
type Syntax struct {
	text string
	// parts is nil for the universal syntax "*".
	parts []syntaxPart
}

type syntaxPart struct {
	g *node
	// sep is 0 for one value, ' ' for a list and ',' for a comma list.
	sep byte
}

// maxSyntax bounds the length of a syntax string.
const maxSyntax = 1024

var syntaxTypes = map[string]bool{
	"length": true, "number": true, "percentage": true, "length-percentage": true, "color": true,
	"image": true, "url": true, "integer": true, "angle": true, "time": true, "resolution": true,
	"transform-function": true, "transform-list": true, "custom-ident": true, "string": true,
}

// ParseSyntax reads a syntax string such as "<length> | auto".
func ParseSyntax(s string) (*Syntax, bool) {
	out := &Syntax{text: s}
	s = strings.TrimSpace(s)
	if s == "*" {
		return out, true
	}
	if len(s) > maxSyntax {
		return nil, false
	}
	for _, c := range strings.Split(s, "|") {
		c = strings.TrimSpace(c)
		p := syntaxPart{}
		if strings.HasSuffix(c, "+") {
			p.sep, c = ' ', c[:len(c)-1]
		} else if strings.HasSuffix(c, "#") {
			p.sep, c = ',', c[:len(c)-1]
		}
		if len(c) > 2 && c[0] == '<' && c[len(c)-1] == '>' {
			name := c[1 : len(c)-1]
			if !syntaxTypes[name] || name == "transform-list" && p.sep != 0 {
				return nil, false
			}
			if name == "transform-list" {
				c, p.sep = "<transform-function>", ' '
			}
			p.g = compile(c)
		} else {
			v := syntax.ParseValues(c)
			if len(v) != 1 || v[0].Type != syntax.Ident || IsWide(v[0].Text) || v[0].Is("default") {
				return nil, false
			}
			p.g = &node{kind: nKeyword, name: v[0].Text}
		}
		out.parts = append(out.parts, p)
	}
	return out, true
}

// Universal reports whether any value matches.
func (s *Syntax) Universal() bool { return s.parts == nil }

// String returns the syntax as written.
func (s *Syntax) String() string { return s.text }

// Match reads a value that has no references. It is not used for the
// universal syntax.
func (s *Syntax) Match(v []syntax.Value) (Value, bool) {
	v = syntax.Trim(v)
	for _, p := range s.parts {
		var items [][]syntax.Value
		switch p.sep {
		case 0:
			items = [][]syntax.Value{v}
		case ',':
			items = syntax.Split(v)
		case ' ':
			for i := range v {
				if v[i].Type != syntax.Whitespace {
					items = append(items, v[i:i+1])
				}
			}
		}
		var out Value
		ok := len(items) > 0
		for i, it := range items {
			m, matched := matchGrammar(p.g, it, false)
			if !matched || len(m) == 0 {
				ok = false
				break
			}
			if i > 0 && p.sep == ',' {
				out = append(out, Item{Kind: Comma})
			}
			out = append(out, flat(m)...)
		}
		if ok {
			return out, true
		}
	}
	return nil, false
}

// HasReference reports whether v uses var() or env(), so that it can only be
// parsed once they are substituted.
func HasReference(v []syntax.Value) bool {
	for i := range v {
		if v[i].Type == syntax.Function && (syntax.EqualFold(v[i].Text, "var") || syntax.EqualFold(v[i].Text, "env")) {
			return true
		}
		if HasReference(v[i].Args) {
			return true
		}
	}
	return false
}
