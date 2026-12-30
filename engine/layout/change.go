package layout

import (
	"cmp"
	"slices"
	"strings"
	"weak"

	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/style"
	"github.com/AriT93/bobo/engine/dom"
	"golang.org/x/net/html/atom"
)

// A view hears of each change of its document at once and only notes what it can
// affect: marks for styles, and nodes whose boxes have to be made again. The
// next question does the work. What is not noted keeps its style, its boxes and
// their layout.

// mark tells which styles below an element have to be computed again.
type mark uint8

const (
	markSelf mark = 1 << iota
	markBelow
	markKids
	markKidsBelow
	// markPath is set above every other mark.
	markPath
)

// watch makes the document tell the view about changes, as long as the view is
// in use.
func (v *View) watch() {
	p := weak.Make(v)
	d := v.doc
	if v.blind = d.Info == nil; v.blind {
		return
	}
	d.Info.Watchers = append(d.Info.Watchers, func(c dom.Change) bool {
		v := p.Value()
		if v != nil {
			v.changed(c)
		}
		return v != nil
	})
}

func (v *View) known(n *dom.Node) bool {
	if n == nil || n.Type != dom.ElementNode {
		return false
	}
	_, ok := v.engine.Known(n)
	return ok
}

// changed notes what a change can affect. An element without a style has
// nothing that could be out of date, and neither has anything below it.
func (v *View) changed(c dom.Change) {
	if v.engine == nil || v.dirty {
		return
	}
	if v.failed != nil || c.Node == v.doc && c.Child != nil {
		v.dirty = true
		return
	}
	d := v.engine.Dependencies()
	n := c.Node
	if n.Type == dom.ShadowRootNode {
		n = n.Host
	}
	switch c.Kind {
	case dom.Inserted, dom.Removed:
		// A slot counts wherever it is, even in what is not rendered.
		if root := c.Node.Root(); root.Type == dom.ShadowRootNode && v.known(root.Host) && hasSlot(c.Child) {
			v.reassign(root.Host)
		}
		if c.Child.Type != dom.ElementNode && c.Child.Type != dom.TextNode && c.Child.Type != dom.CDATASectionNode {
			return
		}
		if !v.known(n) {
			// A node leaving a rendered slot can enter an unrendered part
			// of the light tree. Its old flattened style is no longer valid.
			v.forget(c.Child)
			return
		}
		if c.Child.Type == dom.ElementNode {
			v.all = v.all || d.Has
			v.markSiblings(n, d.Position)
			if v.tree != nil && v.tree.numbered {
				v.renumber[n] = true
			}
		}
		v.formed(d, n, c.Child)
		v.forget(c.Child)
		v.apply(n, d.Empty)
		v.reflow(n)
	case dom.ChangedText:
		n = c.Node.Parent
		if n != nil && n.Type == dom.ShadowRootNode {
			n = n.Host
		}
		if v.known(n) {
			v.formed(d, n, nil)
			v.apply(n, d.Empty)
			v.reflow(n)
		}
	case dom.ChangedAttribute:
		if n.Data == "slot" && c.Name == "name" {
			if root := n.Root(); root.Type == dom.ShadowRootNode {
				v.reassign(root.Host)
			}
		}
		// Siblings can have a style when n has none.
		if v.known(n) || v.known(n.Parent) || n.Parent != nil && v.known(n.Parent.Host) {
			v.attribute(d, n, c)
		}
	case dom.ChangedState:
		// States can depend on each other, as those of radio buttons do.
		v.all = v.all || d.States != 0
		if v.known(n) {
			v.remake(n)
		}
	case dom.ChangedShadow:
		if v.known(n) {
			v.all = v.all || d.Has
			v.mark(n, markSelf)
			v.reassign(n)
			v.remake(n)
		}
	}
}

