package selector

import (
	"errors"
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// ErrInvalid is returned for any selector that does not parse.
var ErrInvalid = errors.New("css: invalid selector")

// Mode tells where a selector list appears.
type Mode uint8

const (
	// TopLevel is an ordinary style rule or a DOM query.
	TopLevel Mode = iota
	// Nested is a style rule inside another one. Selectors may start with a
	// combinator, and those without & get one.
	Nested
	// Scoped is a style rule directly inside @scope. Selectors may start with
	// a combinator, which is then relative to the scoping root.
	Scoped
)

// Namespaces holds the @namespace rules of a sheet. Default is nil when no
// default namespace was declared.
type Namespaces struct {
	Default  *string
	Prefixes map[string]string
}

// Parse parses a selector list for a DOM query.
func Parse(s string) (List, error) { return ParseValues(syntax.ParseValues(s), nil, TopLevel) }

// ParseValues parses a selector list from component values.
func ParseValues(v []syntax.Value, ns *Namespaces, mode Mode) (List, error) {
	if ns == nil {
		ns = &Namespaces{}
	}
	p := parser{ns: ns}
	parts := syntax.Split(v)
	if parts == nil {
		return nil, ErrInvalid
	}
	list := make(List, 0, len(parts))
	for _, part := range parts {
		c := p.complex(part, mode != TopLevel)
		if c == nil {
			return nil, ErrInvalid
		}
		if len(c.comps[0].simples) == 0 || mode == Nested && !c.nests {
			implicit := compound{simples: []simple{{kind: kindNesting}}, implied: true}
			if len(c.comps[0].simples) == 0 {
				c.comps[0] = implicit
			} else {
				c.comps = append([]compound{implicit}, c.comps...)
			}
			c.finish()
		}
		list = append(list, c)
	}
	return list, nil
}

type parser struct {
	ns     *Namespaces
	inHas  bool
	inside bool // in a logical pseudo-class
	host   bool // in :host() or ::slotted()
}

func space(v *syntax.Value) bool { return v.Type == syntax.Whitespace }

// complex parses one complex selector. A relative one gets an empty first
// compound for the caller to fill.
func (p *parser) complex(v []syntax.Value, relative bool) *Complex {
	v = syntax.Trim(v)
	c := &Complex{}
	i := 0
	comb, seen := descendant, false
	if relative {
		if k, n := combinatorAt(v, 0); n > 0 {
			c.comps = append(c.comps, compound{})
			comb, i = k, n
		}
	}
	for {
		for i < len(v) && space(&v[i]) {
			i++
		}
		start := i
		n := p.compound(c, v[i:], comb)
		if n <= 0 {
			return nil
		}
		i = start + n
		ws := false
		for i < len(v) && space(&v[i]) {
			i++
			ws = true
		}
		if i == len(v) {
			break
		}
		if c.pseudo != "" || seen {
			return nil
		}
		last := c.comps[len(c.comps)-1].comb
		if last == toSlot || last == toHost {
			return nil
		}
		if k, n := combinatorAt(v, i); n > 0 {
			comb = k
			i += n
		} else if ws {
			comb = descendant
		} else {
			return nil
		}
	}
	c.finish()
	return c
}

func combinatorAt(v []syntax.Value, i int) (combinator, int) {
	if i < len(v) {
		switch {
		case v[i].IsDelim(">"):
			return child, 1
		case v[i].IsDelim("+"):
			return nextSibling, 1
		case v[i].IsDelim("~"):
			return laterSibling, 1
		}
	}
	return 0, 0
}

// compound parses a compound selector at the start of v, appends it to c and
// returns the number of values used, or -1.
func (p *parser) compound(c *Complex, v []syntax.Value, comb combinator) int {
	cp := compound{comb: comb}
	host := false
	i := 0
	if n := p.typeSelector(&cp, v); n < 0 {
		return -1
	} else if n > 0 {
		i = n
	} else if p.ns.Default != nil && !p.inside {
		cp.ns, cp.useNS = *p.ns.Default, true
	}
	last := "" // the latest pseudo-element
	push := func() { c.comps = append(c.comps, cp) }
	for i < len(v) {
		t := &v[i]
		if last != "" && t.Type != syntax.Colon {
			return -1
		}
		switch {
		case t.Type == syntax.Hash:
			if !t.ID {
				return -1
			}
			cp.simples = append(cp.simples, simple{kind: kindID, name: t.Text})
			i++
		case t.IsDelim("."):
			if i+1 >= len(v) || v[i+1].Type != syntax.Ident {
				return -1
			}
			cp.simples = append(cp.simples, simple{kind: kindClass, name: v[i+1].Text})
			i += 2
		case t.IsDelim("&"):
			cp.simples = append(cp.simples, simple{kind: kindNesting})
			i++
		case t.Type == syntax.OpenSquare:
			s, ok := p.attribute(t.Args)
			if !ok {
				return -1
			}
			cp.simples = append(cp.simples, s)
			i++
		case t.Type == syntax.Colon:
			i++
			double := i < len(v) && v[i].Type == syntax.Colon
			if double {
				i++
			}
			if i >= len(v) || v[i].Type != syntax.Ident && v[i].Type != syntax.Function {
				return -1
			}
			name := syntax.Lower(v[i].Text)
			legacy := !double && v[i].Type == syntax.Ident && (name == "before" || name == "after" || name == "first-line" || name == "first-letter")
			if double || legacy {
				if p.inside || p.host {
					return -1
				}
				s, ok := p.pseudoElement(name, &v[i])
				if !ok || !mayFollow(last, name) {
					return -1
				}
				i++
				if s.kind == kindSlotted || s.kind == kindPart {
					// The element side becomes its own compound.
					if len(cp.simples) == 0 {
						cp.simples = []simple{{kind: kindUniversal}}
						cp.implied = true
					}
					push()
					cp = compound{comb: toSlot, simples: []simple{s}}
					if s.kind == kindPart {
						cp.comb = toHost
					}
				} else {
					cp.simples = append(cp.simples, s)
					c.pseudo += "::" + pseudoKey(&s)
				}
				last = name
				continue
			}
			s, ok := p.pseudoClass(name, &v[i])
			if !ok {
				return -1
			}
			if last != "" {
				if !stateAfter(last, &s) {
					return -1
				}
				c.never = c.never || last != "part"
			}
			host = host || s.lower == "host" || s.lower == "host-context"
			cp.simples = append(cp.simples, s)
			i++
		default:
			if len(cp.simples) == 0 {
				return -1
			}
			goto done
		}
	}
done:
	if len(cp.simples) == 0 {
		return -1
	}
	if host {
		cp.useNS = false
	}
	push()
	return i
}

func pseudoKey(s *simple) string {
	if s.args == nil {
		return s.lower
	}
	return s.lower + "(" + strings.Join(s.args, " ") + ")"
}

// typeSelector parses an optional type or universal selector.
func (p *parser) typeSelector(cp *compound, v []syntax.Value) int {
	s, n, ok := p.qualifiedName(v, true)
	if !ok {
		return -1
	}
	if n == 0 {
		return 0
	}
	cp.simples = append(cp.simples, s)
	return n
}

// qualifiedName parses ns|name forms. n is 0 when v starts with neither.
func (p *parser) qualifiedName(v []syntax.Value, star bool) (s simple, n int, ok bool) {
	name := func(i int) bool {
		return i < len(v) && (v[i].Type == syntax.Ident || star && v[i].IsDelim("*"))
	}
	bar := func(i int) bool {
		return i < len(v) && v[i].IsDelim("|") && name(i+1)
	}
	set := func(i int) {
		if v[i].Type == syntax.Ident {
			s.kind, s.name, s.lower = kindType, v[i].Text, syntax.Lower(v[i].Text)
		} else {
			s.kind = kindUniversal
		}
	}
	switch {
	case bar(0):
		s.ns, s.useURI = nsNone, true
		set(1)
		return s, 2, true
	case len(v) > 0 && (v[0].Type == syntax.Ident || v[0].IsDelim("*")) && bar(1):
		if v[0].Type == syntax.Ident {
			uri, found := p.ns.Prefixes[v[0].Text]
			if !found {
				return s, 0, false
			}
			s.ns, s.prefix, s.uri, s.useURI = nsNamed, v[0].Text, uri, true
		} else {
			s.ns = nsAny
			s.useURI = p.ns.Default != nil
		}
		set(2)
		return s, 3, true
	case name(0):
		set(0)
		if star && p.ns.Default != nil && !(p.inside && s.kind == kindUniversal) {
			s.uri, s.useURI = *p.ns.Default, true
		}
		return s, 1, true
	}
	return s, 0, true
}

func (p *parser) attribute(v []syntax.Value) (simple, bool) {
	v = syntax.Trim(v)
	s, n, ok := p.qualifiedName(v, false)
	if !ok || n == 0 || s.kind != kindType {
		return s, false
	}
	s.kind = kindAttr
	v = syntax.Trim(v[n:])
	if len(v) == 0 {
		return s, true
	}
	if v[0].Type != syntax.Delim {
		return s, false
	}
	switch op := v[0].Text; op {
	case "=":
		s.op = '='
		v = v[1:]
	case "~", "|", "^", "$", "*":
		if len(v) < 2 || !v[1].IsDelim("=") {
			return s, false
		}
		s.op = op[0]
		v = v[2:]
	default:
		return s, false
	}
	v = syntax.Trim(v)
	if len(v) == 0 || v[0].Type != syntax.Ident && v[0].Type != syntax.String {
		return s, false
	}
	s.value = v[0].Text
	v = syntax.Trim(v[1:])
	if len(v) == 1 && v[0].Type == syntax.Ident {
		switch syntax.Lower(v[0].Text) {
		case "i":
			s.flag = 'i'
			return s, true
		case "s":
			s.flag = 's'
			return s, true
		}
	}
	return s, len(v) == 0
}

var plainPseudos = map[string]bool{
	"root": true, "empty": true, "scope": true, "host": true, "read-only": true,
	"first-child": true, "last-child": true, "only-child": true,
	"first-of-type": true, "last-of-type": true, "only-of-type": true,
	"active-view-transition": true, "heading": true,
	// Only meaningful after a scrollbar or selection pseudo-element, or not
	// tracked by this engine. They parse and never match.
	"horizontal": true, "vertical": true, "decrement": true, "increment": true,
	"start": true, "end": true, "double-button": true, "single-button": true,
	"no-button": true, "corner-present": true, "window-inactive": true,
	"-webkit-drag": true, "target-current": true, "past": true, "future": true, "current": true,
}

// sub parses a nested selector list with the given settings.
func (p *parser) sub(v []syntax.Value, forgiving, relative, has bool) (List, bool) {
	q := *p
	q.inside = true
	q.inHas = p.inHas || has
	list := List{}
	if !syntax.ValidAnyValue(v) {
		return nil, false
	}
	for _, part := range syntax.Split(v) {
		c := q.complex(part, relative)
		if c == nil {
			if !forgiving {
				return nil, false
			}
			if len(part) > 0 {
				c = &Complex{isBad: true, invalid: syntax.Serialize(part)}
				c.nests = mentionsNesting(part)
				list = append(list, c)
			}
			continue
		}
		if relative {
			anchor := compound{simples: []simple{{kind: kindAnchor}}}
			if len(c.comps[0].simples) == 0 {
				c.comps[0] = anchor
			} else {
				c.comps = append([]compound{anchor}, c.comps...)
			}
			c.finish()
		}
		list = append(list, c)
	}
	return list, forgiving || len(list) > 0
}

func mentionsNesting(v []syntax.Value) bool {
	for i := range v {
		if v[i].IsDelim("&") || mentionsNesting(v[i].Args) {
			return true
		}
	}
	return false
}

func (p *parser) pseudoClass(name string, v *syntax.Value) (simple, bool) {
	s := simple{kind: kindPseudoClass, name: name, lower: name}
	if v.Type == syntax.Ident {
		if st, ok := statePseudos[name]; ok {
			s.kind, s.state = kindState, st
			return s, true
		}
		return s, plainPseudos[name]
	}
	s.hasArg = true
	args := syntax.Trim(v.Args)
	var ok bool
	switch name {
	case "is", "where", "-webkit-any", "matches":
		if name == "-webkit-any" || name == "matches" {
			return s, false
		}
		s.list, ok = p.sub(args, true, false, false)
		return s, ok
	case "not":
		s.list, ok = p.sub(args, false, false, false)
		return s, ok
	case "has":
		if p.inHas {
			return s, false
		}
		s.list, ok = p.sub(args, false, true, true)
		return s, ok
	case "host", "host-context":
		q := *p
		q.host = true
		q.inside = true
		c := q.complex(args, false)
		if c == nil || len(c.comps) != 1 || hasComplex(c) {
			return s, false
		}
		s.list = List{c}
		return s, true
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		formula := args
		for i := range args {
			if args[i].Is("of") {
				if strings.HasSuffix(name, "type") || i == 0 {
					return s, false
				}
				formula = args[:i]
				if s.list, ok = p.sub(args[i+1:], false, false, false); !ok {
					return s, false
				}
				break
			}
		}
		s.anb, ok = syntax.ParseAnB(formula)
		return s, ok
	case "lang":
		for _, part := range syntax.Split(args) {
			if len(part) != 1 || part[0].Type != syntax.Ident && part[0].Type != syntax.String {
				return s, false
			}
			s.args = append(s.args, part[0].Text)
		}
		return s, len(s.args) > 0
	case "dir", "state":
		if len(args) != 1 || args[0].Type != syntax.Ident {
			return s, false
		}
		a := args[0].Text
		if name == "dir" {
			a = syntax.Lower(a)
		}
		s.args = []string{a}
		return s, true
	case "heading":
		for _, part := range syntax.Split(args) {
			if len(part) != 1 || part[0].Type != syntax.Number || !part[0].Integer {
				return s, false
			}
			s.args = append(s.args, syntax.FormatNumber(part[0].Num))
		}
		return s, len(s.args) > 0
	case "active-view-transition-type":
		for _, part := range syntax.Split(args) {
			if len(part) != 1 || part[0].Type != syntax.Ident {
				return s, false
			}
			s.args = append(s.args, part[0].Text)
		}
		return s, len(s.args) > 0
	}
	return s, false
}

// hasComplex reports whether a :not() or :is() inside c holds a combinator.
// :host() and ::slotted() take compound selectors all the way down.
func hasComplex(c *Complex) bool {
	for i := range c.comps {
		for j := range c.comps[i].simples {
			s := &c.comps[i].simples[j]
			if s.kind == kindPseudoClass && (s.lower == "is" || s.lower == "where" || s.lower == "not") {
				for _, sub := range s.list {
					if len(sub.comps) > 1 || hasComplex(sub) {
						return true
					}
				}
			}
		}
	}
	return false
}

var plainPseudoElements = map[string]bool{
	"before": true, "after": true, "first-line": true, "first-letter": true, "marker": true,
	"placeholder": true, "selection": true, "backdrop": true, "file-selector-button": true,
	"details-content": true, "target-text": true, "spelling-error": true, "grammar-error": true,
	"search-text": true, "cue": true, "cue-region": true, "view-transition": true,
	"checkmark": true, "picker-icon": true, "scroll-marker": true, "scroll-marker-group": true,
	"column": true,
}

func (p *parser) pseudoElement(name string, v *syntax.Value) (simple, bool) {
	s := simple{kind: kindPseudoElement, name: name, lower: name}
	if v.Type == syntax.Ident {
		if plainPseudoElements[name] {
			return s, true
		}
		// Browsers accept any unknown ::-webkit- pseudo-element.
		return s, strings.HasPrefix(name, "-webkit-") && len(name) > len("-webkit-")
	}
	s.hasArg = true
	args := syntax.Trim(v.Args)
	idents := func(sep bool) bool {
		for i := range args {
			switch {
			case args[i].Type == syntax.Ident, args[i].IsDelim("*"):
				s.args = append(s.args, args[i].Text)
			case sep && space(&args[i]):
			default:
				return false
			}
		}
		return len(s.args) > 0
	}
	switch name {
	case "slotted":
		q := *p
		q.host = true
		q.inside = true
		c := q.complex(args, false)
		if c == nil || len(c.comps) != 1 || hasComplex(c) {
			return s, false
		}
		s.kind, s.list = kindSlotted, List{c}
		return s, true
	case "part":
		s.kind = kindPart
		for i := range args {
			if args[i].IsDelim("*") {
				return s, false
			}
		}
		return s, idents(true)
	case "highlight", "view-transition-group", "view-transition-image-pair",
		"view-transition-old", "view-transition-new", "view-transition-group-children", "picker", "scroll-button":
		if len(args) != 1 {
			return s, false
		}
		if name == "highlight" && args[0].Type != syntax.Ident || name == "picker" && !args[0].Is("select") {
			return s, false
		}
		return s, idents(false)
	case "cue", "cue-region":
		list, ok := p.sub(args, false, false, false)
		s.list = list
		return s, ok
	}
	return s, false
}

// mayFollow reports whether pseudo-element name can come after last.
func mayFollow(last, name string) bool {
	switch last {
	case "":
		return true
	case "slotted":
		switch name {
		case "before", "after", "marker", "placeholder", "file-selector-button", "details-content", "backdrop":
			return true
		}
		return false
	case "part":
		return name != "part" && name != "slotted"
	case "before", "after":
		return name == "marker"
	case "details-content", "picker", "column":
		return name == "before" || name == "after" || name == "marker" || name == "scroll-marker"
	}
	return false
}

// stateAfter reports whether pseudo-class s can come after pseudo-element last.
func stateAfter(last string, s *simple) bool {
	if last == "slotted" {
		return false
	}
	if s.kind == kindState {
		if last == "part" || strings.HasPrefix(last, "-webkit-") {
			return true
		}
		return s.state&(StateHover|StateActive|StateFocus|StateFocusVisible|StateFocusWithin) != 0
	}
	switch s.lower {
	case "is", "where":
		return true
	case "not":
		for _, c := range s.list {
			for i := range c.comps {
				for j := range c.comps[i].simples {
					if !stateAfter(last, &c.comps[i].simples[j]) {
						return false
					}
				}
			}
		}
		return true
	case "lang", "dir", "state", "read-only":
		return last == "part"
	case "only-child":
		return strings.HasPrefix(last, "view-transition")
	case "target-current":
		return last == "scroll-marker"
	}
	return strings.HasPrefix(last, "-webkit-scrollbar") || last == "selection" && s.lower == "window-inactive"
}
