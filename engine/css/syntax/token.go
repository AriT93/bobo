// Package syntax implements the CSS Syntax Level 3 tokenizer and parser.
//
// The parser never fails on a stylesheet: it recovers from errors the way the
// specification describes. Blocks nested deeper than MaxDepth become bad
// tokens, so hostile input cannot exhaust the stack.
package syntax

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxDepth is the deepest block nesting the parser keeps.
const MaxDepth = 256

// Type is a token or component value type.
type Type uint8

// Token types. A Value whose type is Function, OpenParen, OpenSquare or
// OpenCurly is a function or a simple block.
const (
	EOF Type = iota
	Ident
	Function
	AtKeyword
	Hash
	String
	BadString
	URL
	BadURL
	Delim
	Number
	Percentage
	Dimension
	Whitespace
	CDO
	CDC
	Colon
	Semicolon
	Comma
	OpenSquare
	CloseSquare
	OpenParen
	CloseParen
	OpenCurly
	CloseCurly
)

// Token is one CSS token.
type Token struct {
	Type Type
	// Integer is set on numeric tokens written without a fraction or
	// exponent.
	Integer bool
	// ID is set on hash tokens whose value is an identifier.
	ID bool
	// Signed is set on numeric tokens with an explicit sign.
	Signed bool
	// Num is the value of a numeric token.
	Num float64
	// Text is the unescaped name, string, URL, delimiter or unit.
	Text string
	// Raw is the source text of the token.
	Raw string
}

// Is reports whether t is an identifier equal to name, ignoring ASCII case.
func (t *Token) Is(name string) bool { return t.Type == Ident && EqualFold(t.Text, name) }

// IsDelim reports whether t is the delimiter c.
func (t *Token) IsDelim(c string) bool { return t.Type == Delim && t.Text == c }

// Preprocess normalizes newlines and replaces NUL and invalid code points.
func Preprocess(s string) string {
	if utf8.ValidString(s) && !strings.ContainsAny(s, "\r\f\x00") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			i++
			switch c {
			case '\r':
				if i < len(s) && s[i] == '\n' {
					i++
				}
				b.WriteByte('\n')
			case '\f':
				b.WriteByte('\n')
			case 0:
				b.WriteRune(utf8.RuneError)
			default:
				b.WriteByte(c)
			}
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		i += n
	}
	return b.String()
}

type lexer struct {
	s string
	i int
	// unclosed is set when the input ended inside a string, URL, escape or
	// block.
	unclosed bool
}

