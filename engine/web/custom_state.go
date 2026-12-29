package web

import (
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

type customStateSet struct {
	n      *dom.Node
	items  []string
	active []bool
	index  map[string]struct{}
}

type customStateIterator struct {
	set   *customStateSet
	index int
	done  bool
}

func (*customStateSet) IDLName() string       { return "CustomStateSet" }
func (s *customStateSet) TraceJS(t idl.Trace) { s.n.TraceTo(t) }
func (s *customStateSet) Size() uint32        { return uint32(len(s.index)) }
func (s *customStateSet) Length() uint32      { return s.Size() }

func (*customStateIterator) IDLName() string                   { return "CustomStateSetIterator" }
func (i *customStateIterator) TraceJS(t idl.Trace)             { t.Keep(i.set) }
func (s *customStateSet) Iterator() api.CustomStateSetIterator { return &customStateIterator{set: s} }
func (i *customStateIterator) Next() (string, bool) {
	if i.done {
		return "", true
	}
	for i.index < len(i.set.items) {
		at := i.index
		i.index++
		if i.set.active[at] {
			return i.set.items[at], false
		}
	}
	i.done = true
	return "", true
}

func (s *customStateSet) Index(index uint32) (string, error) {
	for i, value := range s.items {
		if !s.active[i] {
			continue
		}
		if index == 0 {
			return value, nil
		}
		index--
	}
	return "", ex(dom.IndexSizeError)
}

func (s *customStateSet) Add(value string) (bool, error) {
	if _, ok := s.index[value]; ok {
		return false, nil
	}
	s.index[value] = struct{}{}
	s.items = append(s.items, value)
	s.active = append(s.active, true)
	s.n.SetCustomState(value, true)
	return true, nil
}

func (s *customStateSet) Delete(value string) (bool, error) {
	if _, ok := s.index[value]; !ok {
		return false, nil
	}
	delete(s.index, value)
	s.n.SetCustomState(value, false)
	for k := len(s.items) - 1; k >= 0; k-- {
		if s.active[k] && s.items[k] == value {
			s.active[k] = false
			break
		}
	}
	return true, nil
}

func (s *customStateSet) Has(value string) (bool, error) {
	_, ok := s.index[value]
	return ok, nil
}

func (s *customStateSet) Clear() error {
	for value := range s.index {
		s.n.SetCustomState(value, false)
	}
	for i := range s.active {
		s.active[i] = false
	}
	s.index = make(map[string]struct{})
	return nil
}
