package dom

import (
	"slices"
	"weak"

	"golang.org/x/net/html/atom"
)

// Equal is isEqualNode.
func (n *Node) Equal(o *Node) bool {
	if o == nil {
		return false
	}
	for a, b := n, o; ; {
		if !a.alike(b) || (a.FirstChild == nil) != (b.FirstChild == nil) {
			return false
		}
		if a.FirstChild != nil {
			a, b = a.FirstChild, b.FirstChild
			continue
		}
		for a != n && a.NextSibling == nil {
			if b.NextSibling != nil {
				return false
			}
			a, b = a.Parent, b.Parent
		}
		if a == n {
			return true
		}
		if a, b = a.NextSibling, b.NextSibling; b == nil {
			return false
		}
	}
}

func (n *Node) alike(o *Node) bool {
	if n.Type != o.Type || n.Data != o.Data || n.NamespaceURI != o.NamespaceURI || n.Target != o.Target || n.value != o.value ||
		n.Type == ElementNode && n.Prefix != o.Prefix || len(n.Attributes) != len(o.Attributes) {
		return false
	}
	return !slices.ContainsFunc(n.Attributes, func(a Attribute) bool {
		v, ok := o.GetAttributeNS(a.Namespace, a.Key)
		return !ok || v != a.Val
	})
}

// scope is the element whose namespaces apply to n.
func (n *Node) scope() *Node {
	switch n.Type {
	case ElementNode:
		return n
	case DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == ElementNode {
				return c
			}
		}
		return nil
	case DoctypeNode, DocumentFragmentNode, ShadowRootNode:
		return nil
	case AttributeNode:
		return n.OwnerElement
	}
	if n.Parent != nil && n.Parent.Type == ElementNode {
		return n.Parent
	}
	return nil
}

func (n *Node) up() *Node {
	if n.Parent != nil && n.Parent.Type == ElementNode {
		return n.Parent
	}
	return nil
}

// LookupNamespaceURI gives "" for none.
func (n *Node) LookupNamespaceURI(prefix string) string {
	for e := n.scope(); e != nil; e = e.up() {
		switch {
		case prefix == "xml":
			return XML
		case prefix == "xmlns":
			return XMLNS
		case e.NamespaceURI != "" && e.Prefix == prefix:
			return e.NamespaceURI
		}
		for _, a := range e.Attributes {
			if a.Namespace == XMLNS && (a.Prefix == "xmlns" && prefix != "" && a.Key == prefix || a.Prefix == "" && a.Key == "xmlns" && prefix == "") {
				return a.Val
			}
		}
	}
	return ""
}

// LookupPrefix gives "" for none.
func (n *Node) LookupPrefix(ns string) string {
	for e := n.scope(); e != nil && ns != ""; e = e.up() {
		if e.NamespaceURI == ns && e.Prefix != "" {
			return e.Prefix
		}
		for _, a := range e.Attributes {
			if a.Prefix == "xmlns" && a.Val == ns {
				return a.Key
			}
		}
	}
	return ""
}

// AssignedNodes lists what a slot shows. With flatten, slots among them are
// replaced by what they show, and an empty slot by its own children.
func (n *Node) AssignedNodes(flatten bool) []*Node {
	var out []*Node
	seen := 0
	todo := []*Node{n}
	for len(todo) > 0 && seen < 10_000 {
		v := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if v != n {
			if !v.Is(atom.Slot) || v.Root().Type != ShadowRootNode {
				out = append(out, v)
				continue
			}
		}
		seen++
		var list []*Node
		if root := v.Root(); root.Type == ShadowRootNode {
			for c := root.Host.FirstChild; c != nil; c = c.NextSibling {
				if c.assignedSlot() == v {
					list = append(list, c)
				}
			}
			if flatten && len(list) == 0 {
				for c := v.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == ElementNode || c.Type == TextNode {
						list = append(list, c)
					}
				}
			}
		}
		if !flatten {
			return list
		}
		slices.Reverse(list)
		todo = append(todo, list...)
	}
	return out
}

// Slot is assignedSlot, which is nil for closed trees.
func (n *Node) Slot() *Node {
	if s := n.assignedSlot(); s != nil && s.Root().ShadowMode == "open" {
		return s
	}
	return nil
}

// beside is the boundary before or after a node.
func beside(n *Node, after bool) (Boundary, error) {
	if n.Parent == nil {
		return Boundary{}, InvalidNodeTypeError
	}
	i := n.index()
	if after {
		i++
	}
	return Boundary{n.Parent, i}, nil
}

// SetStartBeside is setStartBefore and setStartAfter. SetEndBeside does the
// same for the end.
func (r *Range) SetStartBeside(n *Node, after bool) error {
	b, err := beside(n, after)
	if err != nil {
		return err
	}
	return r.SetStart(b.Container, b.Offset)
}

func (r *Range) SetEndBeside(n *Node, after bool) error {
	b, err := beside(n, after)
	if err != nil {
		return err
	}
	return r.SetEnd(b.Container, b.Offset)
}

func order(a, b Boundary) int {
	switch {
	case a == b:
		return 0
	case a.before(b):
		return -1
	}
	return 1
}

// CompareBoundary compares the end or start of r with that of other.
func (r *Range) CompareBoundary(end bool, other *Range, otherEnd bool) (int, error) {
	if r.start.Container.Root() != other.start.Container.Root() {
		return 0, WrongDocumentError
	}
	a, b := r.start, other.start
	if end {
		a = r.end
	}
	if otherEnd {
		b = other.end
	}
	return order(a, b), nil
}

// ComparePoint tells whether a point is before, in or after the range.
func (r *Range) ComparePoint(n *Node, offset int) (int, error) {
	if n.Root() != r.start.Container.Root() {
		return 0, WrongDocumentError
	}
	b := Boundary{n, offset}
	if err := b.valid(); err != nil {
		return 0, err
	}
	switch {
	case b.before(r.start):
		return -1, nil
	case r.end.before(b):
		return 1, nil
	}
	return 0, nil
}

// Intersects is intersectsNode.
func (r *Range) Intersects(n *Node) bool {
	if n.Root() != r.start.Container.Root() {
		return false
	}
	if n.Parent == nil {
		return true
	}
	i := n.index()
	return Boundary{n.Parent, i}.before(r.end) && r.start.before(Boundary{n.Parent, i + 1})
}

// AssignSlot is slot.assign: it says what a slot shows in a tree with manual
// slot assignment.
func (n *Node) AssignSlot(nodes []*Node) {
	before := n.AssignedNodes(false)
	var others []*Node
	for _, c := range nodes {
		if s := c.Slotted.Value(); s != nil && s != n {
			others = append(others, s)
		}
	}
	defer func() {
		for _, s := range others {
			signal(s)
		}
		if !slices.Equal(before, n.AssignedNodes(false)) {
			signal(n)
		}
	}()
	if root := n.Root(); root.Type == ShadowRootNode {
		defer root.Host.invalidate(Change{Kind: ChangedShadow})
		for c := root.Host.FirstChild; c != nil; c = c.NextSibling {
			if c.Slotted.Value() == n {
				c.Slotted = weak.Pointer[Node]{}
			}
		}
	}
	for _, c := range nodes {
		c.Slotted = weak.Make(n)
	}
}

// After returns the node after n and its descendants, in the tree of root.
func (n *Node) After(root *Node) *Node { return n.after(root) }
