package syntax

import (
	"errors"
	"math"
)

// Value is a component value: a preserved token, a function or a simple
// block. Args holds the contents of functions and blocks.
type Value struct {
	Token
	Args []Value
}

// Declaration is a property declaration.
type Declaration struct {
	// Name is the property name. It is lowercase unless it starts with "--".
	Name      string
	Value     []Value
	Important bool
	// Text is the source text of the value, without surrounding whitespace
	// or !important.
	Text string
}

// Rule is an at-rule or a qualified rule.
type Rule struct {
	// At is the lowercase name of an at-rule, or empty for a qualified rule.
	At      string
	Prelude []Value
	// PreludeText is the source text of the prelude, trimmed.
	PreludeText string
	// HasBlock is false for an at-rule that ended with a semicolon.
	HasBlock bool
	Block    []Item
	// BlockText is the source text between the braces.
	BlockText string
}

// Item is a declaration or a rule in a block. One of the fields is set.
type Item struct {
	Decl *Declaration
	Rule *Rule
}

// Errors from the entry points that parse a single construct.
var (
	ErrEmpty   = errors.New("css: empty input")
	ErrInvalid = errors.New("css: invalid syntax")
)

type parser struct {
	src  string
	toks []Token
	pos  []int32
	// match holds, for each opening token, the index of its closing token.
	match    []int32
	i        int
	depth    int
	unclosed bool
}

func newParser(src string) *parser {
	p := &parser{src: Preprocess(src)}
	p.toks, p.pos, p.unclosed = tokenize(p.src)
	p.match = make([]int32, len(p.toks))
	var stack []int32
	for i := range p.toks {
		switch t := p.toks[i].Type; t {
		case OpenCurly, OpenParen, OpenSquare, Function:
			stack = append(stack, int32(i))
		case CloseCurly, CloseParen, CloseSquare:
			if n := len(stack); n > 0 && closer(p.toks[stack[n-1]].Type) == t {
				p.match[stack[n-1]] = int32(i)
				stack = stack[:n-1]
			}
		}
	}
	for _, i := range stack {
		p.match[i] = int32(len(p.toks) - 1)
		p.unclosed = true
	}
	return p
}

func closer(t Type) Type {
	switch t {
	case OpenCurly:
		return CloseCurly
	case OpenSquare:
		return CloseSquare
	}
	return CloseParen
}

func opens(t Type) bool {
	return t == OpenCurly || t == OpenParen || t == OpenSquare || t == Function
}

func (p *parser) eof() int { return len(p.toks) - 1 }

func (p *parser) ws() {
	for p.toks[p.i].Type == Whitespace {
		p.i++
	}
}

// skip returns the index after the component value at i.
func (p *parser) skip(i int) int {
	if opens(p.toks[i].Type) {
		return min(int(p.match[i])+1, p.eof())
	}
	return i + 1
}

// values builds the component values of tokens in [from, to).
func (p *parser) values(from, to, depth int) []Value {
	if from >= to {
		return nil
	}
	n := 0
	for i := from; i < to; i = p.skip(i) {
		n++
	}
	out := make([]Value, 0, n)
	for i := from; i < to; i = p.skip(i) {
		v := Value{Token: p.toks[i]}
		if opens(v.Type) {
			if depth >= MaxDepth {
				v.Token = Token{Type: BadURL, Raw: "url(()"}
			} else {
				v.Args = p.values(i+1, int(p.match[i]), depth+1)
			}
		}
		out = append(out, v)
	}
	return out
}

func (p *parser) trim(from, to int) (int, int) {
	for from < to && p.toks[from].Type == Whitespace {
		from++
	}
	for to > from && p.toks[to-1].Type == Whitespace {
		to--
	}
	return from, to
}

// text returns the source of tokens in [from, to).
func (p *parser) text(from, to int, vals []Value) string {
	if from >= to {
		return ""
	}
	if p.unclosed && to >= p.eof() {
		if vals == nil {
			vals = p.values(from, to, 0)
		}
		return Serialize(vals)
	}
	last := to - 1
	return p.src[p.pos[from] : int(p.pos[last])+len(p.toks[last].Raw)]
}

// declaration consumes a declaration, or returns nil and leaves p.i alone.
func (p *parser) declaration(nested bool) *Declaration {
	i := p.i
	if p.toks[i].Type != Ident {
		return nil
	}
	name := p.toks[i].Text
	for i++; p.toks[i].Type == Whitespace; i++ {
	}
	if p.toks[i].Type != Colon {
		return nil
	}
	i++
	from := i
	curly, other := 0, 0
	for ; i < p.eof(); i = p.skip(i) {
		t := p.toks[i].Type
		if t == Semicolon || nested && t == CloseCurly {
			break
		}
		if t == OpenCurly {
			curly++
		} else if t != Whitespace {
			other++
		}
	}
	custom := len(name) > 1 && name[:2] == "--"
	d := &Declaration{Name: name}
	if !custom {
		d.Name = Lower(name)
	}
	end := i
	from, to := p.trim(from, i)
	if to-from >= 2 && p.toks[to-1].Is("important") {
		j := to - 2
		for j > from && p.toks[j].Type == Whitespace {
			j--
		}
		if p.toks[j].IsDelim("!") {
			d.Important = true
			other -= 2
			from, to = p.trim(from, j)
		}
	}
	if !custom && (curly > 1 || curly == 1 && other > 0) {
		return nil
	}
	d.Value = p.values(from, to, p.depth)
	d.Text = p.text(from, to, d.Value)
	p.i = end
	return d
}

