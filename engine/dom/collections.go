package dom

import (
	"strings"
	"weak"
)

type Position uint8

const (
	Disconnected Position = 1 << iota
	Preceding
	Following
	Contains
	ContainedBy
	ImplementationSpecific
)

func (n *Node) CompareDocumentPosition(other *Node) Position {
	if n == other {
		return 0
	}
	a, b := n, other
	if a.OwnerElement != nil {
		a = a.OwnerElement
	}
	if b.OwnerElement != nil {
		b = b.OwnerElement
	}
	if a == b {
		if a == n {
			return Following | ContainedBy
		}
		if b == other {
			return Preceding | Contains
		}
		if a.attrIndex(n.NamespaceURI, n.Data) < a.attrIndex(other.NamespaceURI, other.Data) {
			return Following | ImplementationSpecific
		}
		return Preceding | ImplementationSpecific
	}
	if a.Root() != b.Root() {
		// A stable order for disconnected trees without retaining their roots.
		if a.Root().order() < b.Root().order() {
			return Disconnected | Following | ImplementationSpecific
		}
		return Disconnected | Preceding | ImplementationSpecific
	}
	if a.Contains(b) {
		if n != a {
			return Following
		}
		return Following | ContainedBy
	}
	if b.Contains(a) {
		if other != b {
			return Preceding
		}
		return Preceding | Contains
	}
	x, y := a, b
	dx, dy := 0, 0
	for v := x; v != nil; v = v.Parent {
		dx++
	}
	for v := y; v != nil; v = v.Parent {
		dy++
	}
	for ; dx > dy; dx-- {
		x = x.Parent
	}
	for ; dy > dx; dy-- {
		y = y.Parent
	}
	for x.Parent != y.Parent {
		x = x.Parent
		y = y.Parent
	}

	for c := x.NextSibling; c != nil; c = c.NextSibling {
		if c == y {
			return Following
		}
	}
	return Preceding
}

func (n *Node) GetElementById(id string) *Element {
	if id != "" {
		for c := n.FirstChild; c != nil; c = c.Next(n) {
			if v, ok := c.GetAttributeNS("", "id"); ok && v == id && c.Type == ElementNode {
				return c
			}
		}
	}
	return nil
}

// NodeList is a live view. It is rebuilt on use after the children of its root
// change, or for a view of descendants after any change in the document.
type NodeList struct {
	root     *Node
	match    func(*Node) bool
	subtree  bool
	version  uint64
	document weak.Pointer[Node]
	items    []weak.Pointer[Node]
}
type HTMLCollection struct{ NodeList }

func (n *Node) ChildNodes() *NodeList { return &NodeList{root: n} }
func (n *Node) Children() *HTMLCollection {
	return &HTMLCollection{NodeList{root: n, match: func(c *Node) bool { return c.Type == ElementNode }}}
}
func (n *Node) elements(match func(*Node) bool) *HTMLCollection {
	return &HTMLCollection{NodeList{root: n, match: match, subtree: true}}
}
func (l *NodeList) refresh() {
	version, document := l.root.childVersion, weak.Pointer[Node]{}
	if l.subtree {
		if d := l.root.Document(); d != nil {
			version, document = d.version, weak.Make(d)
		} else {
			l.items = nil
		}
	}
	if l.items != nil && version == l.version && document == l.document {
		return
	}
	l.items = []weak.Pointer[Node]{}
	for c := l.root.FirstChild; c != nil; {
		if l.match == nil || l.match(c) {
			l.items = append(l.items, weak.Make(c))
		}
		if l.subtree {
			c = c.Next(l.root)
		} else {
			c = c.NextSibling
		}
	}
	l.version, l.document = version, document
}
func (l *NodeList) Length() int { l.refresh(); return len(l.items) }
func (l *NodeList) Item(i int) *Node {
	l.refresh()
	if i < 0 || i >= len(l.items) {
		return nil
	}
	return l.items[i].Value()
}
func (l *HTMLCollection) NamedItem(name string) *Element {
	if name == "" {
		return nil
	}
	l.refresh()
	for _, ptr := range l.items {
		e := ptr.Value()
		if id, _ := e.GetAttributeNS("", "id"); id == name {
			return e
		}
		if v, _ := e.GetAttributeNS("", "name"); e.NamespaceURI == HTML && v == name {
			return e
		}
	}
	return nil
}
func (n *Node) GetElementsByTagName(name string) *HTMLCollection {
	htmlName := lower(name)
	return n.elements(func(c *Node) bool {
		if c.Type != ElementNode {
			return false
		}
		if name == "*" {
			return true
		}
		tag := c.Data
		if c.Prefix != "" {
			tag = c.Prefix + ":" + tag
		}
		if c.NamespaceURI == HTML {
			return tag == htmlName
		}
		return tag == name
	})
}
func (n *Node) GetElementsByTagNameNS(ns, name string) *HTMLCollection {
	return n.elements(func(c *Node) bool {
		return c.Type == ElementNode && (ns == "*" || ns == c.NamespaceURI) && (name == "*" || name == c.Data)
	})
}
func classes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) })
}
func (n *Node) GetElementsByClassName(s string) *HTMLCollection {
	wanted := classes(s)
	return n.elements(func(c *Node) bool {
		if c.Type != ElementNode || len(wanted) == 0 {
			return false
		}
		v, _ := c.GetAttributeNS("", "class")
		actual := classes(v)
		for _, w := range wanted {
			found := false
			for _, a := range actual {
				if a == w || c.Document() != nil && c.Document().Mode == Quirks && lower(a) == lower(w) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	})
}
