// Package idl has the Go types that generated interfaces use. It knows nothing
// of JavaScript, so a DOM can implement the interfaces without an engine.
package idl

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"weak"
)

// Object is implemented by every host object. The name is that of its most
// derived interface, such as "HTMLDivElement".
type Object interface{ IDLName() string }

// Trace is js.Trace, for host objects that keep others alive. They implement
// TraceJS(idl.Trace). The README of package js has the rules.
type Trace = interface {
	Group(key any)
	Keep(target any)
}

// Any is a value of the type any: nil for null, Undefined, bool, float64,
// string or an Opaque. A host may also give an Object or any integer.
type Any = any

// Undefined is the undefined value in an Any.
type Undefined struct{}

// Opaque is a script value that Go can only pass around: an object, a symbol
// or a big integer. Two for the same object and holder are equal.
type Opaque interface {
	// HostObject returns the host object that the script object stands for, or
	// nil.
	HostObject() Object
}

// Optional is an argument or dictionary member that may be missing.
type Optional[T any] struct {
	Value T
	Set   bool
}

// Some returns a present Optional.
func Some[T any](v T) Optional[T] { return Optional[T]{v, true} }

// Or returns the value, or other if it is missing.
func (o Optional[T]) Or(other T) T {
	if o.Set {
		return o.Value
	}
	return other
}

// Pair is an entry of a record or of an iterable with keys.
type Pair[K, V any] struct {
	Key   K
	Value V
}

// Buffer is a copy of an ArrayBuffer or of a view. The kind is the name of the
// type, such as "Uint8Array".
type Buffer struct {
	Kind string
	Data []byte
}

// ErrorKind is the type of an Error.
type ErrorKind uint8

// The kinds of errors.
const (
	TypeError ErrorKind = iota
	RangeError
)

// Error makes the binding throw a TypeError or RangeError.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string {
	return [...]string{"TypeError: ", "RangeError: "}[e.Kind] + e.Message
}

// TypeErrorf returns a TypeError.
func TypeErrorf(format string, args ...any) error {
	return &Error{TypeError, fmt.Sprintf(format, args...)}
}

// DOMException is an error that scripts see as a DOMException.
type DOMException struct{ Name, Message string }

func (e *DOMException) Error() string { return e.Name + ": " + e.Message }

// IDLName implements Object.
func (*DOMException) IDLName() string { return "DOMException" }

// NewDOMException returns an exception with one of the standard names.
func NewDOMException(name, format string, args ...any) error {
	return &DOMException{name, fmt.Sprintf(format, args...)}
}

// ExceptionNames are the names with a legacy code. The code is the index plus
// one. Empty ones are no longer used.
var ExceptionNames = [...]string{
	"IndexSizeError", "", "HierarchyRequestError", "WrongDocumentError", "InvalidCharacterError",
	"", "NoModificationAllowedError", "NotFoundError", "NotSupportedError", "InUseAttributeError",
	"InvalidStateError", "SyntaxError", "InvalidModificationError", "NamespaceError", "InvalidAccessError",
	"", "TypeMismatchError", "SecurityError", "NetworkError", "AbortError",
	"URLMismatchError", "QuotaExceededError", "TimeoutError", "InvalidNodeTypeError", "DataCloneError",
}

// Code is the legacy code of the exception, or 0.
func (e *DOMException) Code() uint16 {
	for i, n := range ExceptionNames {
		if n != "" && n == e.Name {
			return uint16(i + 1)
		}
	}
	return 0
}

// ErrGone is returned by a callback whose holder has died.
var ErrGone = errors.New("the callback is gone")

// Promise is a promise on the Go side. Use it only where the script runs, such
// as in tasks of the event loop.
type Promise[T any] struct {
	settled  bool
	value    T
	err      error
	watchers []func(T, error)

	// Binding is for the generated code.
	Binding any
}

// Resolve fulfills the promise, unless it is settled.
func (p *Promise[T]) Resolve(v T) { p.settle(v, nil) }

// Reject rejects the promise, unless it is settled.
func (p *Promise[T]) Reject(err error) {
	var zero T
	p.settle(zero, err)
}

func (p *Promise[T]) settle(v T, err error) {
	if p.settled {
		return
	}
	p.settled, p.value, p.err = true, v, err
	list := p.watchers
	p.watchers = nil
	for _, f := range list {
		f(v, err)
	}
}

// Then calls f when the promise is settled, at once if it already is.
func (p *Promise[T]) Then(f func(T, error)) {
	if p.settled {
		f(p.value, p.err)
		return
	}
	p.watchers = append(p.watchers, f)
}

// Map is an ordered map with the iteration rules of a JavaScript Map: a cursor
// sees entries added during iteration and none that were removed.
type Map[K comparable, V any] struct {
	index           map[any]*entry[K, V]
	head, tail      *entry[K, V]
	cursors         []weak.Pointer[Cursor[K, V]]
	cursorCleanupAt int
}

type entry[K comparable, V any] struct {
	pair       Pair[K, V]
	prev, next *entry[K, V]
	deleted    bool
}

