package bind

import (
	"errors"
	"fmt"
	"slices"

	"github.com/AriT93/bobo/engine/js"
)

// Kind is a set of categories of types, for choosing among overloads and union
// members.
type Kind uint16

// The categories.
const (
	KUndefined Kind = 1 << iota
	KNullable
	KDictionary
	KObject
	KCallback
	KSequence
	KRecord // a record, a callback interface
	KBoolean
	KNumeric
	KString
	KAny // any and promises, which nothing can be told apart from
	KBuffer
)

// Test describes a type. A union has the categories of all its members.
type Test struct {
	Kind    Kind
	Classes []*js.Class // interface types
	Buffers []string    // buffer types
}

// Overload describes one overload of an operation.
type Overload struct {
	Args     []Test
	Required int   // number of arguments that a call needs
	Optional []int // the optional ones
	Variadic bool  // the last one repeats
	// Early converts the arguments that can come before the one that tells the
	// overloads apart.
	Early []func(*Ctx, js.Value) (any, error)
}

// Early makes a converter for Overload.
func Early[T any](from From[T]) func(*Ctx, js.Value) (any, error) {
	return func(c *Ctx, v js.Value) (any, error) { return from(c, v) }
}

// Pick chooses an overload for a call, as the overload resolution algorithm of
// the Web IDL Standard does. It converts the arguments before the one that it
// looks at, since scripts can see the order. Arg then gives the results.
func Pick(c *Ctx, overloads ...Overload) (int, error) {
	n := c.Call.Len()
	longest, variadic := 0, false
	for _, o := range overloads {
		longest, variadic = max(longest, len(o.Args)), variadic || o.Variadic
	}
	if !variadic {
		n = min(n, longest)
	}
	var left []int
	for i, o := range overloads {
		if n >= o.Required && (n <= len(o.Args) || o.Variadic) {
			left = append(left, i)
		}
	}
	switch len(left) {
	case 0:
		return 0, js.TypeErrorf("no overload takes %d argument(s)", c.Call.Len())
	case 1:
		return left[0], nil
	}
	at := func(i, arg int) Test {
		o := overloads[i]
		return o.Args[min(arg, len(o.Args)-1)]
	}
	// The generator has checked that a distinguishing argument exists and that
	// the arguments before it are the same.
	arg := 0
	for ; arg < n; arg++ {
		if distinct(left, func(i int) Test { return at(i, arg) }) {
			break
		}
	}
	if arg == n {
		return left[0], nil
	}
	c.early = make([]early, arg)
	for i := range arg {
		o := &overloads[left[0]]
		if slices.Contains(o.Optional, i) && c.Call.Arg(i).IsUndefined() {
			continue
		}
		x, err := o.Early[min(i, len(o.Args)-1)](c, c.Call.Arg(i))
		if err != nil {
			return 0, prefix(fmt.Sprintf("parameter %d", i+1), err)
		}
		c.early[i] = early{x, true}
	}
	v := c.Call.Arg(arg)
	if v.IsUndefined() {
		for _, i := range left {
			if slices.Contains(overloads[i].Optional, arg) {
				return i, nil
			}
		}
	}
	tests := make([]Test, len(left))
	for i, o := range left {
		tests[i] = at(o, arg)
		tests[i].Kind &^= KUndefined // only unions give it precedence
	}
	i, err := choose(c, v, tests)
	if err != nil {
		return 0, prefix("no overload matches", err)
	}
	return left[i], nil
}

func distinct(left []int, at func(int) Test) bool {
	first := at(left[0])
	for _, i := range left[1:] {
		t := at(i)
		if t.Kind != first.Kind || !slices.Equal(t.Classes, first.Classes) || !slices.Equal(t.Buffers, first.Buffers) {
			return true
		}
	}
	return false
}

