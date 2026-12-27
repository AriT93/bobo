package dom

import (
	"slices"
	"testing"
)

// check compares the cached and live state of the tree with a plain walk.
func check(t *testing.T, nodes []*Node, ranges []*Range, lists []*HTMLCollection) {
	t.Helper()
	for _, n := range nodes {
		root, steps := n, 0
		for root.Parent != nil {
			root = root.Parent
			if steps++; steps > 10_000 {
				t.Fatal("cycle")
			}
		}
		if n.Root() != root {
			t.Fatal("stale root")
		}
		var prev *Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Parent != n || c.PrevSibling != prev {
				t.Fatal("broken links")
			}
			prev = c
		}
		if n.LastChild != prev {
			t.Fatal("wrong last child")
		}
	}
	for _, r := range ranges {
		start, end := r.Start(), r.End()
		if start.valid() != nil || end.valid() != nil {
			t.Fatal("invalid boundary", start.Offset, end.Offset)
		}
		if start.Container.Root() != end.Container.Root() || end.before(start) {
			t.Fatal("range ends before it starts")
		}
		_ = r.String()
	}
	for _, l := range lists {
		var want []*Node
		for c := l.root.FirstChild; c != nil; c = c.Next(l.root) {
			if l.match(c) && (l.subtree || c.Parent == l.root) {
				want = append(want, c)
			}
		}
		got := make([]*Node, l.Length())
		for i := range got {
			got[i] = l.Item(i)
		}
		if !slices.Equal(got, want) {
			t.Fatal("stale collection")
		}
	}
}

// Each three bytes change the tree in one way.
func FuzzTree(f *testing.F) {
	f.Add([]byte{0, 1, 2, 0, 2, 3, 6, 3, 1, 1, 2, 0, 0, 1, 3, 2, 2, 4})
	f.Add([]byte{0, 1, 5, 7, 5, 1, 0, 1, 6, 8, 1, 0, 3, 5, 2, 4, 1, 1, 5, 3, 0})
	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 600 {
			return
		}
		doc := NewDocument()
		var nodes []*Node
		for _, name := range []string{"html", "div", "p", "b", "i"} {
			e, _ := doc.CreateElement(name)
			nodes = append(nodes, e)
		}
		nodes = append(nodes, doc.CreateTextNode("hello"), doc.CreateTextNode(""), doc.CreateTextNode("é𝄞x"),
			doc.CreateComment("c"), doc.CreateDocumentFragment(), doc, NewDocument())
		lists := []*HTMLCollection{doc.GetElementsByTagName("*"), nodes[0].GetElementsByTagName("p"), nodes[1].Children()}
		observer := &MutationObserver{}
		observer.Observe(nodes[1], ObserveOptions{ChildList: true, Subtree: true})
		var ranges []*Range
		for range 3 {
			ranges = append(ranges, NewRange(doc))
		}
		it := NewNodeIterator(nodes[0], ShowAll, nil)
		for ; len(ops) >= 3; ops = ops[3:] {
			a, b := nodes[int(ops[1])%len(nodes)], nodes[int(ops[2])%len(nodes)]
			k := int(ops[2])
			r := ranges[k%len(ranges)]
			switch ops[0] % 12 {
			case 0:
				a.AppendChild(b)
			case 1:
				b.Remove()
			case 2:
				if a.FirstChild != nil {
					a.InsertBefore(b, a.child(k%a.Length()))
				}
			case 3:
				if a.FirstChild != nil {
					a.ReplaceChild(b, a.LastChild)
				}
			case 4:
				a.Normalize()
			case 5:
				if tail, err := a.SplitText(k % (a.Length() + 1)); err == nil && len(nodes) < 40 {
					nodes = append(nodes, tail)
				}
			case 6:
				r.SetStart(a, k%(a.Length()+1))
			case 7:
				r.SetEnd(a, k%(a.Length()+1))
			case 8:
				a.ReplaceData(k%(a.Length()+1), k%3, "ab"[:k%2])
			case 9:
				a.SetTextContent("t"[:k%2])
			case 10:
				doc.AdoptNode(a)
			case 11:
				it.NextNode()
				if k%2 == 0 {
					it.PreviousNode()
				}
			}
			check(t, nodes, ranges, lists)
			if ref := it.ReferenceNode; !it.root.Contains(ref) {
				t.Fatal("iterator left its root")
			}
		}
		observer.Deliver()
	})
}
