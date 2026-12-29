package dom

import (
	"runtime"
	"slices"
	"testing"
	"time"
	"weak"
)

func TestNodeTypeAndWhatToShow(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	text(t, root, "x")
	root.AppendChild(doc.CreateComment("c"))
	pi, _ := doc.CreateProcessingInstruction("p", "")
	root.AppendChild(pi)
	shadow, _ := root.AttachShadow("open")
	for n, want := range map[*Node]uint16{doc: 9, root: 1, root.FirstChild: 3, pi: 7, root.FirstChild.NextSibling: 8, shadow: 11, doc.CreateDocumentFragment(): 11, doc.CreateDocumentType("a", "", ""): 10} {
		if got := n.NodeType(); got != want {
			t.Errorf("%q: %d, want %d", n.Data, got, want)
		}
	}
	// SHOW_COMMENT and SHOW_PROCESSING_INSTRUCTION.
	it := NewNodeIterator(root, 0x80|0x40, nil)
	var got []string
	for n := it.NextNode(); n != nil; n = it.NextNode() {
		got = append(got, n.Data)
	}
	if !slices.Equal(got, []string{"c", ""}) {
		t.Errorf("shown %q", got)
	}
}

func TestSplitTextRanges(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	txt := text(t, root, "abcd")
	for range 3 {
		add(t, root, "br")
	}
	var ranges []*Range
	for offset := range 5 {
		r := NewRange(doc)
		r.SetStart(root, offset)
		r.SetEnd(root, offset)
		ranges = append(ranges, r)
	}
	if _, err := txt.SplitText(2); err != nil {
		t.Fatal(err)
	}
	for before, r := range ranges {
		want := before
		if before >= 1 {
			want++
		}
		if r.Start().Offset != want {
			t.Errorf("offset %d became %d, want %d", before, r.Start().Offset, want)
		}
	}
}

