package web

import (
	"errors"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/layout"
)

// Rendered gives Options.Layout views of engine/layout. The page fills in what
// a view asks it for.
func Rendered(o layout.Options) func(LayoutContext) Layout {
	return func(c LayoutContext) Layout {
		o := o
		if c.ImageSize != nil {
			o.ImageSize = c.ImageSize
		}
		if c.Image != nil {
			o.Image = c.Image
		}
		o.URL, o.Check, o.Scripting, o.Sheets = c.Document.Info.URL, c.Check, true, c.Sheets
		return &view{View: layout.NewView(c.Document, o), warn: c.Warn}
	}
}

// view is a layout.View for the bindings. A document that is too much work
// has no boxes. The page hears of other errors, which come from Check.
type view struct {
	*layout.View
	warn   func(string)
	warned bool
}

func (r *view) err(err error) error {
	if !errors.Is(err, layout.ErrTooMuchWork) {
		return err
	}
	if !r.warned {
		r.warned = true
		r.warn("the document is too much work to lay out, so nothing in it has a size")
	}
	return nil
}

func (r *view) ResolvedValue(el *dom.Node, pseudo, name string) (string, error) {
	s, err := r.View.ResolvedValue(el, pseudo, name)
	return s, r.err(err)
}
func (r *view) InnerText(el *dom.Node) (string, error) {
	s, err := r.View.InnerText(el)
	if errors.Is(err, layout.ErrTooMuchWork) {
		s = el.TextContent()
	}
	return s, r.err(err)
}
func (r *view) CheckVisibility(el *dom.Node, opacity, visibility bool) (bool, error) {
	ok, err := r.View.CheckVisibility(el, layout.VisibilityOptions{Opacity: opacity, Visibility: visibility})
	return ok || errors.Is(err, layout.ErrTooMuchWork), r.err(err)
}
func (r *view) BoundingClientRect(n *dom.Node) (Rect, error) {
	x, err := r.View.BoundingClientRect(n)
	return x, r.err(err)
}
func (r *view) ClientRects(n *dom.Node) ([]Rect, error) {
	x, err := r.View.ClientRects(n)
	return x, r.err(err)
}
func (r *view) OffsetParent(el *dom.Node) (*dom.Node, error) {
	p, err := r.View.OffsetParent(el)
	return p, r.err(err)
}
func (r *view) OffsetRect(el *dom.Node) (Rect, error) {
	x, err := r.View.OffsetRect(el)
	return x, r.err(err)
}
func (r *view) ClientRect(el *dom.Node) (Rect, error) {
	x, err := r.View.ClientRect(el)
	return x, r.err(err)
}
func (r *view) ScrollSize(el *dom.Node) (w, h float64, err error) {
	w, h, err = r.View.ScrollSize(el)
	return w, h, r.err(err)
}
func (r *view) ElementsFromPoint(x, y float64, all bool) ([]*dom.Node, error) {
	if all {
		list, err := r.View.ElementsFromPoint(x, y)
		return list, r.err(err)
	}
	n, err := r.View.ElementFromPoint(x, y)
	if n == nil {
		return nil, r.err(err)
	}
	return []*dom.Node{n}, r.err(err)
}

// Intersection takes everything as visible when there is no layout, so that
// pages load what they show late.
func (r *view) Intersection(el, root *dom.Node, grow func(Rect) Rect) (layout.Crossing, error) {
	c, err := r.View.Intersection(el, root, grow)
	if errors.Is(err, layout.ErrTooMuchWork) {
		c.Ratio, c.In = 1, true
	}
	return c, r.err(err)
}
func (r *view) Size(el *dom.Node) (w, h float64, content Rect, err error) {
	w, h, content, err = r.View.Size(el)
	return w, h, content, r.err(err)
}

// ScrollTo stops at the end of the content.
func (r *view) ScrollTo(x, y float64) {
	env := r.Environment()
	w, h, _ := r.View.ScrollSize(scroller(r.Document()))
	r.View.ScrollTo(min(x, w-env.Width), min(y, h-env.Height))
}

// SetElementScroll does nothing for an element that shows what overflows.
func (r *view) SetElementScroll(el *dom.Node, x, y float64) {
	s := r.Style(el)
	if s == nil {
		return
	}
	w, h, _ := r.View.ScrollSize(el)
	c, _ := r.View.ClientRect(el)
	if v := s.Keyword("overflow-x"); v == "visible" || v == "clip" {
		w = c.W
	}
	if v := s.Keyword("overflow-y"); v == "visible" || v == "clip" {
		h = c.H
	}
	r.View.SetElementScroll(el, min(x, w-c.W), min(y, h-c.H))
}
