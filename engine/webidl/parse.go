// Package webidl parses Web IDL and generates Go bindings for package js.
package webidl

import (
	"fmt"
	"slices"
	"strings"
)

// Definition is a top-level statement.
type Definition struct {
	Pos     Pos
	Kind    string // interface, mixin, callback interface, dictionary, enum, typedef, callback, namespace, includes
	Name    string
	Partial bool
	Parent  string // of an interface or dictionary, or the mixin of includes
	Ext     []Ext
	Members []*Member
	Values  []string // of an enum
	Type    *Type    // of a typedef, or the result of a callback
	Args    []*Arg   // of a callback
}

// Member is a member of an interface, mixin or dictionary.
type Member struct {
	Pos      Pos
	Kind     string // attribute, operation, constructor, const, field, iterable, async iterable, maplike, setlike, stringifier
	Name     string
	Ext      []Ext
	Type     *Type
	Key      *Type // of an iterable with pairs, or maplike
	Args     []*Arg
	Special  string // getter, setter, deleter or stringifier
	Static   bool
	ReadOnly bool
	Inherit  bool
	Required bool
	Value    *Value // of a const, or the default of a field
	exposure []string
	secure   bool
	home     *Definition // the partial or mixin it comes from, or nil
}

// Arg is an argument.
type Arg struct {
	Name     string
	Ext      []Ext
	Type     *Type
	Optional bool
	Variadic bool
	Default  *Value
}

// Type is a type. Name is a basic type, a parameterized type, "union" or the
// name of a definition.
type Type struct {
	Pos      Pos
	Name     string
	Params   []*Type
	Nullable bool
	Ext      []Ext
}

// Ext is an extended attribute. Values holds the identifiers, strings or
// numbers after "=".
type Ext struct {
	Name    string
	Values  []string
	HasArgs bool
	Args    []*Arg
}

// Value is a constant or a default value.
type Value struct {
	Kind string // number, string, boolean, null, undefined, [] or {}
	Text string
}

// Pos is a place in a source file.
type Pos struct {
	File string
	Line int
}

func (p Pos) errorf(format string, args ...any) error {
	return &Error{p, fmt.Sprintf(format, args...)}
}

// Error is a problem in an IDL file.
type Error struct {
	Pos     Pos
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("%s:%d: %s", e.Pos.File, e.Pos.Line, e.Message) }

type token struct {
	kind byte // i identifier, n number, s string, p punctuation, 0 end
	text string
	line int
}

const maxNesting = 50

type parser struct {
	file  string
	toks  []token
	at    int
	depth int
}

// Parse reads the definitions of one file.
func Parse(file, src string) (defs []*Definition, err error) {
	p := &parser{file: file}
	defer func() {
		if e := recover(); e != nil {
			perr, ok := e.(*Error)
			if !ok {
				panic(e)
			}
			defs, err = nil, perr
		}
	}()
	p.scan(src)
	for p.tok().kind != 0 {
		defs = append(defs, p.definition())
	}
	return defs, nil
}

func (p *parser) fail(line int, format string, args ...any) {
	panic(Pos{p.file, line}.errorf(format, args...))
}

