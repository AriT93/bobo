// Package property holds the CSS properties: their names, grammars, initial
// values, parsing, computed values and serialization.
package property

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// Kind is the type of one item of a value.
type Kind uint8

// Item kinds.
const (
	Keyword Kind = iota
	Ident        // a custom identifier, case kept
	Number
	Percentage
	Dimension
	String
	URL
	ColorValue
	MathValue
	Function
	Comma
	Slash
	// Brackets holds grid line names.
	Brackets
	// capture marks the part of a shorthand that belongs to one longhand.
	capture
)

// Item is one part of a parsed value.
type Item struct {
	Kind Kind
	// Str is the keyword, identifier, string, URL, function name or unit.
	Str  string
	Num  float64
	Args Value
	// Color is set for ColorValue.
	Color *Color
	// Math is set for MathValue.
	Math *Math
}

// Value is a parsed or computed value. Values are immutable.
type Value []Item

// Kw returns a value holding one keyword.
func Kw(s string) Value { return Value{{Kind: Keyword, Str: s}} }

// Px returns a length in pixels.
func Px(n float64) Value { return Value{{Kind: Dimension, Str: "px", Num: n}} }

// Keyword returns the keyword of a value made of one keyword, or "".
func (v Value) Keyword() string {
	if len(v) == 1 && v[0].Kind == Keyword {
		return v[0].Str
	}
	return ""
}

// Pixels returns the length of a value made of one pixel length or zero.
func (v Value) Pixels() (float64, bool) {
	if len(v) == 1 && (v[0].Kind == Dimension && v[0].Str == "px" || v[0].Kind == Number && v[0].Num == 0) {
		return v[0].Num, true
	}
	return 0, false
}

// String serializes v per CSSOM.
func (v Value) String() string {
	var b strings.Builder
	v.write(&b)
	return b.String()
}

func (v Value) write(b *strings.Builder) {
	for i := range v {
		it := &v[i]
		if i > 0 && it.Kind != Comma {
			b.WriteByte(' ')
		}
		switch it.Kind {
		case Keyword:
			b.WriteString(it.Str)
		case Ident:
			b.WriteString(syntax.SerializeIdent(it.Str))
		case Number:
			b.WriteString(syntax.FormatNumber(it.Num))
		case Percentage:
			b.WriteString(syntax.FormatNumber(it.Num) + "%")
		case Dimension:
			b.WriteString(syntax.FormatNumber(it.Num) + it.Str)
		case String:
			b.WriteString(syntax.SerializeString(it.Str))
		case URL:
			b.WriteString(syntax.SerializeURL(it.Str))
		case ColorValue:
			b.WriteString(it.Color.String())
		case MathValue:
			b.WriteString(it.Math.String())
		case Function:
			b.WriteString(it.Str + "(")
			it.Args.write(b)
			b.WriteByte(')')
		case Comma:
			b.WriteByte(',')
		case Slash:
			b.WriteByte('/')
		case Brackets:
			b.WriteByte('[')
			it.Args.write(b)
			b.WriteByte(']')
		case capture:
			it.Args.write(b)
		}
	}
}

// Equal reports whether two values serialize the same.
func (v Value) Equal(w Value) bool { return v.String() == w.String() }

// split cuts v at top-level commas.
func (v Value) split() []Value {
	var out []Value
	start := 0
	for i := range v {
		if v[i].Kind == Comma {
			out = append(out, v[start:i])
			start = i + 1
		}
	}
	return append(out, v[start:])
}

func join(parts []Value) Value {
	var out Value
	for i, p := range parts {
		if i > 0 {
			out = append(out, Item{Kind: Comma})
		}
		out = append(out, p...)
	}
	return out
}

// flat removes capture markers.
func flat(v Value) Value {
	out := make(Value, 0, len(v))
	for _, it := range v {
		switch it.Kind {
		case capture:
			out = append(out, flat(it.Args)...)
			continue
		case Function, Brackets:
			it.Args = flat(it.Args)
		}
		out = append(out, it)
	}
	return out
}
