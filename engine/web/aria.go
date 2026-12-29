package web

import (
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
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
	return ariaGet(n.n, n.ariaExplicit, name, list)
}

func ariaGet(owner *dom.Node, explicitValues map[string][]*dom.Node, name string, list bool) []*dom.Node {
	attr := ariaElementAttributes[name]
	if explicit, ok := explicitValues[attr]; ok {
		out := make([]*dom.Node, 0, len(explicit))
		for _, candidate := range explicit {
			if ariaReferenceInScope(owner, candidate) {
				out = append(out, candidate)
			}
		}
		if !list && len(out) > 1 {
			return out[:1]
		}
		return out
	}
	value, present := owner.GetAttributeNS("", attr)
	if !present {
		return nil
	}
	ids := []string{value}
	if list {
		ids = strings.Fields(value)
	}
	out := make([]*dom.Node, 0, len(ids))
	root := owner.Root()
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
	ariaSet(&n.ariaExplicit, name, values)
	if values == nil {
		n.n.RemoveAttribute(ariaElementAttributes[name])
	} else {
		n.n.SetAttributeNS("", ariaElementAttributes[name], "")
	}
}

func ariaSet(explicitValues *map[string][]*dom.Node, name string, values []*dom.Node) {
	attr := ariaElementAttributes[name]
	if values == nil {
		delete(*explicitValues, attr)
		return
	}
	if *explicitValues == nil {
		*explicitValues = make(map[string][]*dom.Node)
	}
	(*explicitValues)[attr] = append([]*dom.Node(nil), values...)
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

func (i *elementInternals) ariaGet(name string, list bool) []*dom.Node {
	attr := ariaElementAttributes[name]
	if _, ok := i.ariaExplicit[attr]; !ok {
		return nil
	}
	return ariaGet(i.node.n, i.ariaExplicit, name, list)
}

func (i *elementInternals) ariaSet(name string, values []*dom.Node) {
	ariaSet(&i.ariaExplicit, name, values)
}

func (i *elementInternals) AriaActiveDescendantElement() api.Element {
	items := i.ariaGet("ariaActiveDescendantElement", false)
	if len(items) == 0 {
		return nil
	}
	return as[api.Element](items[0])
}
func (i *elementInternals) SetAriaActiveDescendantElement(value api.Element) error {
	if value == nil {
		i.ariaSet("ariaActiveDescendantElement", nil)
	} else {
		i.ariaSet("ariaActiveDescendantElement", []*dom.Node{domNode(value)})
	}
	return nil
}

func (i *elementInternals) ariaListGet(name string) *[]api.Element {
	items := i.ariaGet(name, true)
	if _, ok := i.ariaExplicit[ariaElementAttributes[name]]; !ok {
		return nil
	}
	out := make([]api.Element, len(items))
	for k, item := range items {
		out[k] = as[api.Element](item)
	}
	return &out
}
func (i *elementInternals) ariaListSet(name string, values *[]api.Element) error {
	if values == nil {
		i.ariaSet(name, nil)
		return nil
	}
	out := make([]*dom.Node, len(*values))
	for k, value := range *values {
		out[k] = domNode(value)
	}
	i.ariaSet(name, out)
	return nil
}

func (i *elementInternals) AriaControlsElements() *[]api.Element {
	return i.ariaListGet("ariaControlsElements")
}
func (i *elementInternals) SetAriaControlsElements(v *[]api.Element) error {
	return i.ariaListSet("ariaControlsElements", v)
}
func (i *elementInternals) AriaDescribedByElements() *[]api.Element {
	return i.ariaListGet("ariaDescribedByElements")
}
func (i *elementInternals) SetAriaDescribedByElements(v *[]api.Element) error {
	return i.ariaListSet("ariaDescribedByElements", v)
}
func (i *elementInternals) AriaDetailsElements() *[]api.Element {
	return i.ariaListGet("ariaDetailsElements")
}
func (i *elementInternals) SetAriaDetailsElements(v *[]api.Element) error {
	return i.ariaListSet("ariaDetailsElements", v)
}
func (i *elementInternals) AriaErrorMessageElements() *[]api.Element {
	return i.ariaListGet("ariaErrorMessageElements")
}
func (i *elementInternals) SetAriaErrorMessageElements(v *[]api.Element) error {
	return i.ariaListSet("ariaErrorMessageElements", v)
}
func (i *elementInternals) AriaFlowToElements() *[]api.Element {
	return i.ariaListGet("ariaFlowToElements")
}
func (i *elementInternals) SetAriaFlowToElements(v *[]api.Element) error {
	return i.ariaListSet("ariaFlowToElements", v)
}
func (i *elementInternals) AriaLabelledByElements() *[]api.Element {
	return i.ariaListGet("ariaLabelledByElements")
}
func (i *elementInternals) SetAriaLabelledByElements(v *[]api.Element) error {
	return i.ariaListSet("ariaLabelledByElements", v)
}
func (i *elementInternals) AriaOwnsElements() *[]api.Element {
	return i.ariaListGet("ariaOwnsElements")
}
func (i *elementInternals) SetAriaOwnsElements(v *[]api.Element) error {
	return i.ariaListSet("ariaOwnsElements", v)
}

func (i *elementInternals) ReflectGet(attr string) (string, bool) {
	return i.ariaValues[attr], i.ariaPresent[attr]
}
func (i *elementInternals) ReflectSet(attr string, value *string) {
	if value == nil {
		delete(i.ariaValues, attr)
		delete(i.ariaPresent, attr)
	} else {
		if i.ariaValues == nil {
			i.ariaValues, i.ariaPresent = make(map[string]string), make(map[string]bool)
		}
		i.ariaValues[attr], i.ariaPresent[attr] = *value, true
	}
}
func (i *elementInternals) ReflectURL(value string) string { return i.node.ReflectURL(value) }
func (i *elementInternals) ReflectTokens(attr string) idl.Object {
	return i.node.ReflectTokens(attr)
}
