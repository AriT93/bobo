package bind

import (
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// Exotic operations. They report host errors like methods.

// Index makes the getter for indexed properties.
func Index[T any](f func(c *Ctx, self T, i uint32) (js.Value, error)) func(*js.Realm, any, uint32) (js.Value, error) {
	return func(rl *js.Realm, obj any, i uint32) (js.Value, error) {
		v, err := f(&Ctx{Realm: rl, Owner: obj}, obj.(T), i)
		return v, Throwable(err)
	}
}

// Named makes the getter for named properties.
func Named[T any](f func(c *Ctx, self T, name string) (js.Value, error)) func(*js.Realm, any, string) (js.Value, error) {
	return func(rl *js.Realm, obj any, name string) (js.Value, error) {
		v, err := f(&Ctx{Realm: rl, Owner: obj}, obj.(T), name)
		return v, Throwable(err)
	}
}

// SetKey makes a setter. The key is an index or a name.
func SetKey[T, K any](flags Flags, f func(c *Ctx, self T, key K, v js.Value) error) func(*js.Realm, any, K, js.Value) error {
	return func(rl *js.Realm, obj any, key K, v js.Value) error {
		defer react(rl, flags)()
		return Throwable(f(&Ctx{Realm: rl, Owner: obj}, obj.(T), key, v))
	}
}

// DeleteKey makes a deleter.
func DeleteKey[T, K any](flags Flags, f func(self T, key K) (bool, error)) func(*js.Realm, any, K) (bool, error) {
	return func(rl *js.Realm, obj any, key K) (bool, error) {
		defer react(rl, flags)()
		ok, err := f(obj.(T), key)
		return ok, Throwable(err)
	}
}

// ArrayMethods are the members of an iterable with one type: the methods of
// Array, which work on the indexed properties.
func ArrayMethods() []*js.Member {
	return []*js.Member{
		{Symbol: js.SymbolIterator, Intrinsic: js.ArrayValues, Hidden: true},
		{Name: "entries", Intrinsic: js.ArrayEntries},
		{Name: "keys", Intrinsic: js.ArrayKeys},
		{Name: "values", Intrinsic: js.ArrayValues},
		{Name: "forEach", Intrinsic: js.ArrayForEach},
	}
}

type iterKind uint8

const (
	iterKeys iterKind = 1 << iota
	iterValues
)

// iterator is the host object behind an iterator.
type iterator struct {
	next  func(c *Ctx) (k, v js.Value, ok bool, err error)
	kind  iterKind
	owner any
}

// TraceJS implements js.Tracer.
func (it *iterator) TraceJS(t js.Trace) { t.Keep(it.owner) }

func iteratorClass(name string) *js.Class {
	class := &js.Class{Name: name + " Iterator", Base: js.IteratorPrototype}
	class.Members = []*js.Member{{Name: "next", Call: Method(class, "next", 0, 0, func(c *Ctx, it *iterator) (js.Value, error) {
		var k, v js.Value
		ok, err := false, error(nil)
		if it.next != nil {
			c.Owner = it.owner
			if k, v, ok, err = it.next(c); err != nil {
				return js.Value{}, err
			}
		}
		switch {
		case !ok:
			it.next, v = nil, js.Undefined
		case it.kind == iterKeys:
			v = k
		case it.kind == iterKeys|iterValues:
			if v, err = c.NewArray(k, v); err != nil {
				return js.Value{}, err
			}
		}
		d := NewOutDict(c)
		if d.err == nil {
			d.err = c.Define(d.v, "value", v, js.AllFlags)
		}
		if d.err == nil {
			d.err = c.Define(d.v, "done", js.Bool(!ok), js.AllFlags)
		}
		return d.Value()
	})}}
	return class
}

// iterMethods makes entries, keys, values and forEach. One of the first three
// is also the default iterator.
func iterMethods[T any](class *js.Class, isDefault string, start func(self T) func(*Ctx) (k, v js.Value, ok bool, err error)) []*js.Member {
	iter := iteratorClass(class.Name)
	method := func(name string, kind iterKind) *js.Member {
		m := &js.Member{Name: name, Call: Method(class, name, 0, 0, func(c *Ctx, self T) (js.Value, error) {
			return c.Wrap(iter, &iterator{start(self), kind, c.Owner})
		})}
		if name == isDefault {
			m.Also = js.SymbolIterator
		}
		return m
	}
	return []*js.Member{
		method("entries", iterKeys|iterValues),
		method("keys", iterKeys),
		method("values", iterValues),
		{Name: "forEach", Length: 1, Call: Method(class, "forEach", 1, 0, func(c *Ctx, self T) (js.Value, error) {
			f, this := c.Call.Arg(0), c.Call.Arg(1)
			if !c.rt().IsCallable(f) {
				return js.Value{}, js.TypeErrorf("parameter 1 is not a function")
			}
			for next, more := start(self), true; more; {
				err := c.rt().Scope(func() error {
					k, v, ok, err := next(c)
					if more = ok; !ok || err != nil {
						return err
					}
					_, err = c.Realm.Call(f, this, v, k, receiver(c.Call))
					return err
				})
				if err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		})},
	}
}

// Pairs are the members of an iterable with keys. The list is asked for at
// each step, so changes during an iteration show.
func Pairs[T, K, V any](class *js.Class, list func(T) []idl.Pair[K, V], key To[K], value To[V]) []*js.Member {
	return iterMethods(class, "entries", func(self T) func(*Ctx) (k, v js.Value, ok bool, err error) {
		i := 0
		return func(c *Ctx) (k, v js.Value, ok bool, err error) {
			pairs := list(self)
			if i >= len(pairs) {
				return k, v, false, nil
			}
			p := pairs[i]
			i++
			return both(c, key, value, p)
		}
	})
}

func both[K, V any](c *Ctx, key To[K], value To[V], p idl.Pair[K, V]) (k, v js.Value, ok bool, err error) {
	if k, err = key(c, p.Key); err == nil {
		v, err = value(c, p.Value)
	}
	return k, v, err == nil, err
}

func sized(class *js.Class, size js.HostFunc) *js.Member {
	return &js.Member{Name: "size", Get: size}
}

// Maplike are the members of an interface that is maplike.
func Maplike[T any, K comparable, V any](class *js.Class, get func(T) *idl.Map[K, V], readonly bool,
	key From[K], value From[V], toKey To[K], toValue To[V]) []*js.Member {
	with := func(name string, args int, f func(c *Ctx, m *idl.Map[K, V], k K) (js.Value, error)) *js.Member {
		return &js.Member{Name: name, Length: args, Call: Method(class, name, args, 0, func(c *Ctx, self T) (js.Value, error) {
			k, err := Arg(c, 0, key)
			if err != nil {
				return js.Value{}, err
			}
			return f(c, get(self), k)
		})}
	}
	ms := iterMethods(class, "entries", func(self T) func(*Ctx) (k, v js.Value, ok bool, err error) {
		cur := get(self).Cursor()
		return func(c *Ctx) (k, v js.Value, ok bool, err error) {
			if p, ok := cur.Next(); ok {
				return both(c, toKey, toValue, p)
			}
			return k, v, false, nil
		}
	})
	ms = append(ms,
		sized(class, Method(class, "size", 0, 0, func(_ *Ctx, self T) (js.Value, error) {
			return js.Number(float64(get(self).Len())), nil
		})),
		with("get", 1, func(c *Ctx, m *idl.Map[K, V], k K) (js.Value, error) {
			if v, ok := m.Get(k); ok {
				return toValue(c, v)
			}
			return js.Undefined, nil
		}),
		with("has", 1, func(_ *Ctx, m *idl.Map[K, V], k K) (js.Value, error) {
			_, ok := m.Get(k)
			return js.Bool(ok), nil
		}))
	if readonly {
		return ms
	}
	return append(ms,
		with("set", 2, func(c *Ctx, m *idl.Map[K, V], k K) (js.Value, error) {
			v, err := Arg(c, 1, value)
			if err != nil {
				return js.Value{}, err
			}
			m.Set(k, v)
			return receiver(c.Call), nil
		}),
		with("delete", 1, func(_ *Ctx, m *idl.Map[K, V], k K) (js.Value, error) { return js.Bool(m.Delete(k)), nil }),
		clearMethod(class, func(self T) { get(self).Clear() }))
}

func clearMethod[T any](class *js.Class, f func(T)) *js.Member {
	return &js.Member{Name: "clear", Call: Method(class, "clear", 0, 0, func(_ *Ctx, self T) (js.Value, error) {
		f(self)
		return js.Value{}, nil
	})}
}

// Setlike are the members of an interface that is setlike.
func Setlike[T any, V comparable](class *js.Class, get func(T) *idl.Set[V], readonly bool, value From[V], toValue To[V]) []*js.Member {
	with := func(name string, f func(c *Ctx, s *idl.Set[V], v V) js.Value) *js.Member {
		return &js.Member{Name: name, Length: 1, Call: Method(class, name, 1, 0, func(c *Ctx, self T) (js.Value, error) {
			v, err := Arg(c, 0, value)
			if err != nil {
				return js.Value{}, err
			}
			return f(c, get(self), v), nil
		})}
	}
	ms := iterMethods(class, "values", func(self T) func(*Ctx) (k, v js.Value, ok bool, err error) {
		cur := get(self).Cursor()
		return func(c *Ctx) (k, v js.Value, ok bool, err error) {
			p, ok := cur.Next()
			if !ok {
				return k, v, false, nil
			}
			v, err = toValue(c, p.Key)
			return v, v, err == nil, err
		}
	})
	ms = append(ms,
		sized(class, Method(class, "size", 0, 0, func(_ *Ctx, self T) (js.Value, error) {
			return js.Number(float64(get(self).Len())), nil
		})),
		with("has", func(_ *Ctx, s *idl.Set[V], v V) js.Value { return js.Bool(s.Has(v)) }))
	if readonly {
		return ms
	}
	return append(ms,
		with("add", func(c *Ctx, s *idl.Set[V], v V) js.Value { s.Add(v); return receiver(c.Call) }),
		with("delete", func(_ *Ctx, s *idl.Set[V], v V) js.Value { return js.Bool(s.Delete(v)) }),
		clearMethod(class, func(self T) { get(self).Clear() }))
}
