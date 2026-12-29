package web

import (
	"slices"
	"weak"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

type customStateEntry struct {
	value      string
	prev, next *customStateEntry
}

type customStateSet struct {
	n                 *dom.Node
	root              customStateEntry
	index             map[string]*customStateEntry
	iterators         []weak.Pointer[customStateIterator]
	iteratorCleanupAt int
}

type customStateIterator struct {
	set     *customStateSet
	next    *customStateEntry
	done    bool
	entries bool
}

func (*customStateSet) IDLName() string       { return "CustomStateSet" }
func (s *customStateSet) TraceJS(t idl.Trace) { s.n.TraceTo(t) }
func (s *customStateSet) Size() uint32        { return uint32(len(s.index)) }

func (s *customStateSet) init() {
	if s.index == nil {
		s.index = make(map[string]*customStateEntry)
		s.root.next, s.root.prev = &s.root, &s.root
	}
}

func (*customStateIterator) IDLName() string       { return "CustomStateSetIterator" }
func (i *customStateIterator) TraceJS(t idl.Trace) { t.Keep(i.set) }
func (i *customStateIterator) Next() (string, bool) {
	if i.done || i.next == &i.set.root {
		i.done = true
		return "", true
	}
	e := i.next
	i.next = e.next
	return e.value, false
}
func (i *customStateIterator) IsEntries() bool { return i.entries }

func (s *customStateSet) Iterator() api.CustomStateSetIterator {
	s.init()
	if len(s.iterators) >= max(2*s.iteratorCleanupAt, 16) {
		s.compactIterators()
	}
	i := &customStateIterator{set: s, next: s.root.next}
	s.iterators = append(s.iterators, weak.Make(i))
	return i
}

func (s *customStateSet) compactIterators() {
	s.iterators = slices.DeleteFunc(s.iterators, func(p weak.Pointer[customStateIterator]) bool {
		i := p.Value()
		return i == nil || i.done
	})
	s.iteratorCleanupAt = len(s.iterators)
}

func (s *customStateSet) Entries() api.CustomStateSetIterator {
	i := s.Iterator().(*customStateIterator)
	i.entries = true
	return i
}

func (s *customStateSet) Add(value string) error {
	s.init()
	if _, ok := s.index[value]; ok {
		return nil
	}
	e := &customStateEntry{value: value, prev: s.root.prev, next: &s.root}
	e.prev.next, s.root.prev = e, e
	s.index[value] = e
	s.n.Changed()
	s.iterators = slices.DeleteFunc(s.iterators, func(p weak.Pointer[customStateIterator]) bool {
		i := p.Value()
		if i == nil || i.done {
			return true
		}
		if !i.done && i.next == &s.root {
			i.next = e
		}
		return false
	})
	s.iteratorCleanupAt = len(s.iterators)
	return nil
}

func (s *customStateSet) Delete(value string) (bool, error) {
	s.init()
	e, ok := s.index[value]
	if !ok {
		return false, nil
	}
	delete(s.index, value)
	e.prev.next, e.next.prev = e.next, e.prev
	s.n.Changed()
	s.iterators = slices.DeleteFunc(s.iterators, func(p weak.Pointer[customStateIterator]) bool {
		i := p.Value()
		if i == nil || i.done {
			return true
		}
		if i.next == e {
			i.next = e.next
		}
		return false
	})
	s.iteratorCleanupAt = len(s.iterators)
	e.prev, e.next = nil, nil
	return true, nil
}

func (s *customStateSet) Has(value string) (bool, error) {
	s.init()
	_, ok := s.index[value]
	return ok, nil
}

func (s *customStateSet) Clear() error {
	s.init()
	if len(s.index) == 0 {
		return nil
	}
	s.index = make(map[string]*customStateEntry)
	s.root.next, s.root.prev = &s.root, &s.root
	s.n.Changed()
	s.iterators = slices.DeleteFunc(s.iterators, func(p weak.Pointer[customStateIterator]) bool {
		i := p.Value()
		if i == nil || i.done {
			return true
		}
		if !i.done {
			i.next = &s.root
		}
		return false
	})
	s.iteratorCleanupAt = len(s.iterators)
	return nil
}
