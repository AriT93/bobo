package html

import (
	"slices"

	"github.com/AriT93/bobo/engine/dom"
	a "golang.org/x/net/html/atom"
)

// MaxDepth bounds the stack of open elements and, as in Chrome, the depth of
// the tree: a node that would go deeper becomes a sibling of its parent.
const MaxDepth = 512

// maxFormatting bounds the list of active formatting elements. Every entry can
// be reopened again and again, so this limits how much a few bytes can build.
const maxFormatting = 64

// limit returns where n goes instead of parent. Text stays in the current node
// and template contents keep what is theirs, as in Chrome.
func (p *parser) limit(parent, n *Node) *Node {
	if n.Type == TextNode || parent.Parent == nil {
		return parent
	}
	if len(p.oe) >= MaxDepth {
		return parent.Parent
	}
	// Once elements have been forgotten the stack no longer tells the depth.
	if p.forgot {
		depth := 0
		for v := parent; v != nil && depth <= MaxDepth; depth++ {
			if v.Parent != nil {
				v = v.Parent
			} else {
				v = v.Host
			}
		}
		if depth > MaxDepth {
			return parent.Parent
		}
	}
	return parent
}

// trim shortens the stacks between tokens.
func (p *parser) trim() {
	for len(p.oe) > MaxDepth {
		p.forget()
	}
	if extra := len(p.afe) - maxFormatting; extra > 0 {
		for _, n := range p.afe[:extra] {
			delete(p.formatting, n)
		}
		p.afe = slices.Delete(p.afe, 0, extra)
	}
}

// forget drops one of the oldest open elements. It stays in the tree. Tables,
// templates and the like are kept while there is anything else to drop, since
// the insertion modes rely on them.
func (p *parser) forget() {
	// html, and body or head, stay.
	i := 2
	for j := i; j < len(p.oe)-1; j++ {
		if !structural(p.oe[j]) {
			i = j
			break
		}
	}
	n := p.oe[i]
	p.oe = slices.Delete(p.oe, i, i+1)
	p.removeFormatting(n)
	if n.NamespaceURI == dom.HTML && n.DataAtom == a.Template && len(p.templateStack) > 0 {
		p.templateStack = slices.Delete(p.templateStack, 0, 1)
	}
	p.forgot = true
}

func structural(n *Node) bool {
	if n.NamespaceURI != dom.HTML {
		return false
	}
	switch n.DataAtom {
	case a.Template, a.Table, a.Tbody, a.Thead, a.Tfoot, a.Tr, a.Td, a.Th, a.Caption, a.Colgroup, a.Select, a.Frameset:
		return true
	}
	return false
}

// overBudget reports whether reopened and cloned formatting elements have
// outgrown the input. Ordinary pages stay far below this.
func (p *parser) overBudget() bool {
	return p.rebuilt > 100_000+2*p.tokenizer.consumed
}
