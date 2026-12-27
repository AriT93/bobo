package web

import (
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// selection is the selection of the document. Scripts are the only ones to
// change it so far.
type selection struct {
	w        *Window
	r        *rng // nil without a selection
	backward bool
	queued   bool // a selectionchange event
}

func (*selection) IDLName() string { return "Selection" }
func (s *selection) TraceJS(t idl.Trace) {
	if s.r != nil {
		t.Keep(s.r)
	}
}

func (w *Window) GetSelection() (api.Selection, error) {
	if w.selection == nil {
		w.selection = &selection{w: w}
	}
	return w.selection, nil
}
func (d *document) GetSelection() (api.Selection, error) {
	if d != d.w.doc {
		return nil, nil
	}
	return d.w.GetSelection()
}

// rng returns the range, unless a script moved it out of the document.
func (s *selection) rng() *dom.Range {
	if s.r == nil || s.r.r.Start().Container.Root() != s.w.doc.n {
		return nil
	}
	return s.r.r
}

func (s *selection) set(r *rng, backward bool) {
	s.r, s.backward = r, backward
	if s.queued {
		return
	}
	s.queued = true
	s.w.loop.Post(js.SourceUser, func() error {
		s.queued = false
		s.w.fire(s.w.doc.n, "selectionchange", false, false)
		return nil
	})
}

// ends returns the anchor and the focus.
func (s *selection) ends() (anchor, focus dom.Boundary) {
	r := s.rng()
	if r == nil {
		return
	}
	if s.backward {
		return r.End(), r.Start()
	}
	return r.Start(), r.End()
}

func (s *selection) AnchorNode() api.Node {
	a, _ := s.ends()
	return as[api.Node](a.Container)
}
func (s *selection) AnchorOffset() uint32 { a, _ := s.ends(); return uint32(a.Offset) }
func (s *selection) FocusNode() api.Node {
	_, f := s.ends()
	return as[api.Node](f.Container)
}
func (s *selection) FocusOffset() uint32 { _, f := s.ends(); return uint32(f.Offset) }
func (s *selection) IsCollapsed() bool   { r := s.rng(); return r == nil || r.Collapsed() }
func (s *selection) RangeCount() uint32 {
	if s.rng() == nil {
		return 0
	}
	return 1
}
func (s *selection) Type() string {
	switch r := s.rng(); {
	case r == nil:
		return "None"
	case r.Collapsed():
		return "Caret"
	}
	return "Range"
}
func (s *selection) Direction() string {
	switch r := s.rng(); {
	case r == nil || r.Collapsed():
		return "none"
	case s.backward:
		return "backward"
	}
	return "forward"
}
func (s *selection) String() string {
	if r := s.rng(); r != nil {
		return r.String()
	}
	return ""
}
func (s *selection) GetRangeAt(i uint32) (api.Range, error) {
	if i != 0 || s.rng() == nil {
		return nil, ex(dom.IndexSizeError)
	}
	return s.r, nil
}
func (s *selection) AddRange(r api.Range) error {
	if v := r.(*rng); v.r.Start().Container.Root() == s.w.doc.n && s.rng() == nil {
		s.set(v, false)
	}
	return nil
}
func (s *selection) RemoveRange(r api.Range) error {
	if s.r == nil || r != api.Range(s.r) {
		return ex(dom.NotFoundError)
	}
	s.set(nil, false)
	return nil
}
func (s *selection) RemoveAllRanges() error {
	if s.r != nil {
		s.set(nil, false)
	}
	return nil
}
func (s *selection) Empty() error { return s.RemoveAllRanges() }

// SetBaseAndExtent selects from an anchor to a focus, in either order.
func (s *selection) SetBaseAndExtent(a api.Node, ao uint32, f api.Node, fo uint32) error {
	r, back := dom.NewRange(s.w.doc.n), false
	if err := r.SetStart(domNode(a), int(ao)); err != nil {
		return ex(err)
	}
	// An end before the start takes the start with it.
	if err := r.SetEnd(domNode(f), int(fo)); err != nil {
		return ex(err)
	}
	if domNode(a).Root() != s.w.doc.n || domNode(f).Root() != s.w.doc.n {
		return nil
	}
	if r.Start() != (dom.Boundary{Container: domNode(a), Offset: int(ao)}) {
		back = true
		if err := r.SetEnd(domNode(a), int(ao)); err != nil {
			return ex(err)
		}
	}
	s.set(&rng{s.w, r}, back)
	return nil
}
func (s *selection) Collapse(n api.Node, o uint32) error {
	if n == nil {
		return s.RemoveAllRanges()
	}
	return s.SetBaseAndExtent(n, o, n, o)
}
func (s *selection) SetPosition(n api.Node, o uint32) error { return s.Collapse(n, o) }
func (s *selection) collapse(start bool) error {
	r := s.rng()
	if r == nil {
		return ex(dom.InvalidStateError)
	}
	r = r.CloneRange()
	r.Collapse(start)
	s.set(&rng{s.w, r}, false)
	return nil
}
func (s *selection) CollapseToStart() error { return s.collapse(true) }
func (s *selection) CollapseToEnd() error   { return s.collapse(false) }
func (s *selection) Extend(n api.Node, o uint32) error {
	if domNode(n).Root() != s.w.doc.n {
		return nil
	}
	a, _ := s.ends()
	if a.Container == nil {
		return ex(dom.InvalidStateError)
	}
	return s.SetBaseAndExtent(as[api.Node](a.Container), uint32(a.Offset), n, o)
}
func (s *selection) SelectAllChildren(n api.Node) error {
	size := 0
	for c := domNode(n).FirstChild; c != nil; c = c.NextSibling {
		size++
	}
	return s.SetBaseAndExtent(n, 0, n, uint32(size))
}

// Modify needs layout and words.
func (s *selection) Modify(alter, direction, granularity string) error { return nil }
func (s *selection) DeleteFromDocument() error {
	if s.rng() == nil {
		return nil
	}
	return s.r.DeleteContents()
}
func (s *selection) ContainsNode(n api.Node, partial bool) (bool, error) {
	r, v := s.rng(), domNode(n)
	if r == nil || v.Root() != s.w.doc.n {
		return false, nil
	}
	if partial {
		return r.Intersects(v), nil
	}
	whole := &dom.Range{}
	if v.Parent == nil {
		return false, nil
	}
	if err := whole.SelectNode(v); err != nil {
		return false, ex(err)
	}
	a, err := r.CompareBoundary(false, whole, false)
	b, err2 := r.CompareBoundary(true, whole, true)
	return err == nil && err2 == nil && a <= 0 && b >= 0, nil
}
