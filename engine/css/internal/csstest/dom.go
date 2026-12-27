// Package csstest holds a small DOM and a reader for web-platform-tests
// files, for the tests of the css packages.
package csstest

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/selector"
	"golang.org/x/net/html"
)

// Node is an element, or a document or shadow root when Name is empty.
type Node struct {
	Name, NS string
	Attrs    []html.Attribute
	Text     string // the direct text
	Extra    selector.State
	Detached bool

	parent, prev, next, first, last *Node
	host, shadow                    *Node
	empty                           bool
}

// Parse builds a document from HTML. A template with a shadowrootmode
// attribute becomes the shadow root of its parent.
func Parse(src string) *Node {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		panic(err)
	}
	doc := &Node{empty: true}
	build(doc, root)
	return doc
}

func build(dst *Node, src *html.Node) {
	for c := src.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			dst.Text += c.Data
			dst.empty = dst.empty && c.Data == ""
		case html.ElementNode:
			n := &Node{Name: c.Data, Attrs: c.Attr, empty: true}
			switch c.Namespace {
			case "":
				n.NS = selector.HTMLNamespace
			case "svg":
				n.NS = "http://www.w3.org/2000/svg"
			case "math":
				n.NS = "http://www.w3.org/1998/Math/MathML"
			}
			if _, ok := n.Attr("", "shadowrootmode"); ok && n.Name == "template" && dst.Name != "" {
				dst.shadow = &Node{host: dst, empty: true}
				build(dst.shadow, c)
				continue
			}
			dst.Append(n)
			build(n, c)
		}
	}
}

// Append adds a child element.
func (n *Node) Append(c *Node) {
	c.parent, c.prev, c.next = n, n.last, nil
	if n.last != nil {
		n.last.next = c
	} else {
		n.first = c
	}
	n.last = c
	n.empty = false
}

// Remove detaches n from its parent.
func (n *Node) Remove() {
	if n.prev != nil {
		n.prev.next = n.next
	} else {
		n.parent.first = n.next
	}
	if n.next != nil {
		n.next.prev = n.prev
	} else {
		n.parent.last = n.prev
	}
	n.parent, n.prev, n.next = nil, nil, nil
}

// New returns an HTML element with name, value pairs of attributes.
func New(name string, attrs ...string) *Node {
	n := &Node{Name: name, NS: selector.HTMLNamespace, empty: true}
	for i := 0; i+1 < len(attrs); i += 2 {
		n.SetAttr(attrs[i], attrs[i+1])
	}
	return n
}

// SetAttr sets an attribute without a namespace.
func (n *Node) SetAttr(name, value string) {
	for i := range n.Attrs {
		if n.Attrs[i].Key == name && n.Attrs[i].Namespace == "" {
			n.Attrs[i].Val = value
			return
		}
	}
	n.Attrs = append(n.Attrs, html.Attribute{Key: name, Val: value})
}

// Shadow returns the shadow root, or nil.
func (n *Node) Shadow() *Node { return n.shadow }

// Find returns the first descendant with the id, looking into shadow trees.
func (n *Node) Find(id string) *Node {
	if n.shadow != nil {
		if f := n.shadow.Find(id); f != nil {
			return f
		}
	}
	for c := n.first; c != nil; c = c.next {
		if v, _ := c.Attr("", "id"); v == id {
			return c
		}
		if f := c.Find(id); f != nil {
			return f
		}
	}
	return nil
}

func wrap(n *Node) selector.Element {
	if n == nil || n.Name == "" {
		return nil
	}
	return n
}

// The methods below implement selector.Element.

func (n *Node) FirstElement() selector.Element    { return wrap(n.first) }
func (n *Node) ParentElement() selector.Element   { return wrap(n.parent) }
func (n *Node) PreviousElement() selector.Element { return wrap(n.prev) }
func (n *Node) NextElement() selector.Element     { return wrap(n.next) }
func (n *Node) LocalName() string                 { return n.Name }
func (n *Node) Namespace() string                 { return n.NS }
func (n *Node) IsHTML() bool                      { return n.NS == selector.HTMLNamespace }
func (n *Node) IsEmpty() bool                     { return n.empty }
func (n *Node) States() selector.State            { return selector.AttrStates(n) | n.Extra }
func (n *Node) IsRoot() bool                      { return !n.Detached }

func (n *Node) Attr(ns, name string) (string, bool) {
	prefix := ""
	switch ns {
	case selector.XMLNamespace:
		prefix = "xml"
	case "http://www.w3.org/1999/xlink":
		prefix = "xlink"
	}
	for i := range n.Attrs {
		if n.Attrs[i].Key == name && n.Attrs[i].Namespace == prefix {
			return n.Attrs[i].Val, true
		}
	}
	return "", false
}

func (n *Node) EachAttr(f func(ns, name, value string) bool) {
	for _, a := range n.Attrs {
		if !f(a.Namespace, a.Key, a.Val) {
			return
		}
	}
}

func (n *Node) root() *Node {
	for n.parent != nil {
		n = n.parent
	}
	return n
}

func (n *Node) ShadowHost() selector.Element { return wrap(n.root().host) }

func (n *Node) AssignedSlot() selector.Element {
	if n.parent == nil || n.parent.shadow == nil {
		return nil
	}
	want, _ := n.Attr("", "slot")
	return wrap(n.parent.shadow.slot(want))
}

func (n *Node) slot(name string) *Node {
	for c := n.first; c != nil; c = c.next {
		if v, _ := c.Attr("", "name"); c.Name == "slot" && v == name {
			return c
		}
		if s := c.slot(name); s != nil {
			return s
		}
	}
	return nil
}