// choose finds the type that v converts to.
func choose(c *Ctx, v js.Value, tests []Test) (int, error) {
	find := func(k Kind) int {
		return slices.IndexFunc(tests, func(t Test) bool { return t.Kind&k != 0 })
	}
	rt := c.rt()
	order := []Kind{}
	switch v.Kind() {
	case js.KindUndefined:
		order = append(order, KUndefined, KNullable|KDictionary)
	case js.KindNull:
		order = append(order, KNullable|KDictionary)
	case js.KindBool:
		order = append(order, KBoolean)
	case js.KindNumber:
		order = append(order, KNumeric)
	case js.KindObject:
		if obj, class := rt.Unwrap(v); obj != nil {
			for i, t := range tests {
				if slices.ContainsFunc(t.Classes, class.Is) {
					return i, nil
				}
			}
			if i := find(KObject); i >= 0 {
				return i, nil
			}
		}
		if kind := rt.BufferKind(v); kind != "" {
			for i, t := range tests {
				if slices.Contains(t.Buffers, kind) {
					return i, nil
				}
			}
			if i := find(KObject); i >= 0 {
				return i, nil
			}
		}
		if rt.IsCallable(v) {
			if i := find(KCallback | KObject); i >= 0 {
				return i, nil
			}
		}
		if i := find(KSequence); i >= 0 {
			m, err := c.iterator(v)
			if err != nil {
				return 0, err
			}
			if !m.IsNullish() {
				c.iter = &method{v, m}
				return i, nil
			}
		}
		order = append(order, KDictionary|KRecord|KObject)
	}
	for _, k := range append(order, KString, KNumeric, KBoolean, KAny) {
		if i := find(k); i >= 0 {
			return i, nil
		}
	}
	return 0, js.TypeErrorf("value has none of the possible types")
}

// iterator reads the iterator method of v, once for choosing a type and
// converting to it.
func (c *Ctx) iterator(v js.Value) (js.Value, error) {
	if m := c.iter; m != nil && m.of == v {
		c.iter = nil
		return m.f, nil
	}
	m, err := c.Get(v, js.SymbolIterator)
	if err == nil && !m.IsNullish() && !c.rt().IsCallable(m) {
		err = js.TypeErrorf("Symbol.iterator is not a function")
	}
	return m, err
}

// Case is a member type of a union.
type Case struct {
	Test Test
	From func(*Ctx, js.Value) (any, error)
	// To converts x if it has the Go type of this member.
	To func(c *Ctx, x any) (v js.Value, ok bool, err error)
}

// CaseOf makes a Case.
func CaseOf[T any](t Test, from From[T], to To[T]) Case {
	k := Case{Test: t}
	if from != nil {
		k.From = func(c *Ctx, v js.Value) (any, error) { return from(c, v) }
	}
	if to != nil {
		k.To = func(c *Ctx, x any) (js.Value, bool, error) {
			y, ok := x.(T)
			if !ok {
				return js.Value{}, false, nil
			}
			v, err := to(c, y)
			return v, true, err
		}
	}
	return k
}

// Union converts to one of the member types. Null gives nil, and so does
// undefined unless it is a member.
func Union(nullable bool, cases ...Case) From[any] {
	own := slices.ContainsFunc(cases, func(k Case) bool { return k.Test.Kind&KUndefined != 0 })
	return func(c *Ctx, v js.Value) (any, error) {
		if nullable && v.IsNullish() && !(own && v.IsUndefined()) {
			return nil, nil
		}
		tests := make([]Test, len(cases))
		for i, k := range cases {
			tests[i] = k.Test
		}
		i, err := choose(c, v, tests)
		if err != nil {
			return nil, err
		}
		return cases[i].From(c, v)
	}
}

// ToUnion converts a value by its Go type.
func ToUnion(cases ...Case) To[any] {
	return func(c *Ctx, x any) (js.Value, error) {
		if x == nil {
			return js.Null, nil
		}
		for _, k := range cases {
			if k.To == nil {
				continue
			}
			if v, ok, err := k.To(c, x); ok {
				return v, err
			}
		}
		return js.Value{}, errors.New("the host gave a value outside the union")
	}
}
