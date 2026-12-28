package layout

import (
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
)

// collector gathers rendered text (HTML §3.2.7). Required line breaks are kept
// as counts until the end.
type collector struct {
	l            *layouter
	target, root *dom.Node
	// on is set while inside the target.
	on    bool
	parts []textPart
	depth int
}

type textPart struct {
	s      string
	breaks int
	// atom marks the edge of an atomic box, which keeps the space before it.
	atom bool
	// space marks a part that ends in a collapsible space, which goes away
	// at the end of a line.
	space bool
}

func (c *collector) text(s string, collapsible bool) {
	if c.on && s != "" {
		c.parts = append(c.parts, textPart{s: s, space: collapsible && strings.HasSuffix(s, " ")})
	}
}

func (c *collector) require(n int) {
	if c.on && n > 0 {
		// Runs of breaks are one, so that trim stays short.
		if i := len(c.parts) - 1; i >= 0 && c.parts[i].breaks > 0 {
			c.parts[i].breaks = max(c.parts[i].breaks, n)
			return
		}
		c.parts = append(c.parts, textPart{breaks: n})
	}
}

func (c *collector) atom() {
	if c.on {
		c.parts = append(c.parts, textPart{atom: true})
	}
}

// trim drops the collapsible space at the end of a line that started at part
// from.
func (c *collector) trim(from int) {
	for i := len(c.parts) - 1; i >= from; i-- {
		p := &c.parts[i]
		if p.atom {
			return
		}
		if p.breaks > 0 {
			continue
		}
		if p.space {
			p.s, p.space = p.s[:len(p.s)-1], false
		}
		return
	}
}

func breaksOf(b *box) int {
	switch {
	case !b.principal() || b.s.hidden && b.el.Data == "p":
		return 0
	case b.el.NamespaceURI == dom.HTML && b.el.Data == "p":
		return 2
	case b.kind == kCaption:
		return 1
	case b.kind == kBlock || b.kind == kFlex || b.kind == kGrid || b.kind == kTable || b.kind == kReplaced:
		if !b.s.inline {
			return 1
		}
	}
	return 0
}

// box walks one box that is not part of the line it is in.
func (c *collector) box(b *box) {
	c.l.step(1)
	if c.depth++; c.depth > 3*MaxDepth {
		return
	}
	defer func() { c.depth-- }()
	entered := false
	if !c.on && b.el == c.target && b.pseudo == "" && b.node == nil {
		c.on, entered = true, true
	}
	n := breaksOf(b)
	if n > 0 {
		c.trim(0)
	}
	c.require(n)
	atomic := b.atomic()
	if atomic {
		c.atom()
	}
	switch {
	case b.kind == kReplaced:
		switch {
		case b.s.hidden:
		case b.el.Data == "select":
			c.options(b.el)
		case b.el.Data == "svg":
			for x := b.el.FirstChild; x != nil; x = x.Next(b.el) {
				c.l.step(1)
				if x.Type == dom.ElementNode && x.Data == "text" && x.Parent.Data != "defs" {
					c.text(x.TextContent(), false)
				}
			}
		}
	case b.ifc:
		c.items(b)
	default:
		for _, k := range b.kids {
			c.box(k)
		}
	}
	if atomic {
		c.atom()
	}
	// Cells are separated by tabs and rows by line breaks. The target itself
	// ends with neither.
	if b.kind == kCell && b.parent != nil && !entered {
		if i := slices.Index(b.parent.kids, b); i >= 0 && slices.ContainsFunc(b.parent.kids[i+1:], func(k *box) bool { return k.kind == kCell }) {
			c.trim(0)
			c.text("\t", false)
		}
	}
	if b.kind == kRow && !entered && !c.lastRow(b) {
		c.trim(0)
		c.text("\n", false)
	}
	if n > 0 {
		c.trim(0)
	}
	c.require(n)
	if entered {
		c.on = false
	}
}

func (c *collector) lastRow(row *box) bool {
	g := row.parent
	if g == nil || g.parent == nil {
		return true
	}
	i := slices.Index(g.kids, row)
	if slices.ContainsFunc(g.kids[i+1:], func(k *box) bool { return k.kind == kRow }) {
		return false
	}
	t := g.parent
	j := slices.Index(t.kids, g)
	for _, later := range t.kids[j+1:] {
		if later.kind == kRowGroup && slices.ContainsFunc(later.kids, func(k *box) bool { return k.kind == kRow }) {
			return false
		}
	}
	return true
}

// light reports whether the node is in the target's own tree. Shadow trees
// are not part of innerText.
func (c *collector) light(n *dom.Node) bool { return n == nil || n.Root() == c.root }

// options gives each option of a select a line of its own.
func (c *collector) options(el *dom.Node) {
	for o := el.FirstChild; o != nil; o = o.Next(el) {
		c.l.step(1)
		if o.Type == dom.ElementNode && (o.Data == "option" || o.Data == "optgroup") {
			c.require(1)
			if o.Data == "option" {
				c.option(o)
				c.require(1)
			}
		}
	}
}

