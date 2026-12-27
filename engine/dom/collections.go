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

// NodeList is a live view. It is rebuilt on use after the children of its root
// change, or for a view of descendants after any change in the document.
type NodeList struct {
	root     *Node
	match    func(*Node) bool
	subtree  bool
	version  uint64
	document weak.Pointer[Node]
	items    []weak.Pointer[Node]
	names    map[string]weak.Pointer[Node] // see NamedItem
	static   []*Node                       // of a list that is not live
	list     func() []*Node                // instead of match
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
	if l.root == nil {
		return
	}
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
	l.items, l.names = []weak.Pointer[Node]{}, nil
	if l.list != nil {
		for _, c := range l.list() {
			l.items = append(l.items, weak.Make(c))
		}
		l.version, l.document = version, document
		return
	}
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

// StaticList makes a list that does not change.
func StaticList(nodes []*Node) *NodeList { return &NodeList{static: nodes} }

// Live makes a list of the descendants of n that match. The answer of match may
// depend only on the document.
func (n *Node) Live(match func(*Node) bool) *NodeList { return &n.elements(match).NodeList }

// LiveList makes a list that f gives. It is asked again after a change in the
// document of n.
func (n *Node) LiveList(f func() []*Node) *NodeList {
	return &NodeList{root: n, list: f, subtree: true}
}

// Changed tells live lists that something they depend on has changed.
func (n *Node) Changed() { n.invalidate() }

// Nodes returns the items.
func (l *NodeList) Nodes() []*Node {
	if l.root == nil {
		return l.static
	}
	l.refresh()
	out := make([]*Node, len(l.items))
	for i, p := range l.items {
		out[i] = p.Value()
	}
	return out
}
func (l *NodeList) Length() int {
	if l.root == nil {
		return len(l.static)
	}
	l.refresh()
	return len(l.items)
}
func (l *NodeList) Item(i int) *Node {
	if i < 0 || i >= l.Length() {
		return nil
	}
	if l.root == nil {
		return l.static[i]
	}
	return l.items[i].Value()
}

// Names lists the names of a collection in order: the ids and the name
// attributes of HTML elements.
func (l *NodeList) Names() []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range l.Nodes() {
		id, _ := e.GetAttributeNS("", "id")
		name, _ := e.GetAttributeNS("", "name")
		if e.NamespaceURI != HTML {
			name = ""
		}
		for _, s := range []string{id, name} {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}
func (l *NodeList) NamedItem(name string) *Element {
	if name == "" {
		return nil
	}
	l.refresh()
	// Every property of a collection is looked for among the names, so index them.
	if l.names == nil || l.root == nil {
		l.names = map[string]weak.Pointer[Node]{}
		for _, e := range l.Nodes() {
			id, _ := e.GetAttributeNS("", "id")
			v, _ := e.GetAttributeNS("", "name")
			if e.NamespaceURI != HTML {
				v = ""
			}
			for _, s := range []string{id, v} {
				if _, ok := l.names[s]; !ok && s != "" {
					l.names[s] = weak.Make(e)
				}
			}
		}
	}
	return l.names[name].Value()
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
		if c.NamespaceURI == HTML && c.HTMLDocument() {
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

// Tokens splits a string at ASCII whitespace.
func Tokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) })
}
func (n *Node) GetElementsByClassName(s string) *HTMLCollection {
	wanted := Tokens(s)
	return n.elements(func(c *Node) bool {
		if c.Type != ElementNode || len(wanted) == 0 {
			return false
		}
		v, _ := c.GetAttributeNS("", "class")
		actual := Tokens(v)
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

// Version changes with everything in the tree of the document.
func (n *Node) Version() uint64 { return n.version }
