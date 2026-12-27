package dom

import "github.com/AriT93/bobo/engine/css/selector"

var _ selector.Element = (*Node)(nil)

func element(n *Node) selector.Element {
	if n != nil && n.Type == ElementNode {
		return n
	}
	return nil
}
func (n *Node) FirstElement() selector.Element {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == ElementNode {
			return c
		}
	}
	return nil
}
func (n *Node) ParentElement() selector.Element { return element(n.Parent) }
func (n *Node) PreviousElement() selector.Element {
	for c := n.PrevSibling; c != nil; c = c.PrevSibling {
		if c.Type == ElementNode {
			return c
		}
	}
	return nil
}
func (n *Node) NextElement() selector.Element {
	for c := n.NextSibling; c != nil; c = c.NextSibling {
		if c.Type == ElementNode {
			return c
		}
	}
	return nil
}
func (n *Node) LocalName() string                   { return n.Data }
func (n *Node) Namespace() string                   { return n.NamespaceURI }
func (n *Node) IsHTML() bool                        { return n.NamespaceURI == HTML }
func (n *Node) IsRoot() bool                        { return n.Parent != nil && n.Parent.Type == DocumentNode }
func (n *Node) Attr(ns, name string) (string, bool) { return n.GetAttributeNS(ns, name) }
func (n *Node) EachAttr(f func(string, string, string) bool) {
	for _, a := range n.Attributes {
		if !f(a.Namespace, a.Key, a.Val) {
			return
		}
	}
}
func (n *Node) IsEmpty() bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == ElementNode || (c.Type == TextNode || c.Type == CDATASectionNode) && c.Data != "" {
			return false
		}
	}
	return true
}
func (n *Node) States() selector.State {
	s := selector.AttrStates(n)
	if d := n.Document(); d != nil && d.Info != nil {
		if h, ok := d.Info.Host.(interface {
			States(*Node, selector.State) selector.State
		}); ok {
			s = h.States(n, s)
		}
	}
	return s
}
func (n *Node) ShadowHost() selector.Element {
	if root := n.Root(); root.Type == ShadowRootNode {
		return element(root.Host)
	}
	return nil
}
func (n *Node) AssignedSlot() selector.Element { return element(n.assignedSlot()) }

// assignedSlot returns the slot that shows an element or text child of a
// shadow host.
func (n *Node) assignedSlot() *Node {
	if n.Type != ElementNode && n.Type != TextNode && n.Type != CDATASectionNode || n.Parent == nil || n.Parent.Shadow == nil {
		return nil
	}
	if n.Parent.Shadow.ManualSlots {
		return n.Slotted.Value()
	}
	name, _ := n.GetAttributeNS("", "slot")
	root := n.Parent.Shadow
	for c := root.FirstChild; c != nil; c = c.Next(root) {
		if c.Type == ElementNode && c.NamespaceURI == HTML && c.Data == "slot" {
			if slot, _ := c.GetAttributeNS("", "name"); slot == name {
				return c
			}
		}
	}
	return nil
}
