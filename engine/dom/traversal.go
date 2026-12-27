package dom

import "weak"

type FilterResult uint8

const (
	Accept FilterResult = 1 + iota
	Reject
	Skip
)
const ShowAll uint32 = 0xffffffff

type Filter func(*Node) FilterResult
type traversal struct {
	root   *Node
	show   uint32
	filter Filter
	active bool
}

func (t *traversal) test(n *Node) FilterResult {
	if t.show&(1<<(n.Type-1)) == 0 {
		return Skip
	}
	if t.filter == nil {
		return Accept
	}
	if t.active {
		return Reject
	}
	t.active = true
	defer func() { t.active = false }()
	return t.filter(n)
}
func (n *Node) previous(root *Node) *Node {
	if n == root {
		return nil
	}
	if n.PrevSibling == nil {
		return n.Parent
	}
	n = n.PrevSibling
	for n.LastChild != nil {
		n = n.LastChild
	}
	return n
}

type NodeIterator struct {
	traversal
	ReferenceNode *Node
	Before        bool
}

func NewNodeIterator(root *Node, show uint32, filter Filter) *NodeIterator {
	it := &NodeIterator{traversal{root, show, filter, false}, root, true}
	if d := root.Document(); d != nil {
		d.hasIterators = true
	}
	root.iterators = append(root.iterators, weak.Make(it))
	return it
}
func (it *NodeIterator) removing(n *Node) {
	if n == it.root || !n.Contains(it.ReferenceNode) {
		return
	}
	if it.Before {
		if next := n.after(it.root); next != nil {
			it.ReferenceNode = next
			return
		}
		it.Before = false
	}
	it.ReferenceNode = n.previous(it.root)
}
func (it *NodeIterator) NextNode() *Node     { return it.move(false) }
func (it *NodeIterator) PreviousNode() *Node { return it.move(true) }
func (it *NodeIterator) move(back bool) *Node {
	n := it.ReferenceNode
	if it.Before == back {
		if back {
			n = n.previous(it.root)
		} else {
			n = n.Next(it.root)
		}
	}
	for n != nil {
		if it.test(n) == Accept {
			it.ReferenceNode = n
			it.Before = back
			return n
		}
		if back {
			n = n.previous(it.root)
		} else {
			n = n.Next(it.root)
		}
	}
	return nil
}

type TreeWalker struct {
	traversal
	CurrentNode *Node
}

func NewTreeWalker(root *Node, show uint32, filter Filter) *TreeWalker {
	return &TreeWalker{traversal{root, show, filter, false}, root}
}
func (w *TreeWalker) ParentNode() *Node {
	for n := w.CurrentNode; n != nil && n != w.root; {
		n = n.Parent
		if n != nil && w.test(n) == Accept {
			w.CurrentNode = n
			return n
		}
	}
	return nil
}
func (w *TreeWalker) FirstChild() *Node { return w.child(false) }
func (w *TreeWalker) LastChild() *Node  { return w.child(true) }
func (w *TreeWalker) child(back bool) *Node {
	n := w.CurrentNode.FirstChild
	if back {
		n = w.CurrentNode.LastChild
	}
	return w.scan(n, w.CurrentNode, back, false)
}
func (w *TreeWalker) NextSibling() *Node     { return w.sibling(false) }
func (w *TreeWalker) PreviousSibling() *Node { return w.sibling(true) }
func (w *TreeWalker) sibling(back bool) *Node {
	for n := w.CurrentNode; n != nil && n != w.root; n = n.Parent {
		side := n.NextSibling
		if back {
			side = n.PrevSibling
		}
		if v := w.scan(side, n.Parent, back, false); v != nil {
			return v
		}
		if n.Parent == nil || n.Parent == w.root || w.test(n.Parent) == Accept {
			break
		}
	}
	return nil
}
func (w *TreeWalker) scan(n, limit *Node, back, deep bool) *Node {
	for n != nil {
		result := w.test(n)
		if result != Reject && (result == Skip || deep) {
			child := n.FirstChild
			if back {
				child = n.LastChild
			}
			if child != nil {
				n = child
				continue
			}
		}
		if result == Accept {
			w.CurrentNode = n
			return n
		}
		for n != nil && n != limit {
			side := n.NextSibling
			if back {
				side = n.PrevSibling
			}
			if side != nil {
				n = side
				break
			}
			n = n.Parent
			if deep && n != nil && n != limit && w.test(n) == Accept {
				w.CurrentNode = n
				return n
			}
		}
		if n == limit {
			return nil
		}
	}
	return nil
}
func (w *TreeWalker) NextNode() *Node {
	n := w.CurrentNode.FirstChild
	if n == nil {
		n = w.CurrentNode.after(w.root)
	}
	return w.scan(n, w.root, false, false)
}
func (w *TreeWalker) PreviousNode() *Node {
	for n := w.CurrentNode; n != nil && n != w.root; n = n.Parent {
		if v := w.scan(n.PrevSibling, n.Parent, true, true); v != nil {
			return v
		}
		if n.Parent != nil && w.test(n.Parent) == Accept {
			w.CurrentNode = n.Parent
			return n.Parent
		}
	}
	return nil
}
