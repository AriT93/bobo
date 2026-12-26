package syntax

import (
	"math"
	"strconv"
	"strings"
)

// SerializeIdent escapes s as an identifier, per CSSOM. See writeName for one
// difference.
func SerializeIdent(s string) string {
	plain := s != ""
	for i := 0; i < len(s) && plain; i++ {
		c := s[i]
		plain = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-' && len(s) > 1 || isDigit(c) && i > 0 && (i > 1 || s[0] != '-')
	}
	if plain {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == 0:
			b.WriteRune(0xFFFD)
		case r < 0x20 || r == 0x7F || r < 0x80 && isDigit(byte(r)) && (i == 0 || i == 1 && s[0] == '-'):
			b.WriteByte('\\')
			b.WriteString(strconv.FormatInt(int64(r), 16))
			b.WriteByte(' ')
		case r == '-' && len(s) == 1:
			b.WriteString("\\-")
		default:
			writeName(&b, r)
		}
	}
	return b.String()
}

// writeName escapes r when it cannot stand in a name. CSSOM leaves all
// non-ASCII code points alone, but since 2023 some of them would not parse
// back, so those get an escape here.
func writeName(b *strings.Builder, r rune) {
	if r >= 0x80 && !nonASCIIIdent(r) {
		b.WriteByte('\\')
		b.WriteString(strconv.FormatInt(int64(r), 16))
		b.WriteByte(' ')
		return
	}
	if r < 0x80 && !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
		b.WriteByte('\\')
	}
	b.WriteRune(r)
}

func serializeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7F {
			b.WriteByte('\\')
			b.WriteString(strconv.FormatInt(int64(r), 16))
			b.WriteByte(' ')
			continue
		}
		writeName(&b, r)
	}
	return b.String()
}

// SerializeString quotes and escapes s, per CSSOM.
func SerializeString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == 0:
			b.WriteRune(0xFFFD)
		case r < 0x20 || r == 0x7F:
			b.WriteByte('\\')
			b.WriteString(strconv.FormatInt(int64(r), 16))
			b.WriteByte(' ')
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// SerializeURL returns url("...").
func SerializeURL(s string) string { return "url(" + SerializeString(s) + ")" }

// FormatNumber writes n with at most six decimals and no exponent.
func FormatNumber(n float64) string {
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(n), 10)
	}
	s := strconv.FormatFloat(n, 'f', 6, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

// canonical returns a form of t that parses back to t in any context.
func canonical(t *Token) string {
	switch t.Type {
	case Ident:
		return SerializeIdent(t.Text)
	case Function:
		return SerializeIdent(t.Text) + "("
	case AtKeyword:
		return "@" + SerializeIdent(t.Text)
	case Hash:
		if t.ID {
			return "#" + SerializeIdent(t.Text)
		}
		return "#" + serializeName(t.Text)
	case String:
		return SerializeString(t.Text)
	case URL:
		return SerializeURL(t.Text)
	case BadURL:
		return "url(()"
	case Dimension:
		return FormatNumber(t.Num) + SerializeIdent(t.Text)
	}
	return t.Raw
}

// Serialize writes component values, keeping the source form of each token.
// Comments separate tokens that would otherwise merge.
func Serialize(v []Value) string {
	var b strings.Builder
	serialize(&b, v)
	return b.String()
}

func serialize(b *strings.Builder, v []Value) {
	for i := range v {
		if i > 0 && merges(&v[i-1], &v[i]) {
			b.WriteString("/**/")
		}
		t := &v[i]
		switch t.Type {
		case Whitespace:
			b.WriteByte(' ')
			continue
		case Function:
			b.WriteString(t.Raw)
		case OpenParen:
			b.WriteByte('(')
		case OpenSquare:
			b.WriteByte('[')
		case OpenCurly:
			b.WriteByte('{')
		case BadString:
			// Without the newline the string would run on.
			b.WriteString(t.Raw)
			b.WriteByte('\n')
			continue
		default:
			b.WriteString(t.Raw)
			continue
		}
		serialize(b, t.Args)
		switch t.Type {
		case OpenSquare:
			b.WriteByte(']')
		case OpenCurly:
			b.WriteByte('}')
		default:
			b.WriteByte(')')
		}
	}
}

// merges implements the table in the serialization chapter of CSS Syntax.
func merges(a, b *Value) bool {
	name := b.Type == Ident || b.Type == Function || b.Type == URL || b.Type == BadURL
	num := b.Type == Number || b.Type == Percentage || b.Type == Dimension
	switch a.Type {
	case Ident:
		return name || num || b.IsDelim("-") || b.Type == CDC || b.Type == OpenParen
	case AtKeyword, Hash, Dimension:
		return name || num || b.IsDelim("-") || b.Type == CDC
	case Number:
		return name || num || b.IsDelim("%")
	case Delim:
		switch a.Text {
		case "#", "-":
			return name || num || b.IsDelim("-")
		case "@":
			return name || b.IsDelim("-")
		case ".", "+":
			return num
		case "/":
			return b.IsDelim("*")
		}
	}
	return false
}
