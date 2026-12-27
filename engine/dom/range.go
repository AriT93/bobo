package dom

import (
	"slices"
	"unicode/utf16"
	"weak"
)

type Boundary struct {
	Container *Node
	Offset    int
}
type Range struct{ start, end Boundary }

func NewRange(doc *Document) *Range {
	r := &Range{}
	r.update(Boundary{doc, 0}, Boundary{doc, 0})
	return r
}
func (r *Range) Start() Boundary { return r.start }
func (r *Range) End() Boundary   { return r.end }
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
			if d := n.Document(); d != nil {
				d.hasRanges = true
			}
			n.ranges = addWeak(n.ranges, r)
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
func sliceData(s string, start, end int) string {
	return string(utf16.Decode(utf16.Encode([]rune(s))[start:end]))
}
func (n *Node) updateRanges(change func(Boundary) Boundary) {
	for _, p := range slices.Clone(n.ranges) {
		if r := p.Value(); r != nil {
			r.update(change(r.start), change(r.end))
		}
	}
	n.ranges = slices.DeleteFunc(n.ranges, func(p weak.Pointer[Range]) bool { return p.Value() == nil })
}
func (n *Node) shift(index, count int) {
	n.updateRanges(func(b Boundary) Boundary {
		if b.Container == n && b.Offset > index {
			b.Offset += count
		}
		return b
	})
}

// removing updates what points into c before it leaves n.
func (n *Node) removing(c *Node) {
	d := n.Document()
	if d == nil || d.hasObservers {
		n.observeRemoval(c)
	}
	if d == nil || d.hasIterators {
		for v := n; v != nil; v = v.Parent {
			v.iterators = slices.DeleteFunc(v.iterators, func(p weak.Pointer[NodeIterator]) bool {
				it := p.Value()
				if it == nil {
					return true
				}
				it.removing(c)
				return false
			})
		}
	}
	if d != nil && !d.hasRanges {
		return
	}
	index := -1
	if len(n.ranges) > 0 {
		index = c.index()
		n.shift(index, -1)
	}
	for v := c; v != nil; v = v.Next(c) {
		if len(v.ranges) == 0 {
			continue
		}
		if index < 0 {
			index = c.index()
		}
		v.updateRanges(func(b Boundary) Boundary {
			if b.Container == v {
				return Boundary{n, index}
			}
			return b
		})
	}
}
func (n *Node) mergeInto(dst *Node, offset int) {
	if len(n.ranges) == 0 && len(n.Parent.ranges) == 0 {
		return
	}
	index := n.index()
	update := func(b Boundary) Boundary {
		if b.Container == n {
			return Boundary{dst, offset + b.Offset}
		}
		if b.Container == n.Parent && b.Offset == index {
			return Boundary{dst, offset}
		}
		return b
	}
	n.updateRanges(update)
	n.Parent.updateRanges(update)
}
func (n *Node) ReplaceData(offset, count int, data string) error {
	if !n.characterData() {
		return InvalidNodeTypeError
	}
	length := n.Length()
	if offset < 0 || offset > length || count < 0 {
		return IndexSizeError
	}
	count = min(count, length-offset)
	old := n.Data
	n.Data = sliceData(old, 0, offset) + data + sliceData(old, offset+count, length)
	delta := n.Length() - length
	n.updateRanges(func(b Boundary) Boundary {
		if b.Container == n && b.Offset > offset {
			if b.Offset <= offset+count {
				b.Offset = offset
			} else {
				b.Offset += delta
			}
		}
		return b
	})
	n.invalidate()
	n.queue(MutationRecord{Type: CharacterData, OldValue: &old})
	return nil
}
func (n *Node) SplitText(offset int) (*Text, error) {
	if n.Type != TextNode && n.Type != CDATASectionNode {
		return nil, InvalidNodeTypeError
	}
	length := n.Length()
	if offset < 0 || offset > length {
		return nil, IndexSizeError
	}
	tail := n.CreateTextNode(sliceData(n.Data, offset, length))
	if p := n.Parent; p != nil {
		p.InsertBefore(tail, n.NextSibling)
		n.updateRanges(func(b Boundary) Boundary {
			if b.Container == n && b.Offset > offset {
				return Boundary{tail, b.Offset - offset}
			}
			return b
		})
		// A boundary just after n now comes after the new node too.
		index := n.index()
		p.updateRanges(func(b Boundary) Boundary {
			if b.Container == p && b.Offset == index+1 {
				b.Offset++
			}
			return b
		})
	}
	n.ReplaceData(offset, length-offset, "")
	return tail, nil
}