// formed is for states that follow from the controls in a form, and from the
// text in a textarea or option.
func (v *View) formed(d *selector.Dependencies, n, child *dom.Node) {
	const states = selector.StateValid | selector.StateInvalid | selector.StateUserValid | selector.StateUserInvalid | selector.StatePlaceholderShown
	if v.all || d.States&states == 0 {
		return
	}
	is := func(x *dom.Node) {
		switch x.DataAtom {
		case atom.Input, atom.Textarea, atom.Select, atom.Option, atom.Button:
			v.all = true
		}
	}
	is(n)
	if child != nil && child.Type == dom.ElementNode {
		each(child, is)
	}
}

// stateful are the attributes that states follow from, of the element or of
// others.
var stateful = map[string]bool{
	"disabled": true, "checked": true, "selected": true, "multiple": true, "type": true, "value": true, "min": true, "max": true,
	"step": true, "pattern": true, "required": true, "readonly": true, "contenteditable": true, "placeholder": true, "form": true,
	"name": true, "open": true, "minlength": true, "maxlength": true, "size": true, "muted": true, "popover": true, "novalidate": true,
}

func (v *View) attribute(d *selector.Dependencies, n *dom.Node, c dom.Change) {
	name := strings.ToLower(c.Name)
	r := d.Attrs[name]
	value, _ := n.GetAttributeNS(c.Namespace, c.Name)
	old := ""
	if c.Old != nil {
		old = *c.Old
	}
	switch name {
	case "class":
		was, is := strings.Fields(strings.ToLower(old)), strings.Fields(strings.ToLower(value))
		count := map[string]int{}
		for _, w := range was {
			count[w] |= 1
		}
		for _, w := range is {
			count[w] |= 2
		}
		for w, k := range count {
			// Case can matter: Foo and foo are the same here.
			if k != 3 || !strings.Contains(old, w) || !strings.Contains(value, w) {
				r |= d.Classes[w]
			}
		}
	case "id":
		r |= d.IDs[strings.ToLower(old)] | d.IDs[strings.ToLower(value)]
		if d.States&selector.StateTarget != 0 {
			r = selector.ReachAll
		}
	case "slot":
		if p := n.Parent; p != nil && p.Shadow != nil {
			v.forget(n)
			v.reflow(p)
		}
	case "part", "exportparts":
		if d.Shadow {
			r = selector.ReachAll
		}
	case "lang":
		if d.Lang {
			r = selector.ReachAll
		}
		r |= selector.ReachSelf
	case "dir":
		if d.Dir {
			r = selector.ReachAll
		}
		r |= selector.ReachSelf
	default:
		if stateful[name] && d.States&^(selector.StateLink|selector.StateHover|selector.StateActive|selector.StateFocus|selector.StateFocusVisible|selector.StateFocusWithin) != 0 {
			r = selector.ReachAll
		}
		if strings.HasPrefix(name, "data-") || strings.HasPrefix(name, "aria-") {
			break
		}
		// Presentational hints, some from the table around a cell.
		r |= selector.ReachSelf
		switch n.Data {
		case "table", "thead", "tbody", "tfoot", "tr", "colgroup", "ol", "ul", "fieldset":
			r |= selector.ReachBelow
		}
		if name != "style" && name != "title" && name != "role" && name != "href" {
			v.remake(n)
		}
		if (name == "value" || name == "start" || name == "reversed") && v.tree != nil && v.tree.numbered {
			v.renumber[n] = true
			if p := flatParent(n); p != nil {
				v.renumber[p] = true
			}
		}
	}
	if v.tree != nil && v.tree.attrs[name] {
		v.remake(n)
	}
	v.apply(n, r)
}

// apply marks what a change of n reaches.
func (v *View) apply(n *dom.Node, r selector.Reach) {
	if r&selector.ReachAll != 0 {
		v.all = true
	}
	switch known := v.known(n); {
	case known && r&selector.ReachBelow != 0:
		v.mark(n, markSelf|markBelow)
	case known && r&selector.ReachSelf != 0:
		v.mark(n, markSelf)
	}
	if r&selector.ReachSiblings != 0 {
		p := n.Parent
		if p != nil && p.Type == dom.ShadowRootNode {
			p = p.Host
		}
		v.markSiblings(p, r&^selector.ReachSiblings|selector.ReachSelf)
	}
}

