// Package selector parses, serializes and matches Selectors Level 4.
package selector

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// Specificity orders selectors. Larger values win.
type Specificity uint64

const specMax = 1<<20 - 1

// NewSpecificity builds a specificity from its three components.
func NewSpecificity(a, b, c int) Specificity {
	return Specificity(min(a, specMax)<<40 | min(b, specMax)<<20 | min(c, specMax))
}

// Parts returns the number of id, class and type selectors.
func (s Specificity) Parts() (a, b, c int) {
	return int(s >> 40), int(s >> 20 & specMax), int(s & specMax)
}

func (s Specificity) add(t Specificity) Specificity {
	a, b, c := s.Parts()
	x, y, z := t.Parts()
	return NewSpecificity(a+x, b+y, c+z)
}

type kind uint8

const (
	kindType kind = iota
	kindUniversal
	kindID
	kindClass
	kindAttr
	kindNesting
	kindState
	kindPseudoClass
	kindPseudoElement
	kindSlotted
	kindPart
	// kindAnchor is the implied :scope at the start of a :has() argument.
	kindAnchor
)

type nsKind uint8

const (
	nsUnset nsKind = iota // no prefix
	nsAny                 // *|
	nsNone                // |
	nsNamed               // prefix|
)

type simple struct {
	kind   kind
	name   string // as written
	lower  string // lowercase name, or the canonical pseudo name
	ns     nsKind
	prefix string
	uri    string // namespace to match when nsNamed, or the default one
	useURI bool
	op     byte // attribute operator: 0, '=', '~', '|', '^', '$' or '*'
	value  string
	flag   byte // attribute case flag: 0, 'i' or 's'
	state  State
	anb    syntax.AnB
	hasArg bool
	list   List
	args   []string
}

type combinator uint8

const (
	descendant combinator = iota
	child
	nextSibling
	laterSibling
	// toSlot and toHost cross from a slotted element to its slot and from a
	// part to its shadow host.
	toSlot
	toHost
)

type compound struct {
	comb    combinator // relation to the compound on the left
	simples []simple
	// ns limits a compound without a type selector to the default namespace.
	ns    string
	useNS bool
	// implied is set when the source left out the & or the *.
	implied bool
}

// Complex is one complex selector.
type Complex struct {
	comps  []compound
	pseudo string
	spec   Specificity
	// invalid holds the source of an item that a forgiving list kept. It
	// never matches.
	invalid string
	isBad   bool
	// never is set when a pseudo-element carries a state such as :hover.
	never  bool
	nests  bool // contains &
	scoped bool // contains :scope
	hashes []uint32
}

// List is a selector list.
type List []*Complex

// Pseudo returns the pseudo-elements the selector applies to, such as
// "::before", or "" for the element itself.
func (c *Complex) Pseudo() string { return c.pseudo }

// Specificity returns the specificity of c.
func (c *Complex) Specificity() Specificity { return c.spec }

// Specificity returns the largest specificity in l.
func (l List) Specificity() Specificity {
	var s Specificity
	for _, c := range l {
		s = max(s, c.spec)
	}
	return s
}

// KeyKind tells which index bucket a selector belongs in.
type KeyKind uint8

// Buckets for Key.
const (
	KeyUniversal KeyKind = iota
	KeyID
	KeyClass
	KeyTag
	// KeyHost selectors can only match the host of the sheet's shadow tree.
	KeyHost
	// KeySlotted and KeyPart selectors match elements outside the tree the
	// sheet belongs to.
	KeySlotted
	KeyPart
)

// Key returns the most selective feature of the subject of c, for rule
// indexing. Names are lowercase, so the caller must still run the matcher.
func (c *Complex) Key() (KeyKind, string) {
	best, name := KeyUniversal, ""
	if len(c.comps) == 0 {
		return best, name
	}
	rank := func(k KeyKind) int { return [...]int{0, 3, 2, 1, 4, 5, 5}[k] }
	last := &c.comps[len(c.comps)-1]
	for i := range last.simples {
		s := &last.simples[i]
		k, n := KeyUniversal, ""
		switch s.kind {
		case kindID:
			k, n = KeyID, syntax.Lower(s.name)
		case kindClass:
			k, n = KeyClass, syntax.Lower(s.name)
		case kindType:
			k, n = KeyTag, s.lower
		case kindPseudoClass:
			if s.lower == "host" || s.lower == "host-context" {
				k = KeyHost
			}
		case kindSlotted:
			k = KeySlotted
		case kindPart:
			k = KeyPart
		}
		if rank(k) > rank(best) {
			best, name = k, n
		}
	}
	return best, name
}

