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
func (n *Node) removing(c *Node) {
	n.observeRemoval(c)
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
		p.shift(n.index(), 1)
	}
	n.ReplaceData(offset, length-offset, "")
	return tail, nil
}