func mapKey(k any) any {
	switch f := k.(type) {
	case float64:
		if math.IsNaN(f) {
			return "NaN\x00" // equal to itself, and no float64
		}
	case float32:
		if f != f {
			return "NaN\x00"
		}
	}
	return k
}

func (m *Map[K, V]) init() {
	if m.index == nil {
		m.index = map[any]*entry[K, V]{}
		m.head = &entry[K, V]{}
		m.tail = m.head
	}
}

// Len is the number of entries.
func (m *Map[K, V]) Len() int { return len(m.index) }

// Get returns the value for a key.
func (m *Map[K, V]) Get(k K) (v V, ok bool) {
	if e := m.index[mapKey(k)]; e != nil {
		return e.pair.Value, true
	}
	return v, false
}

// Set adds or changes an entry.
func (m *Map[K, V]) Set(k K, v V) {
	m.init()
	if e := m.index[mapKey(k)]; e != nil {
		e.pair.Value = v
		return
	}
	switch f := any(k).(type) { // -0 is stored as 0
	case float64:
		if f == 0 {
			k = any(float64(0)).(K)
		}
	case float32:
		if f == 0 {
			k = any(float32(0)).(K)
		}
	}
	e := &entry[K, V]{pair: Pair[K, V]{k, v}, prev: m.tail}
	m.tail.next, m.tail = e, e
	m.index[mapKey(k)] = e
}

// Delete removes an entry.
func (m *Map[K, V]) Delete(k K) bool {
	e := m.index[mapKey(k)]
	if e == nil {
		return false
	}
	delete(m.index, mapKey(k))
	e.prev.next = e.next
	if e.next != nil {
		e.next.prev = e.prev
	} else {
		m.tail = e.prev
	}
	m.cursors = slices.DeleteFunc(m.cursors, func(p weak.Pointer[Cursor[K, V]]) bool {
		c := p.Value()
		if c == nil {
			return true
		}
		if c.at == e {
			c.at = e.prev
		}
		return false
	})
	m.cursorCleanupAt = len(m.cursors)
	e.prev, e.next = nil, nil
	return true
}

// Clear removes all entries.
func (m *Map[K, V]) Clear() {
	if len(m.index) == 0 {
		return
	}
	for e := m.head.next; e != nil; {
		next := e.next
		e.prev, e.next = nil, nil
		e = next
	}
	m.head.next = nil
	m.tail = m.head
	m.index = make(map[any]*entry[K, V])
	m.cursors = slices.DeleteFunc(m.cursors, func(p weak.Pointer[Cursor[K, V]]) bool {
		c := p.Value()
		if c == nil {
			return true
		}
		if c.at != nil {
			c.at = m.head
		}
		return false
	})
	m.cursorCleanupAt = len(m.cursors)
}

// Cursor iterates over a Map.
type Cursor[K comparable, V any] struct {
	m  *Map[K, V]
	at *entry[K, V]
}

// Cursor starts an iteration.
func (m *Map[K, V]) Cursor() *Cursor[K, V] {
	m.init()
	if len(m.cursors) >= max(2*m.cursorCleanupAt, 16) {
		m.cursors = slices.DeleteFunc(m.cursors, func(p weak.Pointer[Cursor[K, V]]) bool {
			c := p.Value()
			return c == nil || c.at == nil
		})
		m.cursorCleanupAt = len(m.cursors)
	}
	c := &Cursor[K, V]{m: m, at: m.head}
	m.cursors = append(m.cursors, weak.Make(c))
	return c
}

// Next returns the next entry.
func (c *Cursor[K, V]) Next() (p Pair[K, V], ok bool) {
	if c.at == nil {
		c.finish()
		return p, false
	}
	c.at = c.at.next
	if c.at == nil {
		c.finish()
		return p, false // finished for good, even if entries are added
	}
	return c.at.pair, true
}

func (c *Cursor[K, V]) finish() {
	c.m.cursors = slices.DeleteFunc(c.m.cursors, func(p weak.Pointer[Cursor[K, V]]) bool {
		x := p.Value()
		return x == nil || x == c
	})
	c.m.cursorCleanupAt = len(c.m.cursors)
}

// Set is an ordered set, a Map without values.
type Set[V comparable] struct {
	Map[V, struct{}]
	OnChange func()
}

// Add adds a value.
func (s *Set[V]) Add(v V) {
	if s.Has(v) {
		return
	}
	s.Set(v, struct{}{})
	if s.OnChange != nil {
		s.OnChange()
	}
}

// Has tells whether the set has v.
func (s *Set[V]) Has(v V) bool { _, ok := s.Get(v); return ok }

// Delete removes v and tells the set's owner when it changed.
func (s *Set[V]) Delete(v V) bool {
	if !s.Map.Delete(v) {
		return false
	}
	if s.OnChange != nil {
		s.OnChange()
	}
	return true
}

// Clear removes all entries and tells the set's owner when it changed.
func (s *Set[V]) Clear() {
	if s.Len() == 0 {
		return
	}
	s.Map.Clear()
	if s.OnChange != nil {
		s.OnChange()
	}
}
