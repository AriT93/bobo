package property

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// ID identifies a longhand property. IDs are small and dense.
type ID uint16

// Property describes a longhand or a shorthand.
type Property struct {
	Name string
	// ID is only meaningful for longhands.
	ID        ID
	Inherited bool
	// List is set for comma separated lists.
	List bool
	// Longhands is set for shorthands.
	Longhands []ID
	kind      string
	quirk     uint8 // 1 lengths, 2 colors
	initial   string
	grammar   string

	once     sync.Once
	compiled *node
	initVal  Value
}

var (
	byName    = map[string]*Property{}
	longhands []*Property
)

func init() {
	for _, line := range strings.Split(longhandTable, "\n") {
		f := strings.SplitN(line, "|", 4)
		if len(f) < 4 {
			continue
		}
		p := &Property{Name: f[0], ID: ID(len(longhands)), initial: f[2], grammar: f[3]}
		p.Inherited = strings.Contains(f[1], "i")
		p.List = strings.Contains(f[1], "l")
		if strings.Contains(f[1], "q") {
			p.quirk = 1
		}
		if strings.Contains(f[1], "c") {
			p.quirk = 2
		}
		longhands = append(longhands, p)
		byName[p.Name] = p
	}
	for _, line := range strings.Split(shorthandTable, "\n") {
		f := strings.SplitN(line, "|", 3)
		if len(f) < 3 {
			continue
		}
		p := &Property{Name: f[0], kind: f[1]}
		for _, n := range strings.Fields(f[2]) {
			p.Longhands = append(p.Longhands, byName[n].ID)
		}
		if p.kind == "all" {
			p.Longhands = []ID{}
			for _, l := range longhands {
				if l.Name != "direction" && l.Name != "unicode-bidi" {
					p.Longhands = append(p.Longhands, l.ID)
				}
			}
		}
		byName[p.Name] = p
	}
}

// Count is the number of longhands. IDs are below it.
func Count() int { return len(longhands) }

// ByID returns a longhand.
func ByID(id ID) *Property { return longhands[id] }

// Lookup returns the property with the lowercase name, resolving legacy
// aliases, or nil.
func Lookup(name string) *Property {
	if p := byName[name]; p != nil {
		return p
	}
	return byName[aliases[name]]
}

// Names lists all properties, shorthands and aliases too, in alphabetical order.
func Names() []string {
	return slices.Sorted(maps.Keys(maps.Collect(func(yield func(string, bool) bool) {
		for n := range byName {
			if !yield(n, true) {
				return
			}
		}
		for n := range aliases {
			if !yield(n, true) {
				return
			}
		}
	})))
}

// IsShorthand reports whether p is a shorthand.
func (p *Property) IsShorthand() bool { return p.Longhands != nil }

func (p *Property) load() {
	p.once.Do(func() {
		p.compiled = compile(p.grammar)
		v, ok := matchGrammar(p.compiled, syntax.ParseValues(p.initial), false)
		if !ok {
			panic("bad initial value of " + p.Name)
		}
		p.initVal, _ = p.fix(flat(v))
	})
}

func (p *Property) node() *node {
	p.load()
	return p.compiled
}

// Initial returns the initial value of a longhand.
func (p *Property) Initial() Value {
	p.load()
	return p.initVal
}

// Declared is the value one declaration gives to a longhand. A CSS-wide
// keyword is a Keyword value.
type Declared struct {
	ID    ID
	Value Value
}

// Options changes how declarations are read.
type Options struct {
	// Quirks allows unitless lengths and hashless colors on the properties
	// that quirks mode lists.
	Quirks bool
}

// parseLonghand parses a value for one longhand.
func (p *Property) parseLonghand(v []syntax.Value, o Options) (Value, bool) {
	g := p.node()
	quirks := o.Quirks && p.quirk == 1
	if o.Quirks && p.quirk == 2 {
		quirks = true
	}
	if !p.List {
		out, ok := matchGrammar(g, v, quirks)
		if !ok || len(out) == 0 {
			return nil, false
		}
		return p.fix(flat(out))
	}
	var parts []Value
	for _, item := range syntax.Split(v) {
		out, ok := matchGrammar(g, item, quirks)
		if !ok || len(out) == 0 {
			return nil, false
		}
		x, ok := p.fix(flat(out))
		if !ok {
			return nil, false
		}
		parts = append(parts, x)
	}
	if len(parts) == 0 {
		return nil, false
	}
	// none is only a value on its own.
	if len(parts) > 1 && (p.Name == "box-shadow" || p.Name == "text-shadow" || p.Name == "transition-property") {
		for _, x := range parts {
			if x.Keyword() == "none" {
				return nil, false
			}
		}
	}
	return join(parts), true
}

func (p *Property) fix(v Value) (Value, bool) {
	if f := fixes[p.Name]; f != nil {
		return f(v)
	}
	return v, true
}

// Parse reads the value of a property and returns what it sets. The value
// must not contain var() or similar references.
func (p *Property) Parse(v []syntax.Value, o Options) ([]Declared, bool) {
	v = syntax.Trim(v)
	if len(v) == 1 && v[0].Type == syntax.Ident && IsWide(v[0].Text) {
		w := Kw(syntax.Lower(v[0].Text))
		if !p.IsShorthand() {
			return []Declared{{p.ID, w}}, true
		}
		out := make([]Declared, len(p.Longhands))
		for i, id := range p.Longhands {
			out[i] = Declared{id, w}
		}
		return out, true
	}
	if !p.IsShorthand() {
		x, ok := p.parseLonghand(v, o)
		if !ok {
			return nil, false
		}
		return []Declared{{p.ID, x}}, true
	}
	return p.expand(v, o)
}