// option adds the text of an option, with its blocks on lines of their own.
func (c *collector) option(o *dom.Node) {
	var b strings.Builder
	flush := func() {
		c.text(strings.Join(strings.Fields(b.String()), " "), false)
		b.Reset()
	}
	for n := o.FirstChild; n != nil; n = n.Next(o) {
		c.l.step(1)
		switch {
		case n.Type == dom.TextNode:
			b.WriteString(n.Data)
		case n.Type == dom.ElementNode && n.Data == "div":
			flush()
			c.require(1)
		}
	}
	flush()
}

// under reports whether the node is the target or in it.
func (c *collector) under(n *dom.Node) bool {
	for i := 0; n != nil && i < 4*MaxDepth; i++ {
		if n == c.target {
			return true
		}
		if n.Type == dom.ShadowRootNode {
			n = n.Host
		} else {
			n = n.Parent
		}
	}
	return false
}

// items walks the inline content of a block container.
func (c *collector) items(b *box) {
	items := c.l.items(b).items
	from := len(c.parts)
	for i := range items {
		c.l.step(1)
		it := &items[i]
		own := it.b.el == c.target && it.b.pseudo == "" && it.b.node == nil
		node := it.b.node
		if node == nil {
			node = it.b.el
		}
		visible := !it.b.s.hidden && it.b.pseudo == "" && c.light(node)
		// Text that is on the line but not collected keeps the space
		// before it.
		if it.kind == iText && (!visible || !c.on) && strings.TrimSpace(it.text) != "" {
			c.parts = append(c.parts, textPart{atom: true})
		}
		switch it.kind {
		case iOpen:
			if own && !it.b.noStart {
				c.on = true
			}
			if it.b.principal() && it.b.el.Data == "p" {
				c.require(2)
			}
		case iClose:
			if it.b.principal() && it.b.el.Data == "p" {
				c.require(2)
			}
			if own && !it.b.noEnd {
				c.on = false
			}
		case iText, iTab:
			if visible {
				c.text(it.text, !it.b.s.preserveSpace)
			}
		case iBreak:
			c.trim(from)
			if visible {
				c.text("\n", false)
			}
		case iAtomic, iFloat, iOut:
			c.box(it.b)
		}
	}
	c.trim(from)
}

// contents walks the boxes of the nodes under a target that has no box of its own,
// because of display: contents.
func (c *collector) contents(b *box) {
	c.on = false
	var walk func(*box, int)
	walk = func(b *box, depth int) {
		c.l.step(1)
		if depth > 3*MaxDepth {
			return
		}
		if b.kind != kText && b.el != nil && b.pseudo == "" && c.under(b.el) {
			c.on = true
			c.box(b)
			c.on = false
			return
		}
		if b.ifc {
			items := c.l.items(b).items
			for i := 0; i < len(items); i++ {
				c.l.step(1)
				it := &items[i]
				switch {
				case (it.kind == iText || it.kind == iTab || it.kind == iBreak) && it.b.node != nil && c.under(it.b.node):
					c.on = true
					if !it.b.s.hidden && c.light(it.b.node) {
						c.text(it.text, !it.b.s.preserveSpace)
					}
					c.on = false
				case it.kind == iAtomic || it.kind == iFloat || it.kind == iOut || it.kind == iOpen && c.under(it.b.el):
					if it.kind != iOpen {
						walk(it.b, depth+1)
						continue
					}
					c.on = true
				case it.kind == iClose && c.under(it.b.el):
					c.on = false
				}
			}
			return
		}
		for _, k := range b.kids {
			walk(k, depth+1)
		}
	}
	walk(b, 0)
}

func (c *collector) String() string {
	var b strings.Builder
	pending := 0
	for _, p := range c.parts {
		switch {
		case p.breaks > 0:
			pending = max(pending, p.breaks)
		case p.s != "":
			if b.Len() > 0 {
				for range pending {
					b.WriteByte('\n')
				}
			}
			pending = 0
			b.WriteString(p.s)
		}
	}
	return b.String()
}

// InnerText returns what the innerText and outerText getters return (HTML
// §3.2.7). An element that is not rendered gives its text content.
func (v *View) InnerText(el *dom.Node) (string, error) {
	boxes, err := v.boxesOf(el)
	if err != nil {
		return "", err
	}
	if !v.connected(el) || len(boxes) == 0 && !v.hasContents(el) {
		return el.TextContent(), nil
	}
	l := v.newLayouter()
	c := &collector{l: l, target: el, root: el.Root()}
	err = v.guard(&l.work, func() {
		// The block container that holds the element.
		container := func(b *box) *box {
			for b.parent != nil && (b.kind == kInline || b.el == nil) {
				b = b.parent
			}
			return b
		}
		switch {
		case len(boxes) == 0:
			for p := flatParent(el); p != nil; p = flatParent(p) {
				if pb := v.tree.boxes[p]; pb != nil {
					c.contents(container(pb))
					return
				}
			}
			if v.tree.root != nil {
				c.contents(v.tree.root)
			}
		case boxes[0].kind == kInline:
			c.box(container(boxes[0]))
		default:
			c.box(boxes[0])
		}
	})
	return c.String(), err
}
