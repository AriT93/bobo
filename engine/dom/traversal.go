package dom

type FilterResult uint8

const (
	Accept FilterResult = 1 + iota
	Reject
	Skip
	// Abort ends the walk where it was, for a filter that failed.
	Abort
)
const ShowAll uint32 = 0xffffffff

type Filter func(*Node) FilterResult
type traversal struct {
	root   *Node
	show   uint32
	filter Filter
}

func (t *traversal) test(n *Node) FilterResult {
	if t.show&(1<<(n.NodeType()-1)) == 0 {
		return Skip
	}
	if t.filter == nil {
		return Accept
	}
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
	// The candidate can move during a filter callback.
	candidate       *Node
	candidateBefore bool
}

func NewNodeIterator(root *Node, show uint32, filter Filter) *NodeIterator {
	it := &NodeIterator{traversal: traversal{root, show, filter}, ReferenceNode: root, Before: true}
	if d := root.Document(); d != nil {
		d.hasIterators = true
	}
	root.iterators = addWeak(root.iterators, it)
	return it
}
func (it *NodeIterator) removing(n *Node) {
	if n == it.root {
		return
	}
	if n.Contains(it.ReferenceNode) {
		it.ReferenceNode, it.Before = it.adjust(n, it.Before)
	}
	if it.candidate != nil && n.Contains(it.candidate) {
		it.candidate, it.candidateBefore = it.adjust(n, it.candidateBefore)
	}
}

func (it *NodeIterator) adjust(n *Node, before bool) (*Node, bool) {
	if before {
		if next := n.after(it.root); next != nil {
			return next, true
		}
	}
	return n.previous(it.root), false
}

func (it *NodeIterator) NextNode() *Node     { return it.move(false) }
func (it *NodeIterator) PreviousNode() *Node { return it.move(true) }
func (it *NodeIterator) move(back bool) *Node {
	n := it.ReferenceNode
	before := it.Before
	for n != nil {
		if before == back {
			if back {
				n = n.previous(it.root)
			} else {
				n = n.Next(it.root)
			}
			if n == nil {
				break
			}
		}
		it.candidate, it.candidateBefore = n, back
		result := it.test(n)
		pos := it.candidate
		before = it.candidateBefore
		it.candidate = nil
		switch result {
		case Accept:
			it.ReferenceNode, it.Before = pos, before
			return n
		case Abort:
			return nil
		}
		n = pos
	}
	return nil
}

type TreeWalker struct {
	traversal
	CurrentNode *Node
}

func NewTreeWalker(root *Node, show uint32, filter Filter) *TreeWalker {
	return &TreeWalker{traversal{root, show, filter}, root}
}
func (w *TreeWalker) ParentNode() *Node {
	for n := w.CurrentNode; n != nil && n != w.root; {
		if n = n.Parent; n != nil {
			switch w.test(n) {
			case Accept:
				w.CurrentNode = n
				return n
			case Abort:
				return nil
			}
		}
	}
	return nil
}
func (w *TreeWalker) FirstChild() *Node      { return w.child(false) }
func (w *TreeWalker) LastChild() *Node       { return w.child(true) }
func (w *TreeWalker) NextSibling() *Node     { return w.sibling(false) }
func (w *TreeWalker) PreviousSibling() *Node { return w.sibling(true) }

func side(n *Node, back bool) *Node {
	if back {
		return n.PrevSibling
	}
	return n.NextSibling
}
func edge(n *Node, last bool) *Node {
	if last {
		return n.LastChild
	}
	return n.FirstChild
}

// child is the algorithm to traverse children, and sibling that for siblings.
func (w *TreeWalker) child(last bool) *Node {
	n := edge(w.CurrentNode, last)
	for n != nil {
		switch w.test(n) {
		case Accept:
			w.CurrentNode = n
			return n
		case Abort:
			return nil
		case Skip:
			if c := edge(n, last); c != nil {
				n = c
				continue
			}
		}
		for n != nil {
			if s := side(n, last); s != nil {
				n = s
				break
			}
			if n = n.Parent; n == nil || n == w.root || n == w.CurrentNode {
				return nil
			}
		}
	}
	return nil
}
func (w *TreeWalker) sibling(back bool) *Node {
	n := w.CurrentNode
	if n == w.root {
		return nil
	}
	for {
		for s := side(n, back); s != nil; {
			n = s
			r := w.test(n)
			switch r {
			case Accept:
				w.CurrentNode = n
				return n
			case Abort:
				return nil
			}
			s = edge(n, back)
			if r == Reject || s == nil {
				s = side(n, back)
			}
		}
		if n = n.Parent; n == nil || n == w.root {
			return nil
		}
		if r := w.test(n); r == Accept || r == Abort {
			return nil
		}
	}
}
func (w *TreeWalker) NextNode() *Node {
	n, r := w.CurrentNode, Accept
	for {
		for r != Reject && n.FirstChild != nil {
			n = n.FirstChild
			switch r = w.test(n); r {
			case Accept:
				w.CurrentNode = n
				return n
			case Abort:
				return nil
			}
		}
		if n = n.after(w.root); n == nil {
			return nil
		}
		switch r = w.test(n); r {
		case Accept:
			w.CurrentNode = n
			return n
		case Abort:
			return nil
		}
	}
}
func (w *TreeWalker) PreviousNode() *Node {
	for n := w.CurrentNode; n != w.root; {
		for s := n.PrevSibling; s != nil; s = n.PrevSibling {
			n = s
			r := w.test(n)
			for r != Reject && r != Abort && n.LastChild != nil {
				n = n.LastChild
				r = w.test(n)
			}
			switch r {
			case Accept:
				w.CurrentNode = n
				return n
			case Abort:
				return nil
			}
		}
		if n == w.root || n.Parent == nil {
			return nil
		}
		n = n.Parent
		switch w.test(n) {
		case Accept:
			w.CurrentNode = n
			return n
		case Abort:
			return nil
		}
	}
	return nil
}