// markSiblings marks the children of p as one of them would be for r.
func (v *View) markSiblings(p *dom.Node, r selector.Reach) {
	switch {
	case r&selector.ReachAll != 0:
		v.all = true
	case r == 0 || !v.known(p):
	case r&selector.ReachBelow != 0:
		v.mark(p, markKidsBelow)
	default:
		v.mark(p, markKids)
	}
	if v.known(p) && p.Shadow != nil && r != 0 {
		// Children of a host are in the trees of their slots.
		v.mark(p, markBelow)
	}
}

func (v *View) mark(n *dom.Node, m mark) {
	v.marks[n] |= m
	for p := flatParent(n); p != nil && v.marks[p]&markPath == 0; p = flatParent(p) {
		v.marks[p] |= markPath
	}
}

// remake notes that n itself has other boxes.
func (v *View) remake(n *dom.Node) {
	if v.tree != nil && v.known(n) {
		v.redo[n] = true
	}
}

// reflow notes that the content of n has other boxes.
func (v *View) reflow(n *dom.Node) {
	if v.tree == nil {
		return
	}
	v.content[n] = true
	if n.Shadow != nil {
		// Children show in slots, which can be in boxes that would be kept.
		each(n.Shadow, func(x *dom.Node) {
			if x.Type == dom.ElementNode && x.Data == "slot" {
				v.content[x] = true
			}
		})
	}
}

// each calls f for n and all below it, with shadow trees.
func each(n *dom.Node, f func(*dom.Node)) {
	stack := []*dom.Node{n}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		f(x)
		if x.Shadow != nil {
			stack = append(stack, x.Shadow)
		}
		for c := x.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
}

func hasSlot(n *dom.Node) (found bool) {
	each(n, func(x *dom.Node) { found = found || x.Data == "slot" && x.Type == dom.ElementNode })
	return found
}

// forget drops all that is kept about n and what is below it.
func (v *View) forget(n *dom.Node) {
	each(n, func(x *dom.Node) {
		if x.Type == dom.ElementNode {
			v.engine.Forget(x)
			delete(v.marks, x)
			delete(v.redo, x)
			delete(v.content, x)
			delete(v.renumber, x)
		}
		if v.tree != nil {
			delete(v.tree.boxes, x)
			delete(v.tree.contents, x)
		}
	})
}

// reassign is for a host whose slots may show other nodes.
func (v *View) reassign(host *dom.Node) {
	if host == nil || !v.known(host) {
		return
	}
	for c := host.FirstChild; c != nil; c = c.NextSibling {
		v.forget(c)
	}
	if host.Shadow != nil {
		v.forget(host.Shadow)
	}
	v.reflow(host)
}

// layoutProperties are those that sty is made from.
var layoutProperties []bool

func differs(a, b *style.Computed) bool {
	if a == nil || b == nil {
		return a != b
	}
	return a.Differs(b, layoutProperties)
}

// flatChildren calls f for the elements that inherit from el.
func flatChildren(w *work, el *dom.Node, f func(*dom.Node)) {
	kids := func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			w.step(1)
			if c.Type == dom.ElementNode && flatParent(c) == el {
				f(c)
			}
		}
	}
	if el.Shadow != nil {
		kids(el.Shadow)
	}
	kids(el)
	if el.Data == "slot" {
		if root := el.Root(); root.Type == dom.ShadowRootNode {
			kids(root.Host)
		}
	}
}

