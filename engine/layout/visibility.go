package layout

import "github.com/AriT93/bobo/engine/dom"

// flatParent is the parent element in the flat tree.
func flatParent(el *dom.Node) *dom.Node {
	if s, ok := el.AssignedSlot().(*dom.Node); ok {
		return s
	}
	p := el.Parent
	if p != nil && p.Type == dom.ShadowRootNode {
		p = p.Host
	}
	if p == nil || p.Type != dom.ElementNode {
		return nil
	}
	return p
}

// boxesOf returns the boxes of an element or text node, after bringing the box
// tree up to date.
func (v *View) boxesOf(n *dom.Node) ([]*box, error) {
	if !v.connected(n) {
		return nil, nil
	}
	if err := v.boxes(); err != nil {
		return nil, err
	}
	return v.tree.boxes[n], nil
}

// Rendered reports whether the element is being rendered: it has a box. An
// element with display: contents has none.
func (v *View) Rendered(el *dom.Node) (bool, error) {
	b, err := v.boxesOf(el)
	return len(b) > 0, err
}

// VisibilityOptions are the options of checkVisibility (CSSOM View §4).
type VisibilityOptions struct {
	// Opacity rejects an element under one with opacity 0.
	Opacity bool
	// Visibility rejects an element whose visibility is not visible.
	Visibility bool
	// ContentVisibilityAuto rejects content that content-visibility: auto
	// skips. Nothing is skipped here, so it has no effect.
	ContentVisibilityAuto bool
}

// CheckVisibility reports what Element.checkVisibility returns. Content under
// content-visibility: hidden has no box, and so is never visible.
func (v *View) CheckVisibility(el *dom.Node, o VisibilityOptions) (bool, error) {
	b, err := v.boxesOf(el)
	if err != nil || len(b) == 0 {
		return false, err
	}
	if o.Visibility && b[0].s.hidden {
		return false, nil
	}
	if o.Opacity {
		for e, i := el, 0; e != nil && i < 2*MaxDepth; e, i = flatParent(e), i+1 {
			if s := v.styleOf(v.engine.Style(e)); s.opacity == 0 {
				return false, nil
			}
		}
	}
	return true, nil
}
