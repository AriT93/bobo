package sheet

import (
	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// tri is the three valued logic of media and supports conditions.
type tri int8

const (
	no tri = iota - 1
	unknown
	yes
)

func truth(b bool) tri {
	if b {
		return yes
	}
	return no
}

// condition is a boolean combination of parenthesized tests.
type condition struct {
	op   byte // '!' not, '&' and, '|' or, 't' test, '?' unknown
	kids []*condition
	test *feature
	// result is the value of an @supports test.
	result bool
}

// parseCondition reads "not X", "X and Y" or "X or Y". leaf reads one test.
func parseCondition(v []syntax.Value, allowOr bool, depth int, leaf func(syntax.Value, int) *condition) (*condition, bool) {
	var parts []syntax.Value
	for i := range v {
		if v[i].Type != syntax.Whitespace {
			parts = append(parts, v[i])
		}
	}
	if len(parts) == 0 || depth > 32 {
		return nil, false
	}
	one := func(x syntax.Value) (*condition, bool) {
		if x.Type != syntax.OpenParen && x.Type != syntax.Function {
			return nil, false
		}
		c := leaf(x, depth+1)
		return c, c != nil
	}
	if parts[0].Is("not") {
		if len(parts) != 2 {
			return nil, false
		}
		c, ok := one(parts[1])
		return &condition{op: '!', kids: []*condition{c}}, ok
	}
	first, ok := one(parts[0])
	if !ok || len(parts) == 1 {
		return first, ok
	}
	out := &condition{kids: []*condition{first}}
	for i := 1; i < len(parts); i += 2 {
		var op byte
		switch {
		case parts[i].Is("and"):
			op = '&'
		case parts[i].Is("or") && allowOr:
			op = '|'
		}
		if op == 0 || out.op != 0 && out.op != op || i+1 >= len(parts) {
			return nil, false
		}
		out.op = op
		c, ok := one(parts[i+1])
		if !ok {
			return nil, false
		}
		out.kids = append(out.kids, c)
	}
	return out, true
}

func (c *condition) eval(env *Environment) tri {
	switch c.op {
	case '!':
		return -c.kids[0].eval(env)
	case '&':
		r := yes
		for _, k := range c.kids {
			r = min(r, k.eval(env))
		}
		return r
	case '|':
		r := no
		for _, k := range c.kids {
			r = max(r, k.eval(env))
		}
		return r
	case 't':
		if c.test == nil {
			return truth(c.result)
		}
		return c.test.eval(env)
	}
	return unknown
}

// supports evaluates an @supports condition. valid is false when the
// condition does not parse.
func (c *compiler) supports(v []syntax.Value) (ok, valid bool) {
	var leaf func(x syntax.Value, depth int) *condition
	leaf = func(x syntax.Value, depth int) *condition {
		if x.Type == syntax.Function {
			result := false
			switch syntax.Lower(x.Text) {
			case "selector":
				result = c.supportsSelector(x.Args)
			case "font-tech", "font-format":
				// Fonts are the terminal's.
			default:
				return &condition{op: '?'}
			}
			return &condition{op: 't', result: result}
		}
		if inner, ok := parseCondition(x.Args, true, depth, leaf); ok {
			return inner
		}
		if a := syntax.Trim(x.Args); len(a) > 0 && a[0].Type == syntax.Ident {
			return &condition{op: 't', result: c.supportsDeclaration(a)}
		}
		return &condition{op: '?'}
	}
	cond, valid := parseCondition(v, true, 0, leaf)
	if !valid {
		return false, false
	}
	return cond.eval(nil) == yes, true
}

func (c *compiler) supportsDeclaration(v []syntax.Value) bool {
	d, err := syntax.ParseDeclaration(syntax.Serialize(v))
	if err != nil {
		return false
	}
	_, ok := Compile(d, property.Options{})
	return ok
}

func (c *compiler) supportsSelector(v []syntax.Value) bool {
	l, err := selector.ParseValues(v, c.sheet.Namespaces, selector.TopLevel)
	return err == nil && len(l) == 1
}

// Supports reports whether the @supports condition holds, as CSS.supports()
// does with one argument.
func Supports(condition string) bool {
	c := &compiler{sheet: &Sheet{}}
	v := syntax.ParseValues(condition)
	ok, valid := c.supports(v)
	if !valid {
		return c.supportsDeclaration(syntax.Trim(v))
	}
	return ok
}
