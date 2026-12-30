package dom

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// add appends a new element to parent.
func add(t *testing.T, parent *Node, name string) *Node {
	t.Helper()
	e, err := parent.Document().CreateElement(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.AppendChild(e); err != nil {
		t.Fatal(err)
	}
	return e
}

func text(t *testing.T, parent *Node, data string) *Node {
	t.Helper()
	v := parent.Document().CreateTextNode(data)
	if err := parent.AppendChild(v); err != nil {
		t.Fatal(err)
	}
	return v
}

// children names the children of n and checks their links.
func children(t *testing.T, n *Node) string {
	t.Helper()
	var names []string
	var prev *Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Parent != n || c.PrevSibling != prev {
			t.Fatal("broken links")
		}
		prev = c
		names = append(names, c.Data)
	}
	if n.LastChild != prev {
		t.Fatal("wrong last child")
	}
	return strings.Join(names, " ")
}

func TestInsert(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "html")
	a, b, c := add(t, root, "a"), add(t, root, "b"), add(t, root, "c")
	for _, s := range []struct {
		name string
		do   func() error
		want string
	}{
		{"before itself", func() error { return root.InsertBefore(b, b) }, "a b c"},
		{"before next", func() error { return root.InsertBefore(b, c) }, "a b c"},
		{"move", func() error { return root.InsertBefore(c, a) }, "c a b"},
		{"replace with sibling", func() error { return root.ReplaceChild(a, b) }, "c a"},
		{"replace with itself", func() error { return root.ReplaceChild(a, a) }, "c a"},
		{"replace previous", func() error { return root.ReplaceChild(a, c) }, "a"},
	} {
		if err := s.do(); err != nil {
			t.Fatal(s.name, err)
		}
		if got := children(t, root); got != s.want {
			t.Errorf("%s: %q, want %q", s.name, got, s.want)
		}
	}
	f := doc.CreateDocumentFragment()
	x, y := add(t, f, "x"), add(t, f, "y")
	if err := root.InsertBefore(f, a); err != nil {
		t.Fatal(err)
	}
	if got := children(t, root); got != "x y a" {
		t.Errorf("after a fragment: %q", got)
	}
	if f.FirstChild != nil || x.Parent != root || y.Parent != root {
		t.Error("the fragment kept its children")
	}
}

func TestChildrenHookScope(t *testing.T) {
	doc := NewDocument()
	var calls []*Node
	var attachedOnCallback []bool
	doc.Info.Hooks.Children = func(n, child *Node, added bool) func() {
		calls = append(calls, n)
		attachedOnCallback = append(attachedOnCallback, child.Parent == n && !added)
		return nil
	}
	root := add(t, doc, "html")

	script := add(t, root, "script")
	first, second := doc.CreateTextNode("first"), doc.CreateTextNode("second")
	if err := script.AppendChild(first); err != nil {
		t.Fatal(err)
	}
	if err := script.AppendChild(second); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("script insertions called hook %d times, want 2", len(calls))
	}
	if err := script.RemoveChild(first); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("script removal called hook, total calls = %d, want 2", len(calls))
	}

	div := add(t, root, "div")
	if err := div.AppendChild(doc.CreateTextNode("text")); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("ordinary insertion called hook, total calls = %d, want 2", len(calls))
	}

	picture := add(t, root, "picture")
	child := add(t, picture, "source")
	if err := picture.RemoveChild(child); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 4 || calls[2] != picture || calls[3] != picture {
		t.Fatalf("picture changes called hook with %v, want picture twice", calls[2:])
	}
	if !attachedOnCallback[3] {
		t.Fatal("picture removal hook should run before unlinking the child")
	}
}