// Features describes what a selector looks at outside its own element. It
// lets a caller decide how much a DOM change can affect.
type Features struct {
	Has      bool // :has()
	Siblings bool // +, ~, :first-child, :nth-child() and similar
	Empty    bool // :empty
	Shadow   bool // :host, ::slotted() or ::part()
}

// Features returns the features used anywhere in l.
func (l List) Features() Features {
	var f Features
	l.features(&f, 0)
	return f
}

func (l List) features(f *Features, depth int) {
	if depth > syntax.MaxDepth {
		*f = Features{true, true, true, true}
		return
	}
	for _, c := range l {
		for i := range c.comps {
			cp := &c.comps[i]
			if i > 0 && (cp.comb == nextSibling || cp.comb == laterSibling) {
				f.Siblings = true
			}
			for j := range cp.simples {
				s := &cp.simples[j]
				switch s.kind {
				case kindSlotted, kindPart:
					f.Shadow = true
				case kindPseudoClass:
					switch {
					case s.lower == "has":
						f.Has = true
					case s.lower == "empty":
						f.Empty = true
					case s.lower == "host" || s.lower == "host-context":
						f.Shadow = true
					case structural[s.lower]:
						f.Siblings = true
					}
				case kindNesting:
					// The parent rule is indexed on its own.
					continue
				}
				s.list.features(f, depth+1)
			}
		}
	}
}

var structural = map[string]bool{
	"first-child": true, "last-child": true, "only-child": true,
	"first-of-type": true, "last-of-type": true, "only-of-type": true,
	"nth-child": true, "nth-last-child": true, "nth-of-type": true, "nth-last-of-type": true,
}

// finish computes the values derived from the parts of c.
func (c *Complex) finish() {
	c.spec, c.nests, c.scoped, c.hashes = 0, false, false, nil
	outside := 0 // the last compound that is matched in another tree
	for i := range c.comps {
		if comb := c.comps[i].comb; comb == toSlot || comb == toHost {
			outside = i
		}
	}
	for i := range c.comps {
		cp := &c.comps[i]
		ancestor := i >= outside && i+1 < len(c.comps) && (c.comps[i+1].comb == descendant || c.comps[i+1].comb == child)
		// Nothing left of a ::slotted() or ::part() is in the subject's tree.
		for j := range cp.simples {
			s := &cp.simples[j]
			c.spec = c.spec.add(s.specificity())
			for _, sub := range s.list {
				if s.kind != kindNesting {
					c.nests = c.nests || sub.nests
					c.scoped = c.scoped || sub.scoped
				}
			}
			switch s.kind {
			case kindNesting:
				c.nests = true
			case kindPseudoClass:
				c.scoped = c.scoped || s.lower == "scope"
			case kindType:
				if ancestor {
					c.hashes = append(c.hashes, hash('t', s.lower))
				}
			case kindID:
				if ancestor {
					c.hashes = append(c.hashes, hash('#', syntax.Lower(s.name)))
				}
			case kindClass:
				if ancestor {
					c.hashes = append(c.hashes, hash('.', syntax.Lower(s.name)))
				}
			}
		}
	}
}

func (s *simple) specificity() Specificity {
	switch s.kind {
	case kindType, kindPseudoElement:
		return NewSpecificity(0, 0, 1)
	case kindID:
		return NewSpecificity(1, 0, 0)
	case kindClass, kindAttr, kindState:
		return NewSpecificity(0, 1, 0)
	case kindNesting:
		return s.list.Specificity()
	case kindPart:
		return NewSpecificity(0, 0, 1)
	case kindSlotted:
		return NewSpecificity(0, 0, 1).add(s.list.Specificity())
	case kindPseudoClass:
		switch s.lower {
		case "where":
			return 0
		case "is", "not", "has":
			return s.list.Specificity()
		}
		return NewSpecificity(0, 1, 0).add(s.list.Specificity())
	}
	return 0
}

// Bind resolves & in l to the selectors of the parent rule. A nil parent
// leaves & matching the scoping root.
func (l List) Bind(parent List) List {
	if parent == nil {
		return l
	}
	out := make(List, len(l))
	for i, c := range l {
		out[i] = c.bind(parent)
	}
	return out
}

