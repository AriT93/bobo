package dom

import "strings"

func (r *Range) Collapsed() bool { return r.start == r.end }
func (n *Node) characterData() bool {
	switch n.Type {
	case TextNode, CDATASectionNode, CommentNode, ProcessingInstructionNode:
		return true
	}
	return false
}
func (n *Node) Length() int {
	if n.characterData() {
		size := 0
		for _, c := range n.Data {
			size += utf16.RuneLen(c)
		}
		return size
	}
	size := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		size++
	}
	return size
}
func (b Boundary) valid() error {
	if b.Container == nil || b.Container.Type == DoctypeNode {
		return InvalidNodeTypeError
	}
	if b.Offset < 0 || b.Offset > b.Container.Length() {
		return IndexSizeError
	}
	return nil
}
func (b Boundary) before(other Boundary) bool {
	a, c := b.Container, other.Container
	if a == c {
		return b.Offset < other.Offset
	}
	if a.Contains(c) {
		for c.Parent != a {
			c = c.Parent
		}
		return b.Offset <= c.index()
	}
	if c.Contains(a) {
		return !other.before(b)
	}
	return a.CompareDocumentPosition(c)&Following != 0
}
func (r *Range) update(start, end Boundary) {
	old := []*Node{r.start.Container, r.end.Container}
	r.start, r.end = start, end
	for _, n := range old {
		if n != nil && n != start.Container && n != end.Container {
			n.ranges = slices.DeleteFunc(n.ranges, func(p weak.Pointer[Range]) bool { return p.Value() == nil || p.Value() == r })
		}
	}
	for _, n := range []*Node{start.Container, end.Container} {
		if !slices.Contains(old, n) {
			n.ranges = append(n.ranges, weak.Make(r))
			old = append(old, n)
		}
	}
}
func (r *Range) SetStart(n *Node, offset int) error {
	b := Boundary{n, offset}
	if err := b.valid(); err != nil {
		return err
	}
	end := r.end
	if n.Root() != end.Container.Root() || end.before(b) {
		end = b
	}
	r.update(b, end)
	return nil
}
func (r *Range) SetEnd(n *Node, offset int) error {
	b := Boundary{n, offset}
	if err := b.valid(); err != nil {
		return err
	}
	start := r.start
	if n.Root() != start.Container.Root() || b.before(start) {
		start = b
	}
	r.update(start, b)
	return nil
}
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