func TestValidity(t *testing.T) {
	doc := NewDocument()
	doctype := doc.CreateDocumentType("html", "", "")
	if err := doc.AppendChild(doctype); err != nil {
		t.Fatal(err)
	}
	root := add(t, doc, "html")
	div := add(t, root, "div")
	span := add(t, div, "span")
	other, _ := doc.CreateElement("p")
	template := add(t, div, "template")
	shadowed := add(t, div, "div")
	shadow, err := shadowed.AttachShadow("open")
	if err != nil {
		t.Fatal(err)
	}
	inShadow := add(t, shadow, "b")
	leaf := doc.CreateTextNode("x")
	for _, c := range []struct {
		name string
		err  error
		want error
	}{
		{"second element", doc.AppendChild(other), HierarchyRequestError},
		{"text in document", doc.AppendChild(leaf), HierarchyRequestError},
		{"element before doctype", doc.InsertBefore(other, doctype), HierarchyRequestError},
		{"second doctype", doc.AppendChild(doc.CreateDocumentType("x", "", "")), HierarchyRequestError},
		{"doctype in element", div.AppendChild(doc.CreateDocumentType("x", "", "")), HierarchyRequestError},
		{"itself", div.AppendChild(div), HierarchyRequestError},
		{"ancestor", span.AppendChild(div), HierarchyRequestError},
		{"template in its contents", template.Content.AppendChild(template), HierarchyRequestError},
		{"ancestor of template", template.Content.AppendChild(root), HierarchyRequestError},
		{"host in its shadow tree", inShadow.AppendChild(shadowed), HierarchyRequestError},
		{"ancestor of host", shadow.AppendChild(root), HierarchyRequestError},
		{"child of text", leaf.AppendChild(other), HierarchyRequestError},
		{"document", div.AppendChild(NewDocument()), HierarchyRequestError},
		{"reference elsewhere", div.InsertBefore(other, root), NotFoundError},
		{"not a child", div.RemoveChild(root), NotFoundError},
	} {
		if !errors.Is(c.err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, c.err, c.want)
		}
	}
	comment := doc.CreateComment("c")
	if err := doc.InsertBefore(comment, doctype); err != nil {
		t.Error(err)
	}
	if err := doc.ReplaceChild(other, root); err != nil {
		t.Error("replacing the document element:", err)
	}
}

func TestAdoptAndClone(t *testing.T) {
	doc, other := NewDocument(), NewDocument()
	root := add(t, doc, "div")
	root.SetAttribute("id", "a")
	attr := root.GetAttributeNode("id")
	template := add(t, root, "template")
	text(t, template.Content, "inside")
	copy, err := root.CloneNode(true)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.AppendChild(root); err != nil {
		t.Fatal(err)
	}
	for _, n := range []*Node{root, attr, template} {
		if n.OwnerDocument != other {
			t.Errorf("%d %q was not adopted", n.Type, n.Data)
		}
	}
	for _, n := range []*Node{template.Content, template.Content.FirstChild} {
		if n.OwnerDocument != other.TemplateContentsOwner() {
			t.Errorf("template content %d %q was not adopted to the destination's template document", n.Type, n.Data)
		}
	}
	c := copy.FirstChild
	if copy.Parent != nil || copy.OwnerDocument != doc || c.Content == nil || c.Content.Host != c || c.Content.FirstChild.Data != "inside" || c.Content.FirstChild == template.Content.FirstChild {
		t.Error("wrong clone")
	}
}

