package dom

import (
	"slices"
	"strings"
)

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

// Contents takes what is in the range out of the tree, copies it into a
// fragment, or both, for deleteContents, extractContents and cloneContents.
// Only the nodes on the paths from the common ancestor to the two ends are
// partly in the range, so this needs no recursion.
func (r *Range) Contents(remove, collect bool) (*Node, error) {
	start, end := r.start, r.end
	var out *Node
	if collect {
		out = start.Container.CreateDocumentFragment()
	}
	if start == end {
		return out, nil
	}
	// copyTo appends a copy of n itself.
	copyTo := func(into, n *Node, data string) (*Node, error) {
		if !collect {
			return nil, nil
		}
		c, err := n.CloneNode(false)
		if err != nil {
			return nil, err
		}
		if n.characterData() {
			c.Data = data
		}
		return c, into.AppendChild(c)
	}
	cut := func(n *Node, from, to int, into *Node) error {
		if _, err := copyTo(into, n, SliceData(n.Data, from, to)); err != nil || !remove {
			return err
		}
		return n.ReplaceData(from, to-from, "")
	}
	if start.Container == end.Container && start.Container.characterData() {
		return out, cut(start.Container, start.Offset, end.Offset, out)
	}
	common := r.CommonAncestorContainer()
	path := func(n *Node) (list []*Node) { // from below common down to n
		for ; n != common; n = n.Parent {
			list = append(list, n)
		}
		slices.Reverse(list)
		return list
	}
	left, right := path(start.Container), path(end.Container)
	between := func(first, last *Node) (list []*Node) {
		for ; first != nil && first != last; first = first.NextSibling {
			list = append(list, first)
		}
		return list
	}
	// whole moves, copies or removes nodes that are completely in the range.
	whole := func(list []*Node, into *Node) error {
		for _, c := range list {
			if !collect {
				c.Remove()
				continue
			}
			if !remove {
				var err error
				if c, err = c.CloneNode(true); err != nil {
					return err
				}
			}
			if err := into.AppendChild(c); err != nil {
				return err
			}
		}
		return nil
	}
	point := start
	from, to := common.child(start.Offset), common.child(end.Offset)
	if len(left) > 0 {
		point = Boundary{common, left[0].index() + 1}
		from = left[0].NextSibling
	}
	if len(right) > 0 {
		to = right[0]
	}
	middle := between(from, to)
	if slices.ContainsFunc(middle, func(n *Node) bool { return n.Type == DoctypeNode }) {
		return nil, HierarchyRequestError
	}

	copies := []*Node{out}
	for i, n := range left {
		if i == len(left)-1 && n.characterData() {
			if err := cut(n, start.Offset, n.Length(), copies[i]); err != nil {
				return nil, err
			}
			break
		}
		c, err := copyTo(copies[i], n, "")
		if err != nil {
			return nil, err
		}
		copies = append(copies, c)
	}
	for i := len(left) - 1; i >= 0; i-- {
		n := left[i]
		if n.characterData() {
			continue
		}
		first := n.child(start.Offset)
		if i < len(left)-1 {
			first = left[i+1].NextSibling
		}
		if err := whole(between(first, nil), copies[i+1]); err != nil {
			return nil, err
		}
	}
	if err := whole(middle, out); err != nil {
		return nil, err
	}
	into := out
	for i, n := range right {
		if n.characterData() {
			if err := cut(n, 0, end.Offset, into); err != nil {
				return nil, err
			}
			break
		}
		c, err := copyTo(into, n, "")
		if err != nil {
			return nil, err
		}
		last := n.child(end.Offset)
		if i < len(right)-1 {
			last = right[i+1]
		}
		if err := whole(between(n.FirstChild, last), c); err != nil {
			return nil, err
		}
		into = c
	}
	if remove {
		r.update(point, point)
	}
	return out, nil
}

// InsertNode puts n at the start of the range.
func (r *Range) InsertNode(n *Node) error {
	start := r.start.Container
	text := start.Type == TextNode || start.Type == CDATASectionNode
	if start.characterData() && !text || text && start.Parent == nil || start == n {
		return HierarchyRequestError
	}
	ref, parent := start.child(r.start.Offset), start
	if text {
		ref, parent = start, start.Parent
	}
	if err := parent.checkInsert(n, ref); err != nil {
		return err
	}
	if text {
		var err error
		if ref, err = start.SplitText(r.start.Offset); err != nil {
			return err
		}
	}
	if ref == n {
		ref = n.NextSibling
	}
	n.Remove()
	offset := parent.Length()
	if ref != nil {
		offset = ref.index()
	}
	if n.Type == DocumentFragmentNode {
		offset += n.Length()
	} else {
		offset++
	}
	if err := parent.InsertBefore(n, ref); err != nil {
		return err
	}
	if r.Collapsed() {
		r.update(r.start, Boundary{parent, offset})
	}
	return nil
}

// checkInsert makes the checks of an insertion without doing it.
func (n *Node) checkInsert(c, ref *Node) error {
	switch n.Type {
	case DocumentNode, ElementNode, DocumentFragmentNode, ShadowRootNode:
	default:
		return HierarchyRequestError
	}
	for p := n; p != nil; p = p.including() {
		if p == c {
			return HierarchyRequestError
		}
	}
	if c.Type == DocumentNode || c.Type == AttributeNode || c.Type == ShadowRootNode || ref != nil && ref.Parent != n {
		return HierarchyRequestError
	}
	return nil
}

// SurroundContents moves what is in the range into n and n in its place.
func (r *Range) SurroundContents(n *Node) error {
	common := r.CommonAncestorContainer()
	for _, b := range []Boundary{r.start, r.end} {
		for v := b.Container; v != common; v = v.Parent {
			if v.Type != TextNode && v.Type != CDATASectionNode {
				return InvalidStateError
			}
		}
	}
	if n.Type == DocumentNode || n.Type == DoctypeNode || n.Type == DocumentFragmentNode || n.Type == ShadowRootNode {
		return InvalidNodeTypeError
	}
	f, err := r.Contents(true, true)
	if err != nil {
		return err
	}
	if n.FirstChild != nil {
		n.ReplaceAll(nil)
	}
	if err := r.InsertNode(n); err != nil {
		return err
	}
	if err := n.AppendChild(f); err != nil {
		return err
	}
	return r.SelectNode(n)
}