func isAlpha(c byte) bool { return c|32 >= 'a' && c|32 <= 'z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (p *parser) scan(src string) {
	line := 1
	for i := 0; i < len(src); {
		start, c := i, src[i]
		add := func(kind byte) { p.toks = append(p.toks, token{kind, src[start:i], line}) }
		rest := src[i:]
		signed := c == '-' && len(rest) > 1
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(rest, "//"):
			n := strings.IndexByte(rest, '\n')
			if n < 0 {
				n = len(rest)
			}
			i += n
		case strings.HasPrefix(rest, "/*"):
			n := strings.Index(rest[2:], "*/")
			if n < 0 {
				p.fail(line, "comment does not end")
			}
			line += strings.Count(rest[:n+4], "\n")
			i += n + 4
		case c == '"':
			n := strings.IndexByte(rest[1:], '"')
			if n < 0 {
				p.fail(line, "string does not end")
			}
			text := rest[1 : n+1]
			p.toks = append(p.toks, token{'s', text, line})
			line += strings.Count(text, "\n")
			i += n + 2
		case isDigit(c) || signed && (isDigit(rest[1]) || rest[1] == '.') || c == '.' && len(rest) > 1 && isDigit(rest[1]):
			for i++; i < len(src) && (isDigit(src[i]) || isAlpha(src[i]) || src[i] == '.' ||
				(src[i] == '-' || src[i] == '+') && src[i-1]|32 == 'e' && !strings.Contains(strings.ToLower(src[start:i]), "x")); {
				i++
			}
			if _, _, ok := number(src[start:i]); !ok {
				p.fail(line, "bad number %q", src[start:i])
			}
			add('n')
		case isAlpha(c) || c == '_' || signed && isAlpha(rest[1]):
			for i++; i < len(src) && (isAlpha(src[i]) || isDigit(src[i]) || src[i] == '_' || src[i] == '-'); {
				i++
			}
			add('i')
			if src[start:i] == "-Infinity" {
				p.toks[len(p.toks)-1].kind = 'n'
			}
		case strings.HasPrefix(rest, "..."):
			i += 3
			add('p')
		case strings.IndexByte("(){}[]<>,;:=?*", c) >= 0:
			i++
			add('p')
		default:
			p.fail(line, "unexpected character %q", []rune(rest)[0])
		}
	}
	p.toks = append(p.toks, token{0, "end of file", line})
}

func (p *parser) tok() token { return p.toks[p.at] }

func (p *parser) next() token {
	t := p.toks[p.at]
	if t.kind != 0 {
		p.at++
	}
	return t
}

func (p *parser) pos() Pos { return Pos{p.file, p.tok().line} }

// is tells whether the next tokens are these. Strings never match.
func (p *parser) is(texts ...string) bool {
	for i, s := range texts {
		if p.at+i >= len(p.toks) || p.toks[p.at+i].text != s || p.toks[p.at+i].kind == 's' || p.toks[p.at+i].kind == 0 {
			return false
		}
	}
	return true
}

func (p *parser) accept(texts ...string) bool {
	if !p.is(texts...) {
		return false
	}
	p.at += len(texts)
	return true
}

func (p *parser) expect(s string) {
	if !p.accept(s) {
		p.fail(p.tok().line, "expected %q, got %q", s, p.tok().text)
	}
}

// Words that cannot be a name without an underscore before them.
var reserved = strings.Fields(`any async_iterable attribute bigint boolean byte ByteString callback const constructor deleter
	dictionary DOMString double enum false float FrozenArray getter includes inherit interface iterable long maplike mixin
	namespace null object ObservableArray octet optional or partial Promise readonly record required sequence setlike setter
	short static stringifier symbol true typedef undefined unrestricted unsigned USVString Infinity NaN`)

// Those that can name an argument, attribute or operation all the same.
var softNames = strings.Fields(`async_iterable attribute callback const constructor deleter dictionary enum getter includes inherit
	interface iterable maplike mixin namespace partial readonly required setlike setter static stringifier typedef unrestricted`)

func (p *parser) name(soft bool) string {
	t := p.next()
	if t.kind != 'i' || slices.Contains(reserved, t.text) && !(soft && slices.Contains(softNames, t.text)) {
		p.fail(t.line, "expected a name, got %q", t.text)
	}
	s := strings.TrimPrefix(t.text, "_")
	if s == "" || !isAlpha(s[0]) || strings.Contains(s, "-") {
		p.fail(t.line, "%q is not a supported name", t.text)
	}
	return s
}

func (p *parser) exts() []Ext {
	var list []Ext
	if !p.accept("[") {
		return nil
	}
	for {
		e := Ext{Name: p.name(true)}
		if p.accept("=") {
			switch t := p.next(); {
			case t.text == "(" && t.kind == 'p':
				for {
					e.Values = append(e.Values, p.next().text)
					if !p.accept(",") {
						break
					}
				}
				p.expect(")")
			case t.kind == 'i' || t.kind == 's' || t.kind == 'n' || t.text == "*":
				e.Values = []string{t.text}
			default:
				p.fail(t.line, "unexpected %q", t.text)
			}
		}
		if p.is("(") {
			e.Args = p.args()
			e.HasArgs = true
		}
		list = append(list, e)
		if !p.accept(",") {
			break
		}
	}
	p.expect("]")
	return list
}

