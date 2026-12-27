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

var structural = map[string]bool{
	"first-child": true, "last-child": true, "only-child": true,
	"first-of-type": true, "last-of-type": true, "only-of-type": true,
	"nth-child": true, "nth-last-child": true, "nth-of-type": true, "nth-last-of-type": true,
}

// Reach tells which styles can change with a part of a selector.
type Reach uint8

const (
	// ReachSelf is the element that changed.
	ReachSelf Reach = 1 << iota
	// ReachBelow is everything below it, also in shadow trees.
	ReachBelow
	// ReachSiblings is its siblings, and with ReachBelow what is below them.
	ReachSiblings
	// ReachAll is everything.
	ReachAll
)

// then is the reach of a part that is r away from what is s away from the
// subject.
func (r Reach) then(s Reach) Reach {
	switch {
	case r == ReachSelf:
		return s
	case s == ReachSelf:
		return r
	}
	return r&^ReachSelf | s&^ReachSelf
}

// Dependencies collects what selectors look at, with names in lowercase. For
// each it has the reach of a change.
type Dependencies struct {
	Classes, IDs, Attrs map[string]Reach
	// Position is what children coming and going reaches, from their siblings,
	// and Empty the same from their parent.
	Position, Empty Reach
	States          State
	Lang, Dir       bool
	Has             bool // any change of the tree can reach everything
	Shadow          bool // ::slotted() or ::part()
	// Coarse is set when there was too much to look at. Everything then
	// reaches everything.
	Coarse bool
	steps  int
}

// maxDependencySteps bounds the work for nested rules, whose selectors repeat
// those of the rules around them.
const maxDependencySteps = 1 << 20

// Add notes what l depends on. The elements that l matches have reach r to
// those that get a style.
func (d *Dependencies) Add(l List, r Reach) {
	for _, c := range l {
		d.AddComplex(c, r)
	}
}

// AddComplex is Add for one selector.
func (d *Dependencies) AddComplex(c *Complex, r Reach) {
	if d.steps++; d.steps > maxDependencySteps {
		d.Coarse = true
		return
	}
	put := func(m *map[string]Reach, name string, r Reach) {
		if *m == nil {
			*m = map[string]Reach{}
		}
		(*m)[name] |= r
	}
	at := ReachSelf
	for i := len(c.comps) - 1; i >= 0; i-- {
		here := at.then(r)
		cp := &c.comps[i]
		for j := range cp.simples {
			s := &cp.simples[j]
			switch s.kind {
			case kindID:
				put(&d.IDs, syntax.Lower(s.name), here)
			case kindClass:
				put(&d.Classes, syntax.Lower(s.name), here)
			case kindAttr:
				put(&d.Attrs, syntax.Lower(s.name), here)
			case kindState:
				d.States |= s.state
			case kindSlotted, kindPart:
				d.Shadow = true
			case kindPseudoClass:
				switch {
				case s.lower == "has":
					d.Has = true
					d.Add(s.list, ReachAll)
					continue
				case s.lower == "empty":
					d.Empty |= here
				case s.lower == "lang":
					d.Lang = true
				case s.lower == "dir":
					d.Dir = true
				case s.lower == "host-context":
					d.Add(s.list, here|ReachBelow)
					continue
				case structural[s.lower]:
					d.Position |= here
					if s.list != nil {
						d.Add(s.list, here|ReachSiblings)
						continue
					}
				}
			}
			d.Add(s.list, here)
		}
		step := ReachBelow
		if cp.comb == nextSibling || cp.comb == laterSibling {
			step = ReachSiblings
			d.Position |= here
		}
		if i > 0 {
			at = step.then(at)
		}
	}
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