func (c *Complex) bind(parent List) *Complex {
	if !c.nests {
		return c
	}
	n := *c
	n.comps = append([]compound(nil), c.comps...)
	for i := range n.comps {
		cp := &n.comps[i]
		cp.simples = append([]simple(nil), cp.simples...)
		for j := range cp.simples {
			s := &cp.simples[j]
			if s.kind == kindNesting {
				s.list = parent
			} else if s.list != nil {
				s.list = s.list.Bind(parent)
			}
		}
	}
	n.finish()
	return &n
}

// String serializes l per CSSOM.
func (l List) String() string {
	parts := make([]string, len(l))
	for i, c := range l {
		parts[i] = c.String()
	}
	return strings.Join(parts, ", ")
}

func (c *Complex) String() string {
	if c.isBad {
		return c.invalid
	}
	var b strings.Builder
	for i := range c.comps {
		cp := &c.comps[i]
		anchor := i > 0 && len(c.comps[i-1].simples) == 1 && c.comps[i-1].simples[0].kind == kindAnchor
		if i > 0 {
			switch cp.comb {
			case descendant:
				if !anchor {
					b.WriteByte(' ')
				}
			case child:
				b.WriteString(" > ")
			case nextSibling:
				b.WriteString(" + ")
			case laterSibling:
				b.WriteString(" ~ ")
			}
		}
		for j := range cp.simples {
			s := &cp.simples[j]
			if s.kind == kindUniversal && !s.explicitNS() {
				// A universal selector that adds nothing is left out.
				joined := i+1 < len(c.comps) && c.comps[i+1].comb >= toSlot
				if cp.implied || joined || len(cp.simples) > 1 {
					continue
				}
			}
			s.write(&b)
		}
	}
	return strings.TrimLeft(b.String(), " ")
}

func (s *simple) explicitNS() bool {
	// "*|" says nothing when there is no default namespace.
	return s.ns == nsNone || s.ns == nsNamed || s.ns == nsAny && s.useURI
}

func (s *simple) write(b *strings.Builder) {
	id := syntax.SerializeIdent
	ns := func() {
		switch s.ns {
		case nsAny:
			if s.useURI || s.kind == kindAttr {
				b.WriteString("*|")
			}
		case nsNone:
			if s.kind != kindAttr {
				b.WriteByte('|')
			}
		case nsNamed:
			b.WriteString(id(s.prefix) + "|")
		}
	}
	switch s.kind {
	case kindType:
		ns()
		b.WriteString(id(s.name))
	case kindUniversal:
		ns()
		b.WriteByte('*')
	case kindID:
		b.WriteString("#" + id(s.name))
	case kindClass:
		b.WriteString("." + id(s.name))
	case kindNesting:
		b.WriteByte('&')
	case kindAttr:
		b.WriteByte('[')
		ns()
		b.WriteString(id(s.name))
		if s.op != 0 {
			if s.op != '=' {
				b.WriteByte(s.op)
			}
			b.WriteByte('=')
			b.WriteString(syntax.SerializeString(s.value))
			if s.flag != 0 {
				b.WriteByte(' ')
				b.WriteByte(s.flag)
			}
		}
		b.WriteByte(']')
	case kindState, kindPseudoClass, kindPseudoElement, kindSlotted, kindPart:
		b.WriteByte(':')
		if s.kind >= kindPseudoElement {
			b.WriteByte(':')
		}
		b.WriteString(id(s.lower))
		if !s.hasArg {
			return
		}
		b.WriteByte('(')
		switch {
		case strings.HasPrefix(s.lower, "nth-"):
			b.WriteString(s.anb.String())
			if s.list != nil {
				b.WriteString(" of " + s.list.String())
			}
		case s.args != nil:
			sep := " "
			if s.lower == "lang" || s.lower == "heading" || s.lower == "active-view-transition-type" {
				sep = ", "
			}
			for i, a := range s.args {
				if i > 0 {
					b.WriteString(sep)
				}
				if s.lower == "lang" && (a == "" || id(a) != a) {
					b.WriteString(syntax.SerializeString(a))
				} else if a == "*" || s.lower == "heading" {
					b.WriteString(a)
				} else {
					b.WriteString(id(a))
				}
			}
		default:
			b.WriteString(s.list.String())
		}
		b.WriteByte(')')
	}
}