// restyle computes the styles again that the marks are for, from the root down,
// and notes the elements that need other boxes.
func (v *View) restyle(w *work) {
	root := v.root()
	if root == nil || !v.all && len(v.marks) == 0 {
		return
	}
	type frame struct {
		el *dom.Node
		m  mark
		// taken limits it to an element whose style has values of the parent's.
		taken bool
	}
	first := mark(0)
	if v.all {
		first = markSelf | markBelow
	}
	stack := []frame{{root, first, false}}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		old, ok := v.engine.Known(f.el)
		if !ok {
			continue
		}
		w.step(1)
		m := f.m | v.marks[f.el]
		if f.taken && old.Element.UsesParent() {
			m |= markSelf
		}
		next := frame{m: 0}
		if m&(markSelf|markBelow) != 0 {
			now := v.engine.Restyle(f.el)
			if old != now {
				if f.el == root && (now.Element.FontSize() != old.Element.FontSize() || now.Element.LineHeight() != old.Element.LineHeight()) {
					m |= markBelow // the units rem and rlh
				}
				if !old.Element.ChildrenKeep(now.Element) {
					next.m |= markSelf
				}
				next.taken = old.Element != now.Element
				if differs(old.Element, now.Element) || differs(old.Before, now.Before) || differs(old.After, now.After) {
					v.remake(f.el)
				}
			}
		}
		if m&(markBelow|markKidsBelow) != 0 {
			next.m |= markSelf | markBelow
		}
		if m&markKids != 0 {
			next.m |= markSelf
		}
		if next.m == 0 && !next.taken && m&markPath == 0 {
			continue
		}
		flatChildren(w, f.el, func(c *dom.Node) {
			if next.m != 0 || next.taken || v.marks[c] != 0 {
				next.el = c
				stack = append(stack, next)
			}
		})
	}
}

func (v *View) root() *dom.Node {
	for c := v.doc.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == dom.ElementNode {
			return c
		}
	}
	return nil
}

// settle forgets what was noted.
func (v *View) settle() {
	v.redo, v.content, v.renumber = map[*dom.Node]bool{}, map[*dom.Node]bool{}, map[*dom.Node]bool{}
}

// container reports whether the content of a box can be made again without that
// of its parent.
func (b *box) container() bool {
	switch b.kind {
	case kBlock, kFlex, kGrid, kTable, kCell, kCaption:
		return b.el != nil && b.pseudo == "" && !b.s.inlineBox()
	}
	return false
}

// inlineBox reports whether an element with the style is an inline box, unless
// its parent makes it an item.
func (s *sty) inlineBox() bool {
	return s.display == dFlow && s.inline && !s.listItem && !s.outOfFlow() && s.float == noFloat
}

// regenerate makes the boxes again that the notes are for, and keeps the others.
// It reports false when all have to be made again.
func (v *View) regenerate(w *work) bool {
	t := v.tree
	if t.root == nil || t.sequential {
		return false
	}
	g := v.generator(w, t)
	g.partial, g.stale = true, map[*dom.Node]bool{}
	var roots []*dom.Node
	seen := map[*dom.Node]bool{}
	// climb finds the nearest box around n that can be filled again. The boxes
	// on the way cannot be kept.
	climb := func(n *dom.Node) {
		for ; n != nil && !seen[n]; n = flatParent(n) {
			w.step(1)
			s, ok := v.engine.Known(n)
			if !ok || n != t.root.el && v.styleOf(s.Element).display == dNone {
				return
			}
			seen[n] = true
			if b := t.boxes[n]; !g.stale[n] && b != nil && b.next == nil && b.container() {
				roots = append(roots, n)
				return
			}
			g.stale[n] = true
		}
	}
	for n := range v.redo {
		g.stale[n] = true
	}
	if g.stale[t.root.el] {
		return false
	}
	for n := range v.renumber {
		v.content[n] = true
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			g.stale[c] = true
		}
	}
	for n := range v.redo {
		climb(flatParent(n))
	}
	for n := range v.content {
		climb(n)
	}
	// The outer ones come first, so that nothing is made in a box that goes.
	depths := make(map[*dom.Node]int, len(roots))
	for _, n := range roots {
		for p := n; p != nil; p = flatParent(p) {
			w.step(1)
			depths[n]++
		}
	}
	slices.SortFunc(roots, func(a, b *dom.Node) int { return cmp.Compare(depths[a], depths[b]) })
	first := g.gen
	for _, n := range roots {
		b := t.boxes[n]
		if b == nil || b.gen >= first && b.gen%2 == 0 {
			continue // it is gone, or new
		}
		depth := depths[n]
		t.gen += 2
		g.gen = t.gen
		old := b.kids
		b.kids, b.ifc, b.marker = nil, false, false
		g.finish(b, g.content(b, n, b.s, depth))
		if g.restart {
			return false
		}
		g.adopt(b)
		g.sweep(old)
		for x := b; x != nil; x = x.parent {
			x.reset()
		}
	}
	return true
}

