package web

import (
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

type customStateSet struct {
	n       *dom.Node
	entries idl.Set[string]
}

func (*customStateSet) IDLName() string       { return "CustomStateSet" }
func (s *customStateSet) TraceJS(t idl.Trace) { s.n.TraceTo(t) }

func (s *customStateSet) SetEntries() *idl.Set[string] {
	s.entries.OnChange = s.n.Changed
	return &s.entries
}
