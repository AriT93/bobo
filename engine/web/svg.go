package web

import (
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

const xlinkNS = "http://www.w3.org/1999/xlink"

// svgAnchor has a separate wrapper because SVGAnimatedString.href and the
// HTMLAnchorElement.href attribute have different Web IDL types.
type svgAnchor struct {
	*node
	href *svgAnimatedString
}

func (a *svgAnchor) Href() api.SVGAnimatedString {
	if a.href == nil {
		a.href = &svgAnimatedString{n: a.node}
	}
	return a.href
}

func (a *svgAnchor) SetTarget(v string) error {
	a.n.SetAttributeNS("", "target", v)
	return nil
}

func (a *svgAnchor) Target() string {
	v, _ := a.n.GetAttributeNS("", "target")
	return v
}

type svgAnimatedString struct{ n *node }

func (*svgAnimatedString) IDLName() string       { return "SVGAnimatedString" }
func (s *svgAnimatedString) JSRealm() *js.Realm  { return s.n.w.rl }
func (s *svgAnimatedString) TraceJS(t idl.Trace) { s.n.n.TraceJS(t) }
func (s *svgAnimatedString) BaseVal() string {
	if value, ok := s.n.n.GetAttributeNS("", "href"); ok {
		return value
	}
	value, _ := s.n.n.GetAttributeNS(xlinkNS, "href")
	return value
}
func (s *svgAnimatedString) SetBaseVal(value string) error {
	if _, ok := s.n.n.GetAttributeNS("", "href"); !ok {
		if _, xlink := s.n.n.GetAttributeNS(xlinkNS, "href"); xlink {
			return s.n.n.SetAttributeNS(xlinkNS, "xlink:href", value)
		}
	}
	return s.n.n.SetAttributeNS("", "href", value)
}
func (s *svgAnimatedString) AnimVal() string { return s.BaseVal() }