func TestRangeText(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	a := text(t, add(t, root, "p"), "hello")
	root.AppendChild(doc.CreateComment("no"))
	b := text(t, add(t, root, "p"), "world")
	r := NewRange(doc)
	for _, c := range []struct {
		start    *Node
		so       int
		end      *Node
		eo       int
		want     string
		ancestor *Node
	}{
		{a, 1, b, 3, "ellowor", root},
		{a, 1, a, 4, "ell", a},
		{root, 0, root, 3, "helloworld", root},
		{root, 1, root, 3, "world", root},
		{root, 0, b, 1, "hellow", root},
		{a, 5, root, 3, "world", root},
		{root, 3, root, 3, "", root},
	} {
		r.SetStart(c.start, c.so)
		r.SetEnd(c.end, c.eo)
		if got := r.String(); got != c.want || r.CommonAncestorContainer() != c.ancestor {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

func TestClone(t *testing.T) {
	doc := NewDocument()
	html := add(t, doc, "html")
	host := add(t, html, "div")
	shadow, _ := host.AttachShadow("open")
	shadow.Clonable = true
	add(t, shadow, "p")
	template := add(t, html, "template")
	text(t, template.Content, "x")
	shallow, _ := host.CloneNode(false)
	if shallow.Shadow == nil || shallow.Shadow.FirstChild == nil {
		t.Error("a shallow clone lost the shadow tree")
	}
	copy, _ := doc.CloneNode(true)
	c := copy.FirstChild.LastChild
	if c.Content.OwnerDocument != copy.TemplateContentsOwner() || c.Content.FirstChild.OwnerDocument != copy.TemplateContentsOwner() {
		t.Error("template contents belong to the old document")
	}
	if s := copy.FirstChild.FirstChild.Shadow; s.OwnerDocument != copy || s.FirstChild.OwnerDocument != copy {
		t.Error("shadow tree belongs to the old document")
	}
	other := NewDocument()
	imported, err := other.ImportNode(host, true)
	if err != nil || imported.OwnerDocument != other || imported.Shadow.FirstChild.OwnerDocument != other || host.OwnerDocument != doc {
		t.Error("import", err)
	}
	if err := other.AdoptNode(template.Content); err != nil || template.Content.OwnerDocument == other {
		t.Error("template contents were adopted without the template", err)
	}
}

type record struct {
	name string
	log  *[]string
	more func(*Event)
}

func (r record) HandleEvent(e *Event) {
	*r.log = append(*r.log, r.name+" "+e.Target.(*Node).Data)
	if r.more != nil {
		r.more(e)
	}
}

func TestEventsThroughSlots(t *testing.T) {
	doc := NewDocument()
	body := add(t, doc, "body")
	host := add(t, body, "div")
	light := add(t, host, "span")
	shadow, _ := host.AttachShadow("closed")
	wrap := add(t, shadow, "section")
	slot := add(t, wrap, "slot")
	var log []string
	var paths []int
	for _, n := range []*Node{light, slot, wrap, shadow, host, body} {
		name := n.Data
		if n == shadow {
			name = "root"
		}
		n.Events(true).Listen("go", &record{name, &log, func(e *Event) { paths = append(paths, len(e.ComposedPath())) }}, ListenerOptions{})
	}
	// Not composed, but the shadow root is not the root of the target.
	(&Event{Type: "go", Bubbles: true}).Dispatch(light)
	want := []string{"span span", "slot span", "section span", "root span", "div span", "body span"}
	if !slices.Equal(log, want) {
		t.Errorf("path %q, want %q", log, want)
	}
	// A closed tree is hidden from listeners outside it.
	if !slices.Equal(paths, []int{4, 7, 7, 7, 4, 4}) {
		t.Errorf("composed paths %v", paths)
	}
	log = nil
	inside := add(t, wrap, "b")
	inside.Events(true).Listen("go", &record{"b", &log, nil}, ListenerOptions{})
	e := &Event{Type: "go", Bubbles: true, Composed: true}
	e.Dispatch(inside)
	want = []string{"b b", "section b", "root b", "div div", "body div"}
	if !slices.Equal(log, want) || e.Target != nil && e.Target != host {
		t.Errorf("retargeting %q, want %q", log, want)
	}
	log = nil
	(&Event{Type: "go", Bubbles: true}).Dispatch(inside)
	if !slices.Equal(log, want[:3]) {
		t.Errorf("not composed %q", log)
	}
}

func TestEventOptions(t *testing.T) {
	doc := NewDocument()
	outer := add(t, doc, "div")
	inner := add(t, outer, "p")
	var log []string
	var once, passive, stop EventListener
	once = &record{"once", &log, nil}
	passive = &record{"passive", &log, func(e *Event) { e.PreventDefault() }}
	stop = &record{"stop", &log, func(e *Event) { e.StopImmediatePropagation() }}
	inner.Events(true).Listen("go", once, ListenerOptions{Once: true})
	inner.Events(true).Listen("go", passive, ListenerOptions{Passive: true})
	outer.Events(true).Listen("go", &record{"capture", &log, nil}, ListenerOptions{Capture: true})
	outer.Events(true).Listen("go", &record{"bubble", &log, nil}, ListenerOptions{})
	dispatch := func(want ...string) bool {
		t.Helper()
		log = nil
		ok, err := (&Event{Type: "go", Bubbles: true, Cancelable: true}).Dispatch(inner)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(log, want) {
			t.Errorf("got %q, want %q", log, want)
		}
		return ok
	}
	if !dispatch("capture p", "once p", "passive p", "bubble p") {
		t.Error("a passive listener cancelled")
	}
	inner.Events(true).Listen("go", stop, ListenerOptions{})
	inner.Events(true).Listen("go", once, ListenerOptions{})
	dispatch("capture p", "passive p", "stop p")
}

func TestMutationObserver(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	var order []string
	observer := func(name string, opts ObserveOptions) *MutationObserver {
		o := &MutationObserver{}
		o.Pending = func() { order = append(order, name) }
		if err := o.Observe(root, opts); err != nil {
			t.Fatal(err)
		}
		return o
	}
	first := observer("first", ObserveOptions{ChildList: true, Subtree: true})
	second := observer("second", ObserveOptions{ChildList: true, Subtree: true, AttributeFilter: []string{"id"}, AttributeOldValue: true})
	p := add(t, root, "p")
	p.SetAttribute("id", "1")
	p.SetAttribute("id", "2")
	p.SetAttribute("class", "x")
	if !slices.Equal(order, []string{"first", "second"}) {
		t.Errorf("pending %q", order)
	}
	if n := len(first.TakeRecords()); n != 1 {
		t.Error("first", n)
	}
	records := second.TakeRecords()
	if len(records) != 3 || records[1].OldValue != nil || *records[2].OldValue != "1" {
		t.Error("second", records)
	}
	// A removed node is watched until the records are delivered, and moving it
	// to and fro adds no more registrations.
	for range 100 {
		p.Remove()
		root.AppendChild(p)
	}
	p.Remove()
	if len(p.observers) != 2 {
		t.Error("registrations", len(p.observers))
	}
	first.TakeRecords()
	add(t, p, "i")
	if n := len(first.TakeRecords()); n != 1 {
		t.Error("removed subtree", n)
	}
	first.Deliver()
	add(t, p, "i")
	if n := len(first.TakeRecords()); n != 0 {
		t.Error("after delivery", n)
	}
}

func TestAttributeChangesUseFinalValueOnce(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	type change struct{ old, value *string }
	var got []change
	doc.Info.Hooks.Attribute = func(n *Node, ns, name string, old, value *string) {
		if n == root && ns == "" && name == "aria-labelledby" {
			got = append(got, change{old, value})
		}
	}
	o := &MutationObserver{}
	if err := o.Observe(root, ObserveOptions{Attributes: true, AttributeOldValue: true}); err != nil {
		t.Fatal(err)
	}
	root.SetAttribute("aria-labelledby", "one")
	root.SetAttributeNS("", "aria-labelledby", "two")
	root.ToggleAttribute("aria-labelledby")
	a, _ := doc.CreateAttribute("aria-labelledby")
	a.SetValue("three")
	root.SetAttributeNode(a)
	a.SetValue("four")
	root.RemoveAttributeNode(a)
	want := []change{{nil, ptr("one")}, {ptr("one"), ptr("two")}, {ptr("two"), nil}, {nil, ptr("three")}, {ptr("three"), ptr("four")}, {ptr("four"), nil}}
	if len(got) != len(want) {
		t.Fatalf("attribute hook called %d times, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if !sameString(got[i].old, want[i].old) || !sameString(got[i].value, want[i].value) {
			t.Errorf("change %d = (%v, %v), want (%v, %v)", i, got[i].old, got[i].value, want[i].old, want[i].value)
		}
	}
	records := o.TakeRecords()
	if len(records) != len(want) {
		t.Fatalf("observer got %d records, want %d", len(records), len(want))
	}
	for i, r := range records {
		if r.Name != "aria-labelledby" || r.Namespace != "" || !sameString(r.OldValue, want[i].old) {
			t.Errorf("record %d = (%q, %q, %v), want aria-labelledby, empty namespace, %v", i, r.Name, r.Namespace, r.OldValue, want[i].old)
		}
	}
}

func ptr(s string) *string { return &s }

func sameString(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Nothing that watches a tree keeps a removed subtree alive.
func TestRemovedSubtreesAreCollected(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	observer := &MutationObserver{}
	list := root.GetElementsByTagName("*")
	children := root.ChildNodes()
	r := NewRange(doc)
	it := NewNodeIterator(root, ShowAll, nil)
	gone := func() weak.Pointer[Node] {
		p := add(t, root, "p")
		c := add(t, p, "i")
		observer.Observe(c, ObserveOptions{Attributes: true})
		observer.Observe(root, ObserveOptions{ChildList: true, Subtree: true})
		list.Length()
		children.Length()
		r.SelectNodeContents(c)
		it.NextNode()
		it.NextNode()
		c.Root()
		p.Remove()
		observer.Deliver()
		return weak.Make(c)
	}()
	for range 3 {
		runtime.GC()
	}
	if gone.Value() != nil {
		t.Error("the removed subtree is still reachable")
	}
	runtime.KeepAlive(doc)
	runtime.KeepAlive(observer)
	runtime.KeepAlive(list)
	runtime.KeepAlive(children)
	runtime.KeepAlive(r)
	runtime.KeepAlive(it)
}

// Views that scripts drop do not pile up on the nodes.
func TestDroppedViews(t *testing.T) {
	doc := NewDocument()
	root := add(t, doc, "div")
	for i := range 10_000 {
		NewRange(doc)
		NewNodeIterator(root, ShowAll, nil)
		if i%1000 == 999 {
			runtime.GC()
		}
	}
	if len(doc.ranges) > 5000 || len(root.iterators) > 5000 {
		t.Error("kept", len(doc.ranges), len(root.iterators))
	}
}

// Range text and the common ancestor stay linear in wide and deep trees.
func TestLinearRanges(t *testing.T) {
	small, large := 12_500, 100_000
	if raceEnabled {
		small, large = 2_500, 20_000
	}
	linear(t, small, large, func(n int) time.Duration {
		doc, top, bottom := deep(t, n)
		text(t, bottom, "end")
		for range n {
			text(t, top, "x")
		}
		r := NewRange(doc)
		r.SetStart(bottom, 0)
		r.SetEnd(top, len("x"))
		start := time.Now()
		r.SetStart(bottom.FirstChild, 0)
		r.SetEnd(top, top.Length())
		if len(r.String()) != n+3 || r.CommonAncestorContainer() != top {
			t.Fatal("wrong range")
		}
		return time.Since(start)
	})
}
