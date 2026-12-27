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
	return commonAncestor(r.start.Container, r.end.Container)
}
func (r *Range) CloneRange() *Range { v := &Range{}; v.update(r.start, r.end); return v }

// String returns the text in the range.
func (r *Range) String() string {
	// Walk from the first node at or after the start to the first past the end.
	first := r.start.Container
	if !first.characterData() {
		if first = first.child(r.start.Offset); first == nil {
			first = r.start.Container.after(nil)
		}
	}
	stop := r.end.Container
	if stop.characterData() {
		stop = stop.Next(nil)
	} else if stop = stop.child(r.end.Offset); stop == nil {
		stop = r.end.Container.after(nil)
	}
	var b strings.Builder
	for n := first; n != nil && n != stop; n = n.Next(nil) {
		if n.Type != TextNode && n.Type != CDATASectionNode {
			continue
		}
		start, end := 0, n.Length()
		if n == r.start.Container {
			start = r.start.Offset
		}
		if n == r.end.Container {
			end = r.end.Offset
		}
		b.WriteString(SliceData(n.Data, start, end))
	}
	return b.String()
}
