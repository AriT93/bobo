package web

import (
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
)

var ariaElementAttributes = map[string]string{
	"ariaActiveDescendantElement": "aria-activedescendant",
	"ariaControlsElements":        "aria-controls",
	"ariaDescribedByElements":     "aria-describedby",
	"ariaDetailsElements":         "aria-details",
	"ariaErrorMessageElements":    "aria-errormessage",
	"ariaFlowToElements":          "aria-flowto",
	"ariaLabelledByElements":      "aria-labelledby",
	"ariaOwnsElements":            "aria-owns",
}

func (n *node) ariaGet(name string, list bool) []*dom.Node {
	attr := ariaElementAttributes[name]
	if explicit, ok := n.ariaExplicit[attr]; ok {
		out := make([]*dom.Node, 0, len(explicit))
		for _, candidate := range explicit {
			if ariaReferenceInScope(n.n, candidate) {
				out = append(out, candidate)
			}
		}
		if !list && len(out) > 1 {
			return out[:1]
		}
		return out
	}
	value, present := n.n.GetAttribute(attr)
	if n.ariaInternals {
		value, present = n.ariaInternalAttrs[attr]
		if n.ariaInternalAttrs == nil {
			present = false
		}
	}
	if !present {
		return nil
	}
	ids := []string{value}
	if list {
		ids = strings.Fields(value)
	}
	out := make([]*dom.Node, 0, len(ids))
	root := n.n.Root()
	for _, id := range ids {
		if candidate := root.GetElementById(id); candidate != nil {
			out = append(out, candidate)
		}
	}
	return out
}

func ariaReferenceInScope(owner, candidate *dom.Node) bool {
	if owner == nil || candidate == nil {
		return false
	}
	for root := owner.Root(); root != nil; {
		if candidate.Root() == root {
			return true
		}
		if root.Type != dom.ShadowRootNode || root.Host == nil {
			break
		}
		root = root.Host.Root()
	}
	return false
}

func (n *node) ariaSet(name string, values []*dom.Node) {
	attr := ariaElementAttributes[name]
	if values == nil {
		delete(n.ariaExplicit, attr)
		if n.ariaInternals {
			delete(n.ariaInternalAttrs, attr)
		} else {
			n.n.RemoveAttribute(attr)
		}
		return
	}
	if n.ariaExplicit == nil {
		n.ariaExplicit = make(map[string][]*dom.Node)
	}
	if n.ariaInternals {
		if n.ariaInternalAttrs == nil {
			n.ariaInternalAttrs = make(map[string]string)
		}
		n.ariaInternalAttrs[attr] = ""
	} else {
		n.n.SetAttribute(attr, "")
	}
	n.ariaExplicit[attr] = append([]*dom.Node(nil), values...)
}

type elementInternals struct{ node }

func (e *elementInternals) IDLName() string { return "ElementInternals" }

func (n *node) AttachInternals() (api.ElementInternals, error) {
	if n.internals != nil {
		return nil, notSupported("attachInternals() was already called")
	}
	if n.ce == nil || n.ce.def == nil {
		return nil, notSupported("the element is not a custom element")
	}
	b := *n
	b.ariaInternals = true
	b.ariaExplicit = nil
	b.ariaInternalAttrs = nil
	e := &elementInternals{node: b}
	n.internals = e
	return e, nil
}

func (n *node) clearARIAExplicit(name string) {
	if _, ok := n.ariaExplicit[name]; ok {
		delete(n.ariaExplicit, name)
	}
}

func (n *node) AriaActiveDescendantElement() api.Element {
	items := n.ariaGet("ariaActiveDescendantElement", false)
	if len(items) == 0 {
		return nil
	}
	return as[api.Element](items[0])
}
func (n *node) SetAriaActiveDescendantElement(value api.Element) error {
	if value == nil {
		n.ariaSet("ariaActiveDescendantElement", nil)
	} else {
		n.ariaSet("ariaActiveDescendantElement", []*dom.Node{domNode(value)})
	}
	return nil
}

func (n *node) ariaListGet(name string) *[]api.Element {
	items := n.ariaGet(name, true)
	if items == nil {
		return nil
	}
	out := make([]api.Element, len(items))
	for i, item := range items {
		out[i] = as[api.Element](item)
	}
	return &out
}

func (n *node) ariaListSet(name string, values *[]api.Element) error {
	if values == nil {
		n.ariaSet(name, nil)
		return nil
	}
	out := make([]*dom.Node, len(*values))
	for i, value := range *values {
		out[i] = domNode(value)
	}
	n.ariaSet(name, out)
	return nil
}

func (n *node) AriaControlsElements() *[]api.Element { return n.ariaListGet("ariaControlsElements") }
func (n *node) SetAriaControlsElements(v *[]api.Element) error {
	return n.ariaListSet("ariaControlsElements", v)
}
func (n *node) AriaDescribedByElements() *[]api.Element {
	return n.ariaListGet("ariaDescribedByElements")
}
func (n *node) SetAriaDescribedByElements(v *[]api.Element) error {
	return n.ariaListSet("ariaDescribedByElements", v)
}
func (n *node) AriaDetailsElements() *[]api.Element { return n.ariaListGet("ariaDetailsElements") }
func (n *node) SetAriaDetailsElements(v *[]api.Element) error {
	return n.ariaListSet("ariaDetailsElements", v)
}
func (n *node) AriaErrorMessageElements() *[]api.Element {
	return n.ariaListGet("ariaErrorMessageElements")
}
func (n *node) SetAriaErrorMessageElements(v *[]api.Element) error {
	return n.ariaListSet("ariaErrorMessageElements", v)
}
func (n *node) AriaFlowToElements() *[]api.Element { return n.ariaListGet("ariaFlowToElements") }
func (n *node) SetAriaFlowToElements(v *[]api.Element) error {
	return n.ariaListSet("ariaFlowToElements", v)
}
func (n *node) AriaLabelledByElements() *[]api.Element {
	return n.ariaListGet("ariaLabelledByElements")
}
func (n *node) SetAriaLabelledByElements(v *[]api.Element) error {
	return n.ariaListSet("ariaLabelledByElements", v)
}
func (n *node) AriaOwnsElements() *[]api.Element { return n.ariaListGet("ariaOwnsElements") }
func (n *node) SetAriaOwnsElements(v *[]api.Element) error {
	return n.ariaListSet("ariaOwnsElements", v)
}
