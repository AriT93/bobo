package web

import (
	"cmp"
	"slices"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// filter runs a NodeFilter for a walk. An error ends the walk and is kept.
type filter struct {
	w      *Window
	root   *dom.Node
	show   uint32
	cb     api.NodeFilter
	active bool
	err    error
}

func (f *filter) test(n *dom.Node) dom.FilterResult {
	if f.active {
		f.err = ex(dom.InvalidStateError)
		return dom.Abort
	}
	f.active = true
	r, err := f.cb.AcceptNode(nil, as[api.Node](n))
	f.active = false
	if err == nil && f.w.rt.Interrupted() {
		err = js.ErrInterrupted
	}
	switch {
	case err != nil:
		f.err = err
		return dom.Abort
	case r == 1:
		return dom.Accept
	case r == 2:
		return dom.Reject
	}
	return dom.Skip
}

func (f *filter) dom() dom.Filter {
	if f.cb == nil {
		return nil
	}
	return f.test
}

func (f *filter) result(n *dom.Node) (api.Node, error) {
	err := f.err
	f.err = nil
	if err != nil {
		return nil, err
	}
	return as[api.Node](n), nil
}

func (f *filter) Root() api.Node         { return as[api.Node](f.root) }
func (f *filter) WhatToShow() uint32     { return f.show }
func (f *filter) Filter() api.NodeFilter { return f.cb }

type nodeIterator struct {
	filter
	it *dom.NodeIterator
}

func (*nodeIterator) IDLName() string                    { return "NodeIterator" }
func (i *nodeIterator) TraceJS(t idl.Trace)              { i.it.TraceJS(t) }
func (i *nodeIterator) ReferenceNode() api.Node          { return as[api.Node](i.it.ReferenceNode) }
func (i *nodeIterator) PointerBeforeReferenceNode() bool { return i.it.Before }
func (i *nodeIterator) NextNode() (api.Node, error)      { return i.result(i.it.NextNode()) }
func (i *nodeIterator) PreviousNode() (api.Node, error)  { return i.result(i.it.PreviousNode()) }
func (i *nodeIterator) Detach() error                    { return nil }

type treeWalker struct {
	filter
	it *dom.TreeWalker
}

func (*treeWalker) IDLName() string         { return "TreeWalker" }
func (t *treeWalker) TraceJS(to idl.Trace)  { t.it.TraceJS(to) }
func (t *treeWalker) CurrentNode() api.Node { return as[api.Node](t.it.CurrentNode) }
func (t *treeWalker) SetCurrentNode(n api.Node) error {
	t.it.CurrentNode = domNode(n)
	return nil
}
func (t *treeWalker) ParentNode() (api.Node, error)      { return t.result(t.it.ParentNode()) }
func (t *treeWalker) FirstChild() (api.Node, error)      { return t.result(t.it.FirstChild()) }
func (t *treeWalker) LastChild() (api.Node, error)       { return t.result(t.it.LastChild()) }
func (t *treeWalker) PreviousSibling() (api.Node, error) { return t.result(t.it.PreviousSibling()) }
func (t *treeWalker) NextSibling() (api.Node, error)     { return t.result(t.it.NextSibling()) }
func (t *treeWalker) PreviousNode() (api.Node, error)    { return t.result(t.it.PreviousNode()) }
func (t *treeWalker) NextNode() (api.Node, error)        { return t.result(t.it.NextNode()) }

// own makes the filter a possession of the walker, which it may refer to.
func (f *filter) own(walker idl.Object) error {
	if f.cb == nil {
		return nil
	}
	_, err := binding.Classes.Wrap(f.w.rl, walker)
	if err == nil {
		f.cb, err = bind.Give(f.w.rt, walker, f.cb)
	}
	return err
}

func (d *document) CreateNodeIterator(root api.Node, show uint32, cb api.NodeFilter) (api.NodeIterator, error) {
	i := &nodeIterator{filter: filter{w: d.w, root: domNode(root), show: show, cb: cb}}
	i.it = dom.NewNodeIterator(i.root, show, i.filter.dom())
	return i, i.own(i)
}

func (d *document) CreateTreeWalker(root api.Node, show uint32, cb api.NodeFilter) (api.TreeWalker, error) {
	t := &treeWalker{filter: filter{w: d.w, root: domNode(root), show: show, cb: cb}}
	t.it = dom.NewTreeWalker(t.root, show, t.filter.dom())
	return t, t.own(t)
}

// mutationObserver is a MutationObserver.
type mutationObserver struct {
	w  *Window
	o  dom.MutationObserver
	cb api.MutationCallback
	id uint64 // in the order of creation, in which they are told
}

func (*mutationObserver) IDLName() string { return "MutationObserver" }

// TraceJS joins the wrapper with the observer that the nodes keep.
func (m *mutationObserver) TraceJS(t idl.Trace) {
	t.Group(&m.o)
	m.o.TraceJS(t)
}

type observers struct{ w *Window }

func (s observers) New(cb api.MutationCallback) (api.MutationObserver, error) {
	s.w.observers++
	m := &mutationObserver{w: s.w, cb: cb, id: s.w.observers}
	m.o.Pending = func() { s.w.pendingObserver(m) }
	m.o.Callback = func(rs []dom.MutationRecord) {
		if err := cb.Call(m, m.records(rs), m); err != nil {
			s.w.report(err)
		}
	}
	return m, nil
}

func (m *mutationObserver) records(rs []dom.MutationRecord) []api.MutationRecord {
	out := make([]api.MutationRecord, len(rs))
	for i := range rs {
		out[i] = &mutationRecord{m.w, rs[i]}
	}
	return out
}

func (m *mutationObserver) Observe(n api.Node, i api.MutationObserverInit) error {
	o := dom.ObserveOptions{
		ChildList: i.ChildList, Subtree: i.Subtree,
		Attributes:            i.Attributes.Value || !i.Attributes.Set && (i.AttributeOldValue.Set || i.AttributeFilter.Set),
		CharacterData:         i.CharacterData.Value || !i.CharacterData.Set && i.CharacterDataOldValue.Set,
		AttributeOldValue:     i.AttributeOldValue.Value,
		CharacterDataOldValue: i.CharacterDataOldValue.Value,
	}
	switch {
	case !o.ChildList && !o.Attributes && !o.CharacterData:
		return idl.TypeErrorf("nothing to observe")
	case !o.Attributes && (o.AttributeOldValue || i.AttributeFilter.Set):
		return idl.TypeErrorf("attributes is false")
	case !o.CharacterData && o.CharacterDataOldValue:
		return idl.TypeErrorf("characterData is false")
	}
	if i.AttributeFilter.Set {
		o.AttributeFilter = append([]string{}, i.AttributeFilter.Value...)
	}
	return ex(m.o.Observe(domNode(n), o))
}

func (m *mutationObserver) Disconnect() error { m.o.Disconnect(); return nil }
func (m *mutationObserver) TakeRecords() ([]api.MutationRecord, error) {
	return m.records(m.o.TakeRecords()), nil
}

type mutationRecord struct {
	w *Window
	r dom.MutationRecord
}

func (*mutationRecord) IDLName() string               { return "MutationRecord" }
func (r *mutationRecord) TraceJS(t idl.Trace)         { r.r.TraceJS(t) }
func (r *mutationRecord) Type() string                { return string(r.r.Type) }
func (r *mutationRecord) Target() api.Node            { return as[api.Node](r.r.Target) }
func (r *mutationRecord) PreviousSibling() api.Node   { return as[api.Node](r.r.PreviousSibling) }
func (r *mutationRecord) NextSibling() api.Node       { return as[api.Node](r.r.NextSibling) }
func (r *mutationRecord) AttributeNamespace() *string { return opt(r.r.Namespace) }
func (r *mutationRecord) AttributeName() *string      { return opt(r.r.Name) }
func (r *mutationRecord) OldValue() *string           { return r.r.OldValue }
func (r *mutationRecord) AddedNodes() api.NodeList    { return &nodeList{r.w, dom.StaticList(r.r.Added)} }
func (r *mutationRecord) RemovedNodes() api.NodeList {
	return &nodeList{r.w, dom.StaticList(r.r.Removed)}
}

// pendingObserver queues the microtask that tells the observers. The pin keeps
// the wrapper of the observer until then, as the standard's list does.
func (w *Window) pendingObserver(m *mutationObserver) {
	if _, err := binding.Classes.Wrap(w.rl, m); err != nil || w.rt.Pin(m) != nil {
		return
	}
	w.pending = append(w.pending, m)
	w.queueNotify()
}

// slotsChanged is called when a document first has slots to tell about. They
// are told in the microtask of the observers, after them.
func (w *Window) slotsChanged(d *dom.Node) {
	w.slotted = append(w.slotted, d)
	w.queueNotify()
}

func (w *Window) queueNotify() {
	if w.notifying {
		return
	}
	w.notifying = true
	w.rl.Microtask(func() error {
		w.notifying = false
		list := w.pending
		w.pending = nil
		var slots []*dom.Node
		for _, d := range w.slotted {
			slots = append(slots, d.TakeSlotChanges()...)
		}
		w.slotted = nil
		slices.SortFunc(list, func(a, b *mutationObserver) int { return cmp.Compare(a.id, b.id) })
		for _, m := range list {
			w.rt.Unpin(m)
			m.o.Deliver()
		}
		for _, s := range slots {
			w.fire(s, "slotchange", true, false)
		}
		return nil
	})
}

// rng is a Range.
type rng struct {
	w *Window
	r *dom.Range
}

type ranges struct{ w *Window }

func (s ranges) New() (api.Range, error) { return s.w.doc.CreateRange() }
func (d *document) CreateRange() (api.Range, error) {
	return &rng{d.w, dom.NewRange(d.n)}, nil
}

func (*rng) IDLName() string                     { return "Range" }
func (r *rng) TraceJS(t idl.Trace)               { r.r.TraceJS(t) }
func (r *rng) StartContainer() api.Node          { return as[api.Node](r.r.Start().Container) }
func (r *rng) StartOffset() uint32               { return uint32(r.r.Start().Offset) }
func (r *rng) EndContainer() api.Node            { return as[api.Node](r.r.End().Container) }
func (r *rng) EndOffset() uint32                 { return uint32(r.r.End().Offset) }
func (r *rng) Collapsed() bool                   { return r.r.Collapsed() }
func (r *rng) String() string                    { return r.r.String() }
func (r *rng) CommonAncestorContainer() api.Node { return as[api.Node](r.r.CommonAncestorContainer()) }
func (r *rng) SetStart(n api.Node, o uint32) error {
	return ex(r.r.SetStart(domNode(n), int(o)))
}
func (r *rng) SetEnd(n api.Node, o uint32) error { return ex(r.r.SetEnd(domNode(n), int(o))) }
func (r *rng) SetStartBefore(n api.Node) error   { return ex(r.r.SetStartBeside(domNode(n), false)) }
func (r *rng) SetStartAfter(n api.Node) error    { return ex(r.r.SetStartBeside(domNode(n), true)) }
func (r *rng) SetEndBefore(n api.Node) error     { return ex(r.r.SetEndBeside(domNode(n), false)) }
func (r *rng) SetEndAfter(n api.Node) error      { return ex(r.r.SetEndBeside(domNode(n), true)) }
func (r *rng) Collapse(start bool) error         { r.r.Collapse(start); return nil }
func (r *rng) SelectNode(n api.Node) error       { return ex(r.r.SelectNode(domNode(n))) }
func (r *rng) SelectNodeContents(n api.Node) error {
	return ex(r.r.SelectNodeContents(domNode(n)))
}
func (r *rng) CompareBoundaryPoints(how uint16, o api.Range) (int16, error) {
	if how > 3 {
		return 0, notSupported("this comparison")
	}
	// START_TO_START, START_TO_END, END_TO_END, END_TO_START: other to this.
	c, err := r.r.CompareBoundary(how == 1 || how == 2, o.(*rng).r, how == 2 || how == 3)
	return int16(c), ex(err)
}
func (r *rng) CloneRange() (api.Range, error) { return &rng{r.w, r.r.CloneRange()}, nil }
func (r *rng) Detach() error                  { return nil }
func (r *rng) ComparePoint(n api.Node, o uint32) (int16, error) {
	c, err := r.r.ComparePoint(domNode(n), int(o))
	return int16(c), ex(err)
}
func (r *rng) IsPointInRange(n api.Node, o uint32) (bool, error) {
	if domNode(n).Root() != r.r.Start().Container.Root() {
		return false, nil
	}
	c, err := r.r.ComparePoint(domNode(n), int(o))
	return c == 0 && err == nil, ex(err)
}
func (r *rng) IntersectsNode(n api.Node) (bool, error) { return r.r.Intersects(domNode(n)), nil }
func (r *rng) DeleteContents() error                   { _, err := r.r.Contents(true, false); return ex(err) }
func (r *rng) ExtractContents() (api.DocumentFragment, error) {
	f, err := r.r.Contents(true, true)
	return as[api.DocumentFragment](f), ex(err)
}
func (r *rng) CloneContents() (api.DocumentFragment, error) {
	f, err := r.r.Contents(false, true)
	return as[api.DocumentFragment](f), ex(err)
}
func (r *rng) InsertNode(n api.Node) error       { return ex(r.r.InsertNode(domNode(n))) }
func (r *rng) SurroundContents(n api.Node) error { return ex(r.r.SurroundContents(domNode(n))) }
func (r *rng) CreateContextualFragment(s string) (api.DocumentFragment, error) {
	c := r.r.Start().Container
	if c.Type != dom.ElementNode {
		c = c.Parent
	}
	if c == nil || c.Type != dom.ElementNode || c.Data == "html" && c.NamespaceURI == dom.HTML && c.HTMLDocument() {
		c = r.w.obj(r.r.Start().Container).(based).base().body()
	}
	f, err := r.w.parseFragment(c, s)
	if err != nil {
		return nil, err
	}
	for v := f.FirstChild; v != nil; v = v.Next(f) {
		v.SetHostFlag(false) // these scripts run when they are inserted
	}
	return as[api.DocumentFragment](f), nil
}

type staticRange struct {
	w *Window
	i api.StaticRangeInit
}

type staticRanges struct{ w *Window }

func (s staticRanges) New(i api.StaticRangeInit) (api.StaticRange, error) {
	for _, n := range []*dom.Node{domNode(i.StartContainer), domNode(i.EndContainer)} {
		if n.Type == dom.DoctypeNode || n.Type == dom.AttributeNode {
			return nil, ex(dom.InvalidNodeTypeError)
		}
	}
	return &staticRange{s.w, i}, nil
}

func (*staticRange) IDLName() string            { return "StaticRange" }
func (r *staticRange) TraceJS(t idl.Trace)      { keepAll(t, r.i.StartContainer, r.i.EndContainer) }
func (r *staticRange) StartContainer() api.Node { return r.i.StartContainer }
func (r *staticRange) StartOffset() uint32      { return r.i.StartOffset }
func (r *staticRange) EndContainer() api.Node   { return r.i.EndContainer }
func (r *staticRange) EndOffset() uint32        { return r.i.EndOffset }
func (r *staticRange) Collapsed() bool {
	return r.i.StartContainer == r.i.EndContainer && r.i.StartOffset == r.i.EndOffset
}
