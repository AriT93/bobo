package style

import (
	"cmp"
	"math"
	"slices"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
)

// block is a set of declarations that applies to the element.
type block struct {
	decls  []sheet.Declaration
	origin Origin
	base   string // of the sheet, for URLs
	// depth is the number of shadow trees around the sheet.
	depth     int
	inline    bool
	layer     int
	spec      selector.Specificity
	proximity int // hops to the scoping root
	order     int
}

// compare orders blocks strongest last.
func compare(a, b *block, important bool) int {
	flip := 1
	if important {
		flip = -1
	}
	return cmp.Or(
		flip*cmp.Compare(a.origin, b.origin),
		// Outer trees win, unless the declarations are important.
		flip*cmp.Compare(b.depth, a.depth),
		compareBool(a.inline, b.inline),
		flip*cmp.Compare(a.layer, b.layer),
		cmp.Compare(a.spec, b.spec),
		cmp.Compare(b.proximity, a.proximity),
		cmp.Compare(a.order, b.order),
	)
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func treeDepth(host selector.Element) int {
	n := 0
	for ; host != nil && n < 1000; host = host.ShadowHost() {
		n++
	}
	return n
}

// match is a rule that applies to an element or a pseudo-element.
type match struct {
	n         *entry
	depth     int
	proximity int
}

// matches holds the rules for an element and for two of its pseudo-elements.
type matches struct {
	el, before, after []match
	content           [2]bool // a rule for ::before or ::after sets content
}

// match collects in e.found the rules that apply to el, or to one pseudo-element
// of it.
func (e *Engine) match(el selector.Element, pseudo string) *matches {
	e.build()
	x := e.index
	r := &e.found
	r.el, r.before, r.after, r.content = r.el[:0], r.before[:0], r.after[:0], [2]bool{}
	m := &e.matcher
	test := func(n *entry, host selector.Element) {
		out := &r.el
		if p := n.sel.Pseudo(); p != pseudo {
			switch {
			case pseudo != "":
				return
			case p == "::before":
				out = &r.before
			case p == "::after":
				out = &r.after
			default:
				return
			}
		}
		m.Host, m.Scope = host, nil
		proximity := math.MaxInt
		if n.scope != nil {
			var ok bool
			if proximity, ok = e.inScope(n, el); !ok {
				return
			}
		} else if !m.MatchesComplex(n.sel, el) {
			return
		}
		for _, c := range n.containers {
			if e.opts.Container == nil || !e.opts.Container(el, c) {
				return
			}
		}
		if n.content && out != &r.el {
			i := 0
			if out == &r.after {
				i = 1
			}
			r.content[i] = true
		}
		*out = append(*out, match{n, treeDepth(host), proximity})
	}
	own := el.ShadowHost()
	// The user agent and user sheets apply in every tree.
	x.shared.candidates(el, func(n *entry) { test(n, own) })
	for _, n := range x.shared.host {
		if h := el.ShadowHost(); h != nil {
			test(n, h)
		}
	}
	if b := x.trees[own]; b != nil {
		b.candidates(el, func(n *entry) { test(n, own) })
	}
	// :host rules of the element's own shadow tree.
	if b := x.trees[el]; b != nil {
		for _, n := range b.host {
			test(n, el)
		}
	}
	// ::slotted() rules of the trees of the slots.
	for s, i := el.AssignedSlot(), 0; s != nil && i < 100; s, i = s.AssignedSlot(), i+1 {
		if b := x.trees[s.ShadowHost()]; b != nil {
			for _, n := range b.slotted {
				test(n, s.ShadowHost())
			}
		}
	}
	// ::part() rules of the outer trees.
	if _, ok := el.Attr("", "part"); ok {
		for h, i := own, 0; h != nil && i < 100; h, i = h.ShadowHost(), i+1 {
			outer := h.ShadowHost()
			if b := x.trees[outer]; b != nil {
				for _, n := range b.part {
					test(n, outer)
				}
			}
		}
	}
	m.Host, m.Scope = nil, nil
	return r
}

// blocks lists the declarations of the rules.
func blocks(list []match) []*block {
	out := make([]*block, 0, len(list)+2)
	for _, x := range list {
		out = append(out, &block{
			decls: x.n.decls, origin: x.n.origin, base: x.n.base, depth: x.depth, layer: x.n.layer.rank,
			spec: x.n.sel.Specificity(), proximity: x.proximity, order: x.n.order,
		})
	}
	return out
}

// inScope finds the nearest scoping root under which the rule matches el.
func (e *Engine) inScope(n *entry, el selector.Element) (int, bool) {
	m := &e.matcher
	var chain []*sheet.Scope
	for s := n.scope; s != nil && len(chain) < 32; s = s.outer {
		chain = append(chain, s.rule)
	}
	up := func(x selector.Element) selector.Element {
		if p := x.ParentElement(); p != nil {
			return p
		}
		return nil
	}
	// roots tries every root of scope i inside the root of the outer one.
	budget := 4096
	var roots func(i int, outer selector.Element) (int, bool)
	roots = func(i int, outer selector.Element) (int, bool) {
		s := chain[i]
		hops := 0
		for r := el; r != nil; r, hops = up(r), hops+1 {
			if budget--; budget < 0 {
				break
			}
			m.Scope = outer
			if s.Start != nil {
				if !m.Matches(s.Start, r) {
					if r == outer {
						break
					}
					continue
				}
			} else if up(r) != nil {
				// The implicit root is the tree's root element.
				continue
			}
			m.Scope = r
			limited := false
			if s.End != nil {
				for x := el; x != nil && !limited; x = up(x) {
					limited = m.Matches(s.End, x)
					if x == r {
						break
					}
				}
			}
			if !limited {
				if i == 0 {
					m.Scope = r
					if m.MatchesComplex(n.sel, el) {
						return hops, true
					}
				} else if h, ok := roots(i-1, r); ok {
					return h, true
				}
			}
			if r == outer {
				break
			}
		}
		return 0, false
	}
	return roots(len(chain)-1, nil)
}

// candidate is one declaration for one longhand.
type candidate struct {
	decl  *sheet.Declaration
	value property.Value // nil while pending
	block *block
	// seq is lower for stronger candidates.
	seq int
}

type cascaded struct {
	longhands map[property.ID][]candidate
	custom    map[string][]candidate
}

// cascade sorts the declarations of the blocks, strongest first.
func cascade(blocks []*block) cascaded {
	out := cascaded{longhands: map[property.ID][]candidate{}, custom: map[string][]candidate{}}
	seq := 0
	for _, important := range []bool{true, false} {
		slices.SortFunc(blocks, func(a, b *block) int { return compare(b, a, important) })
		for _, b := range blocks {
			for i := len(b.decls) - 1; i >= 0; i-- {
				d := &b.decls[i]
				if d.Important != important {
					continue
				}
				seq++
				switch {
				case d.Custom != "":
					out.custom[d.Custom] = append(out.custom[d.Custom], candidate{d, nil, b, seq})
				case d.Pending != nil:
					p := d.Property
					if !p.IsShorthand() {
						out.longhands[p.ID] = append(out.longhands[p.ID], candidate{d, nil, b, seq})
					}
					for _, id := range p.Longhands {
						out.longhands[id] = append(out.longhands[id], candidate{d, nil, b, seq})
					}
				default:
					for j := len(d.Set) - 1; j >= 0; j-- {
						x := d.Set[j]
						out.longhands[x.ID] = append(out.longhands[x.ID], candidate{d, x.Value, b, seq})
					}
				}
			}
		}
	}
	return out
}

// rollBack returns what is left of the candidates after revert or
// revert-layer on the first one.
func rollBack(l []candidate, keyword string) []candidate {
	from := l[0].block
	for i, c := range l[1:] {
		b := c.block
		if keyword == "revert" && b.origin < from.origin ||
			keyword == "revert-layer" && (b.origin != from.origin || b.depth != from.depth || b.layer != from.layer || b.inline != from.inline) {
			return l[i+1:]
		}
	}
	return nil
}