// adopt sets the parents of new boxes and of those that got another one.
func (g *generator) adopt(root *box) {
	type frame struct {
		b        *box
		vertical bool
	}
	vertical := false
	for p := root.parent; p != nil && !vertical; p = p.parent {
		vertical = p.s.writingMode != horizontalTB
	}
	stack := []frame{{root, vertical}}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		b := f.b
		vertical := f.vertical || b.s.writingMode != horizontalTB
		for _, k := range b.kids {
			if k.gen == g.gen+1 {
				// An item of a flex or grid container is laid out in another way.
				if k.parent == nil || k.parent.kind != b.kind && (k.parent.kind == kFlex || k.parent.kind == kGrid || b.kind == kFlex || b.kind == kGrid) {
					k.reset()
				}
				k.parent = b
				if g.v.vertical {
					k.resetOrthogonal()
				}
				if vertical {
					// A reused descendant can keep its layout result, but its
					// collapsed margin set depends on siblings and ancestors.
					k.hasTop = false
					stack = append(stack, frame{k, vertical})
				}
				continue
			}
			k.parent = b
			stack = append(stack, frame{k, vertical})
		}
	}
}

// sweep takes boxes that were not used again out of the index.
func (g *generator) sweep(old []*box) {
	stack := slices.Clone(old)
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if b.gen >= g.gen {
			continue
		}
		g.work.step(1)
		n := b.node
		if n == nil {
			n = b.el
		}
		if have := g.t.boxes[n]; b.pseudo == "" && have != nil && have.gen == b.gen {
			delete(g.t.boxes, n)
		}
		stack = append(stack, b.kids...)
	}
}

// resetOrthogonal forgets the layout of the vertical blocks in horizontal
// ones, and of what they are in. The heights of all ancestors limit them.
func (b *box) resetOrthogonal() bool {
	found := b.s.writingMode != horizontalTB && b.parent != nil && b.parent.s.writingMode == horizontalTB
	for _, k := range b.kids {
		if k.resetOrthogonal() {
			found = true
		}
	}
	if found {
		b.reset()
	}
	return found
}

// reset forgets the layout of a box.
func (b *box) reset() {
	b.results, b.isDone, b.hasIntr, b.hasTop, b.items = nil, false, false, false, nil
}

// of returns the boxes of an element or text node, in order.
func (t *tree) of(n *dom.Node) []*box {
	var out []*box
	for b := t.boxes[n]; b != nil; b = b.next {
		out = append(out, b)
	}
	return out
}

// hasContents reports whether el is rendered with display: contents.
func (v *View) hasContents(el *dom.Node) bool {
	for v.tree.contents[el] {
		p := flatParent(el)
		// A replaced element or break with display: contents suppresses
		// its children, including contents entries from an earlier layout.
		if v.tree.contents[p] && suppressesContents(p) {
			return false
		}
		if b := v.tree.boxes[p]; b != nil {
			return b.kind != kReplaced && !b.s.contentHidden
		}
		el = p
	}
	return false
}
