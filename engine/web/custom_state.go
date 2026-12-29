package web

import (
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

type customStateSet struct {
	n       *dom.Node
	entries idl.Set[string]
}

func newCustomStateSet(n *dom.Node) *customStateSet {
	s := &customStateSet{n: n}
	s.entries.OnChange = n.Changed
	return s
}

func (*customStateSet) IDLName() string       { return "CustomStateSet" }
func (s *customStateSet) TraceJS(t idl.Trace) { s.n.TraceTo(t) }

func (s *customStateSet) SetEntries() *idl.Set[string] { return &s.entries }