func (p *parser) definition() *Definition {
	d := &Definition{Ext: p.exts(), Pos: p.pos()}
	d.Partial = p.accept("partial")
	word := p.tok().text
	switch {
	case p.accept("callback", "interface"):
		d.Kind = "callback interface"
		d.Name = p.name(false)
		p.body(d, p.member)
	case p.accept("callback"):
		if p.is("constructor") {
			p.fail(p.tok().line, "constructor callbacks are not supported")
		}
		d.Kind = "callback"
		d.Name = p.name(false)
		p.expect("=")
		d.Type = p.typ()
		d.Args = p.args()
	case p.accept("interface", "mixin"):
		d.Kind = "mixin"
		d.Name = p.name(false)
		p.body(d, p.member)
	case p.accept("interface"), p.accept("namespace"):
		d.Kind = word
		d.Name = p.name(false)
		if word == "interface" && !d.Partial && p.accept(":") {
			d.Parent = p.name(false)
		}
		p.body(d, p.member)
	case p.accept("dictionary"):
		d.Kind = "dictionary"
		d.Name = p.name(false)
		if !d.Partial && p.accept(":") {
			d.Parent = p.name(false)
		}
		p.body(d, p.field)
	case p.accept("enum"):
		d.Kind = "enum"
		d.Name = p.name(false)
		p.expect("{")
		for !p.accept("}") {
			t := p.next()
			if t.kind != 's' {
				p.fail(t.line, "expected a string, got %q", t.text)
			}
			if slices.Contains(d.Values, t.text) {
				p.fail(t.line, "value %q appears twice", t.text)
			}
			d.Values = append(d.Values, t.text)
			if !p.accept(",") && !p.is("}") {
				p.expect(",")
			}
		}
		if len(d.Values) == 0 {
			p.fail(d.Pos.Line, "enum %s has no values", d.Name)
		}
	case p.accept("typedef"):
		d.Kind = "typedef"
		d.Type = p.typ()
		d.Name = p.name(false)
	default:
		d.Kind = "includes"
		d.Name = p.name(false)
		p.expect("includes")
		d.Parent = p.name(false)
	}
	if d.Partial && !slices.Contains([]string{"interface", "mixin", "dictionary", "namespace"}, d.Kind) {
		p.fail(d.Pos.Line, "a %s cannot be partial", d.Kind)
	}
	p.expect(";")
	return d
}

func (p *parser) body(d *Definition, member func() *Member) {
	p.expect("{")
	for !p.accept("}") {
		pos := p.pos()
		ext := p.exts()
		m := member()
		m.Pos, m.Ext = pos, ext
		p.expect(";")
		d.Members = append(d.Members, m)
	}
}

func (p *parser) field() *Member {
	m := &Member{Kind: "field", Required: p.accept("required")}
	m.Type = p.typ()
	m.Name = p.name(false)
	if p.accept("=") {
		if m.Required {
			p.fail(p.tok().line, "a required member cannot have a default")
		}
		m.Value = p.value(true)
	}
	return m
}

func (p *parser) member() *Member {
	m := &Member{}
	switch {
	case p.accept("const"):
		m.Kind = "const"
		m.Type = p.typ()
		m.Name = p.name(false)
		p.expect("=")
		m.Value = p.value(false)
		return m
	case p.accept("constructor"):
		m.Kind = "constructor"
		m.Args = p.args()
		return m
	case p.accept("stringifier"):
		if p.is(";") {
			m.Kind = "stringifier"
			return m
		}
		m.Special = "stringifier"
	case p.is("getter"), p.is("setter"), p.is("deleter"):
		m.Special = p.next().text
	case p.accept("static"):
		m.Static = true
	case p.accept("inherit"):
		m.Inherit = true
	}
	m.ReadOnly = p.accept("readonly")
	kind := p.tok().text
	switch {
	case p.accept("attribute"):
		m.Kind = "attribute"
		m.Type = p.typ()
		m.Name = p.name(true)
		return m
	case p.accept("async_iterable"):
		m.Kind = "async iterable"
	case p.accept("iterable"), p.accept("maplike"), p.accept("setlike"):
		m.Kind = kind
	default:
		if m.ReadOnly || m.Inherit {
			p.fail(p.tok().line, "expected an attribute, got %q", kind)
		}
		m.Kind = "operation"
		m.Type = p.typ()
		if !p.is("(") {
			m.Name = p.name(true)
		} else if m.Special == "" {
			p.fail(p.tok().line, "the operation has no name")
		}
		m.Args = p.args()
		return m
	}
	if m.Static || m.Inherit || m.Special != "" || m.ReadOnly && kind == "iterable" {
		p.fail(p.tok().line, "unexpected %q", kind)
	}
	p.expect("<")
	m.Type = p.typ()
	if kind != "setlike" && p.accept(",") {
		m.Key, m.Type = m.Type, p.typ()
	}
	if kind == "maplike" && m.Key == nil {
		p.fail(p.tok().line, "maplike needs two types")
	}
	p.expect(">")
	if m.Kind == "async iterable" && p.is("(") {
		m.Args = p.args()
	}
	return m
}