func (l *lexer) at(n int) byte {
	if l.i+n < len(l.s) {
		return l.s[l.i+n]
	}
	return 0
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isHex(c byte) bool {
	return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

// The narrowed non-ASCII set is from the 2023 revision of the specification.
func nonASCIIIdent(r rune) bool {
	switch {
	case r == 0xB7, r >= 0xC0 && r <= 0xD6, r >= 0xD8 && r <= 0xF6, r >= 0xF8 && r <= 0x37D,
		r >= 0x37F && r <= 0x1FFF, r == 0x200C, r == 0x200D, r == 0x203F, r == 0x2040,
		r >= 0x2070 && r <= 0x218F, r >= 0x2C00 && r <= 0x2FEF, r >= 0x3001 && r <= 0xD7FF,
		r >= 0xF900 && r <= 0xFDCF, r >= 0xFDF0 && r <= 0xFFFD, r >= 0x10000:
		return true
	}
	return false
}

// identLen returns the length of the identifier code point at offset i, or 0.
func (l *lexer) identLen(i int, start bool) int {
	if i >= len(l.s) {
		return 0
	}
	c := l.s[i]
	if c < utf8.RuneSelf {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || !start && (isDigit(c) || c == '-') {
			return 1
		}
		return 0
	}
	r, n := utf8.DecodeRuneInString(l.s[i:])
	if nonASCIIIdent(r) {
		return n
	}
	return 0
}

func (l *lexer) escapeAt(i int) bool {
	return i < len(l.s) && l.s[i] == '\\' && (i+1 >= len(l.s) || l.s[i+1] != '\n')
}

func (l *lexer) identAt(i int) bool {
	if i < len(l.s) && l.s[i] == '-' {
		return i+1 < len(l.s) && l.s[i+1] == '-' || l.identLen(i+1, true) > 0 || i+1 < len(l.s) && l.escapeAt(i+1)
	}
	return l.identLen(i, true) > 0 || l.escapeAt(i)
}

func (l *lexer) numberAt(i int) bool {
	at := func(n int) byte {
		if i+n < len(l.s) {
			return l.s[i+n]
		}
		return 0
	}
	if at(0) == '+' || at(0) == '-' {
		i++
	}
	return isDigit(at(0)) || at(0) == '.' && isDigit(at(1))
}

// escape consumes an escape after the backslash.
func (l *lexer) escape(b *strings.Builder) {
	if l.i >= len(l.s) {
		l.unclosed = true
		b.WriteRune(utf8.RuneError)
		return
	}
	if !isHex(l.s[l.i]) {
		_, n := utf8.DecodeRuneInString(l.s[l.i:])
		b.WriteString(l.s[l.i : l.i+n])
		l.i += n
		return
	}
	start := l.i
	for l.i < len(l.s) && l.i-start < 6 && isHex(l.s[l.i]) {
		l.i++
	}
	n, _ := strconv.ParseUint(l.s[start:l.i], 16, 32)
	if isSpace(l.at(0)) {
		l.i++
	}
	if n == 0 || n > utf8.MaxRune || n >= 0xD800 && n <= 0xDFFF {
		n = utf8.RuneError
	}
	b.WriteRune(rune(n))
}

func (l *lexer) name() string {
	start := l.i
	for {
		n := l.identLen(l.i, false)
		if n == 0 {
			break
		}
		l.i += n
	}
	if !l.escapeAt(l.i) {
		return l.s[start:l.i]
	}
	var b strings.Builder
	b.WriteString(l.s[start:l.i])
	for {
		if n := l.identLen(l.i, false); n > 0 {
			b.WriteString(l.s[l.i : l.i+n])
			l.i += n
		} else if l.escapeAt(l.i) {
			l.i++
			l.escape(&b)
		} else {
			return b.String()
		}
	}
}

func (l *lexer) comments() {
	for l.at(0) == '/' && l.at(1) == '*' {
		end := strings.Index(l.s[l.i+2:], "*/")
		if end < 0 {
			l.i = len(l.s)
			return
		}
		l.i += end + 4
	}
}

// next consumes one token.
func (l *lexer) next() Token {
	start := l.i
	unclosed := l.unclosed
	l.unclosed = false
	t := l.scan()
	t.Raw = l.s[start:l.i]
	if l.unclosed {
		// The source text is not self-contained, so use a closed form.
		t.Raw = canonical(&t)
	}
	l.unclosed = l.unclosed || unclosed
	return t
}

func (l *lexer) scan() Token {
	if l.i >= len(l.s) {
		return Token{Type: EOF}
	}
	c := l.s[l.i]
	delim := func() Token {
		_, n := utf8.DecodeRuneInString(l.s[l.i:])
		l.i += n
		return Token{Type: Delim, Text: l.s[l.i-n : l.i]}
	}
	single := func(t Type) Token {
		l.i++
		return Token{Type: t}
	}
	switch {
	case isSpace(c):
		for isSpace(l.at(0)) {
			l.i++
		}
		return Token{Type: Whitespace}
	case c == '"' || c == '\'':
		return l.str(c)
	case c == '#':
		if l.identLen(l.i+1, false) > 0 || l.i+1 < len(l.s) && l.escapeAt(l.i+1) {
			id := l.identAt(l.i + 1)
			l.i++
			return Token{Type: Hash, ID: id, Text: l.name()}
		}
		return delim()
	case c == '(':
		return single(OpenParen)
	case c == ')':
		return single(CloseParen)
	case c == '[':
		return single(OpenSquare)
	case c == ']':
		return single(CloseSquare)
	case c == '{':
		return single(OpenCurly)
	case c == '}':
		return single(CloseCurly)
	case c == ',':
		return single(Comma)
	case c == ':':
		return single(Colon)
	case c == ';':
		return single(Semicolon)
	case c == '+' || c == '.' || isDigit(c):
		if l.numberAt(l.i) {
			return l.numeric()
		}
		return delim()
	case c == '-':
		if l.numberAt(l.i) {
			return l.numeric()
		}
		if l.at(1) == '-' && l.at(2) == '>' {
			l.i += 3
			return Token{Type: CDC}
		}
		if l.identAt(l.i) {
			return l.identLike()
		}
		return delim()
	case c == '<':
		if strings.HasPrefix(l.s[l.i:], "<!--") {
			l.i += 4
			return Token{Type: CDO}
		}
		return delim()
	case c == '@':
		if l.identAt(l.i + 1) {
			l.i++
			return Token{Type: AtKeyword, Text: l.name()}
		}
		return delim()
	case l.identAt(l.i):
		return l.identLike()
	}
	return delim()
}

func (l *lexer) str(quote byte) Token {
	l.i++
	start := l.i
	var b strings.Builder
	plain := true
	for {
		if l.i >= len(l.s) {
			l.unclosed = true
			break
		}
		c := l.s[l.i]
		if c == quote {
			break
		}
		if c == '\n' {
			return Token{Type: BadString}
		}
		if c != '\\' {
			if !plain {
				b.WriteByte(c)
			}
			l.i++
			continue
		}
		if plain {
			plain = false
			b.WriteString(l.s[start:l.i])
		}
		l.i++
		if l.i >= len(l.s) {
			continue
		}
		if l.s[l.i] == '\n' {
			l.i++
			continue
		}
		l.escape(&b)
	}
	text := b.String()
	if plain {
		text = l.s[start:l.i]
	}
	if l.i < len(l.s) {
		l.i++
	}
	return Token{Type: String, Text: text}
}

func (l *lexer) numeric() Token {
	start := l.i
	t := Token{Type: Number, Integer: true}
	if c := l.at(0); c == '+' || c == '-' {
		t.Signed = true
		l.i++
	}
	for isDigit(l.at(0)) {
		l.i++
	}
	if l.at(0) == '.' && isDigit(l.at(1)) {
		t.Integer = false
		l.i++
		for isDigit(l.at(0)) {
			l.i++
		}
	}
	if c := l.at(0); c == 'e' || c == 'E' {
		n := 1
		if d := l.at(1); d == '+' || d == '-' {
			n = 2
		}
		if isDigit(l.at(n)) {
			t.Integer = false
			l.i += n
			for isDigit(l.at(0)) {
				l.i++
			}
		}
	}
	// A range error still returns the nearest value, which is what we want.
	t.Num, _ = strconv.ParseFloat(l.s[start:l.i], 64)
	if math.IsInf(t.Num, 0) {
		t.Num = math.Copysign(math.MaxFloat64, t.Num)
	}
	if l.at(0) == '%' {
		l.i++
		t.Type = Percentage
	} else if l.identAt(l.i) {
		t.Type = Dimension
		t.Text = l.name()
	}
	return t
}

func (l *lexer) identLike() Token {
	name := l.name()
	if l.at(0) != '(' {
		return Token{Type: Ident, Text: name}
	}
	l.i++
	if !EqualFold(name, "url") {
		return Token{Type: Function, Text: name}
	}
	i := l.i
	for i < len(l.s) && isSpace(l.s[i]) {
		i++
	}
	if i < len(l.s) && (l.s[i] == '"' || l.s[i] == '\'') {
		return Token{Type: Function, Text: name}
	}
	l.i = i
	return l.url()
}

func (l *lexer) url() Token {
	var b strings.Builder
	for {
		if l.i >= len(l.s) {
			l.unclosed = true
			return Token{Type: URL, Text: b.String()}
		}
		c := l.s[l.i]
		switch {
		case c == ')':
			l.i++
			return Token{Type: URL, Text: b.String()}
		case isSpace(c):
			for isSpace(l.at(0)) {
				l.i++
			}
			if l.i < len(l.s) && l.s[l.i] != ')' {
				return l.badURL()
			}
		case c == '"' || c == '\'' || c == '(' || c < 0x20 || c == 0x7F:
			return l.badURL()
		case c == '\\':
			if !l.escapeAt(l.i) {
				return l.badURL()
			}
			l.i++
			l.escape(&b)
		default:
			b.WriteByte(c)
			l.i++
		}
	}
}

func (l *lexer) badURL() Token {
	for l.i < len(l.s) {
		if l.s[l.i] == ')' {
			l.i++
			return Token{Type: BadURL}
		}
		if l.escapeAt(l.i) {
			l.i++
			var b strings.Builder
			l.escape(&b)
			continue
		}
		l.i++
	}
	l.unclosed = true
	return Token{Type: BadURL}
}

// tokenize returns the tokens of s, their offsets, and whether the input
// ended inside a token. The last token is EOF.
func tokenize(s string) (toks []Token, pos []int32, unclosed bool) {
	l := lexer{s: s}
	toks = make([]Token, 0, len(s)/5+2)
	pos = make([]int32, 0, len(s)/5+2)
	for {
		l.comments()
		pos = append(pos, int32(l.i))
		t := l.next()
		toks = append(toks, t)
		if t.Type == EOF {
			return toks, pos, l.unclosed
		}
	}
}

// Tokenize returns the tokens of s without the final EOF.
func Tokenize(s string) []Token {
	toks, _, _ := tokenize(Preprocess(s))
	return toks[:len(toks)-1]
}

// EqualFold compares two strings ignoring ASCII case only.
func EqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x == y {
			continue
		}
		if x|0x20 != y|0x20 || x|0x20 < 'a' || x|0x20 > 'z' {
			return false
		}
	}
	return true
}

// Lower returns s with ASCII letters lowercased.
func Lower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for ; i < len(b); i++ {
				if b[i] >= 'A' && b[i] <= 'Z' {
					b[i] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}
