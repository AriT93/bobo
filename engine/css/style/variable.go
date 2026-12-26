package style

import (
	"math"
	"slices"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/syntax"
)

var invalidValue = &customValue{invalid: true}

// variable computes a custom property of the element, resolving cycles.
func (p *pass) variable(name string) *customValue {
	if v, ok := p.custom[name]; ok {
		return v
	}
	reg := p.e.registered(name)
	var inherited *customValue
	if p.parent != nil {
		inherited = p.parent.custom.get(name)
	}
	initial := func() *customValue {
		if reg == nil || reg.Initial == nil {
			return invalidValue
		}
		return p.typed(name, reg.Initial, reg.Text, nil)
	}
	list := p.casc.custom[name]
	if len(list) == 0 {
		switch {
		case reg == nil:
			return inherited
		case reg.Inherits && inherited != nil:
			return inherited
		}
		v := initial()
		p.custom[name] = v
		return v
	}
	// A reference to a property that is being computed closes a cycle: every
	// member of it is invalid.
	if i := slices.Index(p.stack, name); i >= 0 {
		for _, n := range p.stack[i:] {
			p.cyclic[n] = true
		}
		return invalidValue
	}
	if len(p.stack) >= maxChain {
		return invalidValue
	}
	p.stack = append(p.stack, name)
	defer func() { p.stack = p.stack[:len(p.stack)-1] }()

	unset := func() *customValue {
		if reg != nil && !reg.Inherits {
			return initial()
		}
		if inherited != nil {
			return inherited
		}
		return initial()
	}
	var out *customValue
	for out == nil {
		if len(list) == 0 {
			out = unset()
			break
		}
		d := list[0].decl
		tokens, text, ok := d.Value, d.Text, true
		if property.HasReference(tokens) {
			if tokens, ok = p.substitute(tokens); ok {
				text = syntax.Serialize(tokens)
			}
		}
		word := ""
		if t := syntax.Trim(tokens); ok && len(t) == 1 && t[0].Type == syntax.Ident && property.IsWide(t[0].Text) {
			word = syntax.Lower(t[0].Text)
		}
		switch {
		case !ok:
			out = invalidValue
		case word == "revert" || word == "revert-layer":
			list = rollBack(list, word)
		case word == "inherit":
			out = inherited
			if out == nil {
				out = initial()
			}
		case word == "initial":
			out = initial()
		case word == "unset":
			out = unset()
		case reg != nil && !reg.Syntax.Universal():
			out = p.typed(name, tokens, text, unset)
		default:
			out = &customValue{tokens: tokens, text: text}
		}
	}
	if p.cyclic[name] {
		out = invalidValue
	}
	p.custom[name] = out
	return out
}

// typed computes the value of a registered property. fallback is used when
// the value does not fit the syntax.
func (p *pass) typed(name string, tokens []syntaxValue, text string, fallback func() *customValue) *customValue {
	reg := p.e.registered(name)
	if reg.Syntax.Universal() {
		return &customValue{tokens: tokens, text: text}
	}
	v, ok := reg.Syntax.Match(tokens)
	if !ok {
		if fallback != nil {
			return fallback()
		}
		return invalidValue
	}
	// Font relative units need the font size.
	if p.state[fontSizeID] != 1 {
		p.longhand(fontSizeID)
	}
	c := converter{lengths: &p.out.lengths, percent: math.NaN()}
	s := c.convert(v).String()
	return &customValue{tokens: syntax.ParseValues(s), text: s}
}