func (p *parser) args() []*Arg {
	p.expect("(")
	var list []*Arg
	for !p.accept(")") {
		if len(list) > 0 {
			p.expect(",")
		}
		line := p.tok().line
		a := &Arg{Ext: p.exts()}
		a.Optional = p.accept("optional")
		a.Type = p.typ()
		a.Variadic = p.accept("...")
		a.Name = p.name(true)
		if a.Optional && p.accept("=") {
			a.Default = p.value(true)
		}
		if n := len(list); n > 0 && list[n-1].Variadic || a.Variadic && a.Optional {
			p.fail(line, "argument %s cannot come here", a.Name)
		}
		list = append(list, a)
	}
	return list
}

func (p *parser) value(isDefault bool) *Value {
	t := p.next()
	switch {
	case t.kind == 'n':
		return &Value{"number", t.text}
	case t.kind == 'i' && (t.text == "Infinity" || t.text == "NaN"):
		return &Value{"number", t.text}
	case t.kind == 'i' && (t.text == "true" || t.text == "false"):
		return &Value{"boolean", t.text}
	case !isDefault:
	case t.kind == 's':
		return &Value{"string", t.text}
	case t.kind == 'i' && (t.text == "null" || t.text == "undefined"):
		return &Value{t.text, t.text}
	case t.kind == 'p' && t.text == "[" && p.accept("]"):
		return &Value{"[]", "[]"}
	case t.kind == 'p' && t.text == "{" && p.accept("}"):
		return &Value{"{}", "{}"}
	}
	p.fail(t.line, "bad value %q", t.text)
	return nil
}

// Basic types of one word.
var basic = strings.Fields(`any undefined boolean byte octet short long float double bigint DOMString ByteString USVString
	object symbol`)

// The number of parameters of parameterized types.
var generic = map[string]int{"sequence": 1, "async_sequence": 1, "FrozenArray": 1, "ObservableArray": 1, "Promise": 1, "record": 2}

func (p *parser) typ() *Type {
	if p.depth++; p.depth > maxNesting {
		p.fail(p.tok().line, "type is nested too deeply")
	}
	defer func() { p.depth-- }()
	t := &Type{Ext: p.exts(), Pos: p.pos()}
	word := p.tok().text
	switch {
	case p.accept("("):
		t.Name = "union"
		for {
			t.Params = append(t.Params, p.typ())
			if !p.accept("or") {
				break
			}
		}
		p.expect(")")
		if len(t.Params) < 2 {
			p.fail(t.Pos.Line, "a union needs two types")
		}
	case p.tok().kind == 'i' && generic[word] > 0:
		p.next()
		t.Name = word
		p.expect("<")
		for i := range generic[word] {
			if i > 0 {
				p.expect(",")
			}
			t.Params = append(t.Params, p.typ())
		}
		p.expect(">")
	case p.accept("unsigned"):
		if !p.is("short") && !p.is("long") {
			p.fail(p.tok().line, "expected an integer type, got %q", p.tok().text)
		}
		t.Name = "unsigned " + p.next().text
	case p.accept("unrestricted"):
		if !p.is("float") && !p.is("double") {
			p.fail(p.tok().line, "expected float or double, got %q", p.tok().text)
		}
		t.Name = "unrestricted " + p.next().text
	case p.tok().kind == 'i' && slices.Contains(basic, word):
		p.next()
		t.Name = word
	default:
		t.Name = p.name(false)
	}
	if strings.HasSuffix(t.Name, "long") && p.accept("long") {
		t.Name += " long"
	}
	t.Nullable = p.accept("?")
	return t
}
