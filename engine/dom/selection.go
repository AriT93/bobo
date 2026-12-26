package dom

import "strings"

func (r *Range) Collapse(toStart bool) {
	if toStart {
		r.update(r.start, r.start)
	} else {
		r.update(r.end, r.end)
	}
}
func (r *Range) SelectNode(n *Node) error {
	if n.Parent == nil {
		return InvalidNodeTypeError
	}
	i := n.index()
	r.update(Boundary{n.Parent, i}, Boundary{n.Parent, i + 1})
	return nil
}
func (r *Range) SelectNodeContents(n *Node) error {
	if n.Type == DoctypeNode {
		return InvalidNodeTypeError
	}
	r.update(Boundary{n, 0}, Boundary{n, n.Length()})
	return nil
}
func (r *Range) CommonAncestorContainer() *Node {
	n := r.start.Container
	for !n.Contains(r.end.Container) {
		n = n.Parent
	}
	return n
}
func (r *Range) CloneRange() *Range { v := &Range{}; v.update(r.start, r.end); return v }
func (r *Range) String() string {
	root := r.CommonAncestorContainer()
	var b strings.Builder
	for n := root; n != nil; n = n.Next(root) {
		if n.Type != TextNode && n.Type != CDATASectionNode {
			continue
		}
		if !r.start.before(Boundary{n, n.Length()}) || !(Boundary{n, 0}).before(r.end) {
			continue
		}
		start, end := 0, n.Length()
		if n == r.start.Container {
			start = r.start.Offset
		}
		if n == r.end.Container {
			end = r.end.Offset
		}
		b.WriteString(sliceData(n.Data, start, end))
	}
	return b.String()
}