func TestManyAttributes(t *testing.T) {
	doc := NewDocument()
	e := add(t, doc, "div")
	const n = 100
	for i := range n {
		e.SetAttribute("a"+strconv.Itoa(i), "x")
	}
	e.RemoveAttribute("a3")
	e.SetAttribute("a50", "y")
	if !e.AppendAttribute(Attribute{Key: "new", Val: "1"}) || e.AppendAttribute(Attribute{Key: "new", Val: "2"}) {
		t.Error("AppendAttribute")
	}
	for name, want := range map[string]string{"a0": "x", "A50": "y", "a99": "x", "new": "1"} {
		if got, ok := e.GetAttribute(name); !ok || got != want {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
	if e.HasAttribute("a3") || e.HasAttributeNS("", "a3") || len(e.Attributes) != n {
		t.Error("removed attribute remains", len(e.Attributes))
	}
}

func TestLiveCollections(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	children, kids := root.ChildNodes(), root.Children()
	all, spans := root.GetElementsByTagName("*"), doc.GetElementsByTagName("span")
	classed := root.GetElementsByClassName("c")
	want := func(a, b, c, d, e int) {
		t.Helper()
		got := []int{children.Length(), kids.Length(), all.Length(), spans.Length(), classed.Length()}
		if !slices.Equal(got, []int{a, b, c, d, e}) {
			t.Errorf("lengths %v, want %v", got, []int{a, b, c, d, e})
		}
	}
	want(0, 0, 0, 0, 0)
	text(t, root, "x")
	p := add(t, root, "p")
	span := add(t, p, "span")
	want(2, 1, 2, 1, 0)
	span.SetAttribute("class", "b c")
	want(2, 1, 2, 1, 1)
	p.Remove()
	want(1, 0, 0, 0, 0)
	other := NewDocument()
	other.AppendChild(root)
	add(t, root, "span")
	want(2, 1, 1, 0, 0)
}

func TestRangesUnderMutation(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	a := add(t, root, "a")
	b := add(t, root, "b")
	txt := text(t, b, "hello world")
	r := NewRange(doc)
	check := func(sc *Node, so int, ec *Node, eo int) {
		t.Helper()
		s, e := r.Start(), r.End()
		if s != (Boundary{sc, so}) || e != (Boundary{ec, eo}) {
			t.Errorf("range %s:%d %s:%d, want %s:%d %s:%d", s.Container.Data, s.Offset, e.Container.Data, e.Offset, sc.Data, so, ec.Data, eo)
		}
	}
	r.SetStart(txt, 2)
	r.SetEnd(txt, 8)
	txt.ReplaceData(0, 0, "ab")
	check(txt, 4, txt, 10)
	txt.ReplaceData(2, 5, "")
	check(txt, 2, txt, 5)
	tail, err := txt.SplitText(3)
	if err != nil {
		t.Fatal(err)
	}
	check(txt, 2, tail, 2)
	b.Normalize()
	check(txt, 2, txt, 5)
	r.SetStart(root, 1)
	r.SetEnd(txt, 3)
	a.Remove()
	check(root, 0, txt, 3)
	root.InsertBefore(a, b)
	check(root, 0, txt, 3)
	b.Remove()
	check(root, 0, root, 1)
	r.SetStart(root, 1)
	root.InsertBefore(b, a)
	check(root, 2, root, 2)
	r.SelectNodeContents(txt)
	txt.SetTextContent("x")
	check(txt, 0, txt, 0)
}

func TestIteratorRejectsRemovedReference(t *testing.T) {
	root := add(t, NewDocument(), "r")
	a, b := add(t, root, "a"), add(t, root, "b")
	it := NewNodeIterator(root, ShowAll, func(n *Node) FilterResult {
		if n == b && n.Parent != nil && n.HasAttributeNS("", "remove") {
			n.Remove()
			return Reject
		}
		return Accept
	})
	it.NextNode()
	it.NextNode()
	it.NextNode()
	b.SetAttribute("remove", "")
	if got := it.PreviousNode(); got != a {
		t.Fatal(got)
	}
}

func TestIteratorAcceptsRemovedCandidate(t *testing.T) {
	root := add(t, NewDocument(), "r")
	a, b := add(t, root, "a"), add(t, root, "b")
	it := NewNodeIterator(root, ShowAll, func(n *Node) FilterResult {
		if n == b {
			n.Remove()
		}
		return Accept
	})
	it.NextNode()
	it.NextNode()
	if got := it.NextNode(); got != b {
		t.Fatal(got)
	}
	if got := it.PreviousNode(); got != a {
		t.Fatal(got)
	}
}

func TestNodeIteratorUnderRemoval(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "r")
	a := add(t, root, "a")
	a1 := add(t, a, "a1")
	b := add(t, root, "b")
	it := NewNodeIterator(root, ShowAll, nil)
	for _, want := range []*Node{root, a, a1} {
		if got := it.NextNode(); got != want {
			t.Fatal("iterating", got.Data)
		}
	}
	a.Remove()
	if it.ReferenceNode != root || it.Before {
		t.Error("reference", it.ReferenceNode.Data, it.Before)
	}
	if got := it.NextNode(); got != b {
		t.Error("next", got)
	}
	// With the pointer before the reference, the following node takes over.
	if got := it.PreviousNode(); got != b {
		t.Error("previous", got)
	}
	root.InsertBefore(a, b)
	it = NewNodeIterator(root, ShowAll, nil)
	it.NextNode()
	it.NextNode()
	it.PreviousNode()
	a.Remove()
	if it.ReferenceNode != b || !it.Before {
		t.Error("reference", it.ReferenceNode.Data, it.Before)
	}
}

type edges struct {
	group any
	kept  map[any]bool
}

func (e *edges) Group(key any)   { e.group = key }
func (e *edges) Keep(target any) { e.kept[target] = true }

func traced(v interface{ TraceJS(Trace) }) *edges {
	e := &edges{kept: map[any]bool{}}
	v.TraceJS(e)
	return e
}

type handler struct{ to *Node }

func (h *handler) HandleEvent(*Event) {}
func (h *handler) TraceJS(t Trace)    { t.Keep(h.to) }

func TestTrace(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	host := add(t, root, "div")
	shadow, _ := host.AttachShadow("closed")
	inShadow := add(t, shadow, "p")
	template := add(t, root, "template")
	inTemplate := text(t, template.Content, "x")
	host.SetAttribute("id", "a")
	attr := host.GetAttributeNode("id")
	for _, n := range []*Node{doc, root, host, shadow, inShadow, template, template.Content, inTemplate, attr} {
		if traced(n).group != doc {
			t.Errorf("group of %d %q", n.Type, n.Data)
		}
	}
	detached, _ := doc.CreateElement("span")
	if e := traced(detached); e.group != detached || !e.kept[doc] {
		t.Error("detached node", e)
	}
	listener := &handler{to: detached}
	host.Events(true).Listen("click", listener, ListenerOptions{})
	if e := traced(host); !e.kept[listener] || !e.kept[detached] {
		t.Error("listener edges", e)
	}
	observer := &MutationObserver{}
	observer.Observe(host, ObserveOptions{ChildList: true})
	// The node keeps its observer, not the other way round.
	if !traced(host).kept[observer] || len(traced(observer).kept) != 0 {
		t.Error("observer edges")
	}
	gone := add(t, host, "i")
	gone.Remove()
	if !traced(observer).kept[gone] {
		t.Error("removed node in a record")
	}
	r := NewRange(doc)
	r.SetStart(detached, 0)
	for name, v := range map[string]interface{ TraceJS(Trace) }{
		"range":      r,
		"collection": detached.Children(),
		"list":       detached.ChildNodes(),
		"iterator":   NewNodeIterator(detached, ShowAll, nil),
		"walker":     NewTreeWalker(detached, ShowAll, nil),
	} {
		if !traced(v).kept[detached] {
			t.Errorf("%s does not keep its root", name)
		}
	}
}

// deep builds a chain of n elements from the top, as a script would.
func deep(t *testing.T, n int) (doc, top, bottom *Node) {
	doc = NewDocument()
	top = add(t, doc, "div")
	bottom = top
	for range n {
		bottom = add(t, bottom, "div")
	}
	return doc, top, bottom
}

// Operations on a chain 100,000 levels deep must not recurse or take time that
// grows with the square of the depth.
func TestDeepTrees(t *testing.T) {
	run := func(n int) time.Duration {
		start := time.Now()
		doc, top, bottom := deep(t, n)
		leaf := text(t, bottom, "x")
		for range n {
			// Append and remove at the bottom.
			add(t, bottom, "p").Remove()
			if !bottom.Connected() || bottom.Root() != doc {
				t.Fatal("not connected")
			}
		}
		copy, err := top.CloneNode(true)
		if err != nil {
			t.Fatal(err)
		}
		if top.TextContent() != "x" || copy.TextContent() != "x" || doc.GetElementsByTagName("div").Length() != n+1 {
			t.Fatal("wrong content")
		}
		traced(leaf)
		other := NewDocument()
		if err := other.AppendChild(top); err != nil {
			t.Fatal(err)
		}
		// Take the chain apart from the bottom.
		for v := bottom; v != top; {
			parent := v.Parent
			v.Remove()
			if v.Root() != v {
				t.Fatal("removed node has a parent")
			}
			v = parent
		}
		copy.SetTextContent("")
		return time.Since(start)
	}
	small, large := 12_500, 100_000
	if raceEnabled {
		small, large = 2_500, 20_000
	}
	linear(t, small, large, run)
}

// linear fails if eight times the input takes far more than eight times as
// long. Quadratic work takes 64 times. A busy machine can slow any run, so the
// best of several count.
func linear(t *testing.T, small, large int, run func(int) time.Duration) {
	t.Helper()
	a, b := run(small), run(large)
	for try := 1; b > 24*a+200*time.Millisecond; try++ {
		if try == 5 || b > time.Minute {
			t.Fatalf("%v for %d, %v for %d", a, small, b, large)
		}
		b = min(b, run(large))
	}
	t.Log(a, b)
}

// Scripts may set any number of attributes, and add any number of comments to a
// document.
func TestLinearAttributesAndComments(t *testing.T) {
	small, large := 12_500, 100_000
	if raceEnabled {
		small, large = 2_500, 20_000
	}
	linear(t, small, large, func(n int) time.Duration {
		start := time.Now()
		doc := NewDocument()
		e := add(t, doc, "div")
		for i := range n {
			e.SetAttribute("a"+strconv.Itoa(i), "x")
			doc.AppendChild(doc.CreateComment(""))
		}
		return time.Since(start)
	})
}