func (p *parser) block(r *Rule) {
	open := p.i
	end := int(p.match[open])
	p.i++
	r.HasBlock = true
	if from, to := p.trim(open+1, end); from < to {
		r.BlockText = p.text(from, to, nil)
	}
	if p.depth < MaxDepth/2 {
		p.depth++
		r.Block = p.contents(end)
		p.depth--
	}
	p.i = min(end+1, p.eof())
}

func (p *parser) atRule(nested bool) *Rule {
	r := &Rule{At: Lower(p.toks[p.i].Text)}
	p.i++
	from := p.i
	for ; ; p.i = p.skip(p.i) {
		t := p.toks[p.i].Type
		if t == EOF || t == Semicolon || t == OpenCurly || nested && t == CloseCurly {
			p.prelude(r, from)
			switch t {
			case Semicolon:
				p.i++
			case OpenCurly:
				p.block(r)
			}
			return r
		}
	}
}

func (p *parser) prelude(r *Rule, from int) {
	r.Prelude = p.values(from, p.i, p.depth)
	a, b := p.trim(from, p.i)
	r.PreludeText = p.text(a, b, nil)
}

func (p *parser) qualified(nested bool) *Rule {
	from := p.i
	i := from
	custom := p.toks[i].Type == Ident && len(p.toks[i].Text) > 1 && p.toks[i].Text[:2] == "--"
	if custom {
		for i++; p.toks[i].Type == Whitespace; i++ {
		}
		custom = p.toks[i].Type == Colon
	}
	for ; ; p.i = p.skip(p.i) {
		switch t := p.toks[p.i].Type; {
		case t == EOF, nested && t == CloseCurly:
			return nil
		case nested && t == Semicolon:
			p.i++
			return nil
		case t == OpenCurly:
			if custom {
				if !nested {
					p.i = p.skip(p.i)
					return nil
				}
				for ; ; p.i = p.skip(p.i) {
					if t := p.toks[p.i].Type; t == EOF || t == CloseCurly {
						return nil
					} else if t == Semicolon {
						p.i++
						return nil
					}
				}
			}
			r := &Rule{}
			p.prelude(r, from)
			p.block(r)
			return r
		}
	}
}

// contents consumes a block's contents up to the token at end.
func (p *parser) contents(end int) []Item {
	var out []Item
	for p.i < end {
		switch p.toks[p.i].Type {
		case Whitespace, Semicolon:
			p.i++
		case CloseCurly:
			// Only reachable at the top level of ParseBlockContents.
			p.i++
		case AtKeyword:
			out = append(out, Item{Rule: p.atRule(true)})
		default:
			if d := p.declaration(true); d != nil {
				out = append(out, Item{Decl: d})
			} else if r := p.qualified(true); r != nil {
				out = append(out, Item{Rule: r})
			}
		}
	}
	return out
}

// ParseStylesheet parses a stylesheet. An @charset rule is dropped.
func ParseStylesheet(src string) []*Rule {
	p := newParser(src)
	var out []*Rule
	for {
		switch p.toks[p.i].Type {
		case EOF:
			return out
		case Whitespace, CDO, CDC:
			p.i++
		case AtKeyword:
			if r := p.atRule(false); r.At != "charset" {
				out = append(out, r)
			}
		default:
			if r := p.qualified(false); r != nil {
				out = append(out, r)
			}
		}
	}
}

// ParseBlockContents parses the contents of a style rule or style attribute.
func ParseBlockContents(src string) []Item {
	p := newParser(src)
	return p.contents(p.eof())
}

// ParseRule parses exactly one rule.
func ParseRule(src string) (*Rule, error) {
	p := newParser(src)
	p.ws()
	var r *Rule
	switch p.toks[p.i].Type {
	case EOF:
		return nil, ErrEmpty
	case AtKeyword:
		r = p.atRule(false)
	default:
		r = p.qualified(false)
	}
	p.ws()
	if r == nil || p.i != p.eof() {
		return nil, ErrInvalid
	}
	return r, nil
}

// ParseDeclaration parses one declaration.
func ParseDeclaration(src string) (*Declaration, error) {
	p := newParser(src)
	p.ws()
	if p.i == p.eof() {
		return nil, ErrEmpty
	}
	if d := p.declaration(false); d != nil {
		return d, nil
	}
	return nil, ErrInvalid
}

