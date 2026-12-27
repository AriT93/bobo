package sheet

import (
	"errors"

	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// ErrRule tells that a text is not one rule that the engine knows.
var ErrRule = errors.New("css: not a valid rule")

// MaxNesting is how deep the rules of a sheet should nest when rules are put
// into others. Deeper ones do not apply.
const MaxNesting = syntax.MaxDepth / 2

// context tells what surrounds a rule: the selectors that & stands for, and
// whether an @scope is closer. around has the rules from the outermost on.
func context(around []Rule) (parent selector.List, scoped bool) {
	for _, r := range around {
		switch r := r.(type) {
		case *Style:
			parent = r.Match
		case *Scope:
			parent, scoped = nil, true
		}
	}
	return parent, scoped
}

// ParseRule compiles one rule for the sheet, to be put inside the rules around.
// It does not add it.
func (s *Sheet) ParseRule(src string, around []Rule) (Rule, error) {
	c := &compiler{sheet: &Sheet{Namespaces: s.Namespaces, Quirks: s.Quirks}}
	parent, scoped := context(around)
	r, err := syntax.ParseRule(src)
	if err != nil {
		r = nil
	}
	var out Rule
	switch {
	case r == nil:
	case len(around) > 0:
		if _, ok := around[len(around)-1].(*Keyframes); ok {
			if f := c.keyframe(r); r.At == "" && f != nil {
				return f, nil
			}
			return nil, ErrRule
		}
		out = c.rule(r, parent, scoped, len(around))
	case r.At == "import" && !r.HasBlock:
		if im := c.importRule(r); im != nil {
			out = im
		}
	case r.At == "namespace" && !r.HasBlock:
		c.sheet.Namespaces = nil
		out = c.namespace(r)
	default:
		out = c.rule(r, nil, false, 0)
	}
	if out == nil && len(around) > 0 && (parent != nil || scoped) {
		// Declarations are a rule of their own there.
		var items []syntax.Item
		for _, it := range syntax.ParseBlockContents(src) {
			if it.Decl == nil {
				return nil, ErrRule
			}
			items = append(items, it)
		}
		if l := c.rules(items, parent, scoped, len(around)); len(l) == 1 {
			return l[0], nil
		}
	}
	if out == nil {
		return nil, ErrRule
	}
	return out, nil
}

// SetSelectors changes the selectors of r, a rule inside those around.
func (s *Sheet) SetSelectors(r *Style, src string, around []Rule) error {
	parent, scoped := context(around)
	mode := selector.TopLevel
	switch {
	case parent != nil:
		mode = selector.Nested
	case scoped:
		mode = selector.Scoped
	}
	l, err := selector.ParseValues(syntax.ParseValues(src), s.Namespaces, mode)
	if err != nil {
		return err
	}
	r.Selectors = l
	rebind(r, parent, 0)
	return nil
}

// rebind resolves & again in r and all rules inside.
func rebind(r Rule, parent selector.List, depth int) {
	if depth > syntax.MaxDepth {
		return
	}
	var in []Rule
	switch r := r.(type) {
	case *Style:
		if r.Bare {
			if parent != nil {
				r.Selectors, r.Match = parent, parent
			}
			return
		}
		r.Match = r.Selectors.Bind(parent)
		parent, in = r.Match, r.Nested
	case *Group:
		in = r.Rules
	case *Layer:
		in = r.Rules
	case *Container:
		in = r.Rules
	}
	for _, r := range in {
		rebind(r, parent, depth+1)
	}
}