// ParseValues parses a list of component values.
func ParseValues(src string) []Value {
	p := newParser(src)
	return p.values(0, p.eof(), 0)
}

// ParseValue parses exactly one component value.
func ParseValue(src string) (Value, error) {
	v := Trim(ParseValues(src))
	switch len(v) {
	case 0:
		return Value{}, ErrEmpty
	case 1:
		return v[0], nil
	}
	return Value{}, ErrInvalid
}

// Trim removes leading and trailing whitespace tokens.
func Trim(v []Value) []Value {
	for len(v) > 0 && v[0].Type == Whitespace {
		v = v[1:]
	}
	for len(v) > 0 && v[len(v)-1].Type == Whitespace {
		v = v[:len(v)-1]
	}
	return v
}

// Split splits v at top-level commas and trims each part. It returns nil when
// v is blank.
func Split(v []Value) [][]Value {
	if len(Trim(v)) == 0 {
		return nil
	}
	var out [][]Value
	start := 0
	for i := range v {
		if v[i].Type == Comma {
			out = append(out, Trim(v[start:i]))
			start = i + 1
		}
	}
	return append(out, Trim(v[start:]))
}

// ValidDeclarationValue reports whether v matches <declaration-value>?, the
// syntax of custom properties.
func ValidDeclarationValue(v []Value) bool {
	for i := range v {
		if v[i].Type == Semicolon || v[i].IsDelim("!") {
			return false
		}
	}
	return ValidAnyValue(v)
}

// ValidAnyValue reports whether v matches <any-value>: it has no bad tokens and
// no unmatched closing brackets.
func ValidAnyValue(v []Value) bool {
	for i := range v {
		switch v[i].Type {
		case BadString, BadURL, CloseParen, CloseSquare, CloseCurly:
			return false
		}
		if !ValidAnyValue(v[i].Args) {
			return false
		}
	}
	return true
}

// AnB is the An+B microsyntax.
type AnB struct{ A, B int }

// Matches reports whether the 1-based index i is in the series.
func (n AnB) Matches(i int) bool {
	if n.A == 0 {
		return i == n.B
	}
	d := i - n.B
	return d%n.A == 0 && d/n.A >= 0
}

func (n AnB) String() string {
	b := FormatNumber(float64(n.B))
	if n.A == 0 {
		return b
	}
	var a string
	switch n.A {
	case 1:
		a = "n"
	case -1:
		a = "-n"
	default:
		a = FormatNumber(float64(n.A)) + "n"
	}
	switch {
	case n.B == 0:
		return a
	case n.B > 0:
		return a + "+" + b
	}
	return a + b
}

// ParseAnB parses An+B, "odd" or "even".
func ParseAnB(v []Value) (AnB, bool) {
	v = Trim(v)
	if len(v) == 1 {
		switch {
		case v[0].Is("odd"):
			return AnB{2, 1}, true
		case v[0].Is("even"):
			return AnB{2, 0}, true
		}
	}
	// Rebuild the text from unescaped tokens. A NUL marks the places where
	// two tokens were adjacent but may not form one.
	var s []byte
	for i := range v {
		t := &v[i].Token
		switch t.Type {
		case Whitespace:
			s = append(s, ' ')
		case Number:
			s = append(s, t.Raw...)
		case Dimension:
			if !t.Integer {
				return AnB{}, false
			}
			j := 0
			for j < len(t.Raw) && (isDigit(t.Raw[j]) || j == 0 && !isDigit(t.Raw[j])) {
				j++
			}
			s = append(s, t.Raw[:j]...)
			s = append(s, Lower(t.Text)...)
		case Ident:
			if i > 0 && !v[i-1].IsDelim("+") && v[i-1].Type != Whitespace {
				return AnB{}, false
			}
			s = append(s, Lower(t.Text)...)
		case Delim:
			s = append(s, t.Text...)
		default:
			return AnB{}, false
		}
	}
	return parseAnB(string(s))
}

func parseAnB(s string) (AnB, bool) {
	i := 0
	sign := func() (int, bool) {
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
			if s[i-1] == '-' {
				return -1, true
			}
			return 1, true
		}
		return 1, false
	}
	digits := func() (int, bool) {
		start, n := i, 0
		for ; i < len(s) && isDigit(s[i]); i++ {
			if n < math.MaxInt32 {
				n = min(n*10+int(s[i]-'0'), math.MaxInt32)
			}
		}
		return n, i > start
	}
	sg, _ := sign()
	n, ok := digits()
	if i == len(s) {
		return AnB{0, sg * n}, ok
	}
	if !ok {
		n = 1
	}
	if s[i] != 'n' {
		return AnB{}, false
	}
	i++
	a := sg * n
	space := func() {
		for i < len(s) && s[i] == ' ' {
			i++
		}
	}
	space()
	if i == len(s) {
		return AnB{a, 0}, true
	}
	sg, ok = sign()
	if !ok {
		return AnB{}, false
	}
	space()
	n, ok = digits()
	return AnB{a, sg * n}, ok && i == len(s)
}
