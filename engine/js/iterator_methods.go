package js

import (
	"math"
	"strings"
)

type directIterator struct {
	object, next *Ref
	done         bool
	invalidNext  bool
}

func (i *directIterator) release() {
	if i.object != nil {
		i.object.Release()
		i.object = nil
	}
	if i.next != nil {
		i.next.Release()
		i.next = nil
	}
}

func direct(rl *Realm, object Value) (*directIterator, error) {
	return directOwned(rl, object, nil, false)
}

func directOwned(rl *Realm, object Value, owner any, deferInvalid bool) (*directIterator, error) {
	next, err := rl.Get(object, "next")
	if err != nil {
		return nil, err
	}
	if !rl.Runtime().IsCallable(next) {
		if deferInvalid {
			objRef, e := rl.Runtime().NewRef(owner, object)
			if e != nil {
				return nil, e
			}
			return &directIterator{object: objRef, invalidNext: true}, nil
		}
		return nil, TypeErrorf("iterator.next must be callable")
	}
	objRef, err := rl.Runtime().NewRef(owner, object)
	if err != nil {
		return nil, err
	}
	nextRef, err := rl.Runtime().NewRef(owner, next)
	if err != nil {
		objRef.Release()
		return nil, err
	}
	return &directIterator{object: objRef, next: nextRef}, nil
}

func (i *directIterator) step(rl *Realm) (Value, bool, error) {
	if i.done {
		return Undefined, true, nil
	}
	if i.invalidNext {
		i.done = true
		i.release()
		return Undefined, true, TypeErrorf("iterator.next must be callable")
	}
	obj, ok := i.object.Value()
	if !ok {
		return Undefined, true, TypeErrorf("iterator is no longer available")
	}
	next, ok := i.next.Value()
	if !ok {
		return Undefined, true, TypeErrorf("iterator next is no longer available")
	}
	result, err := rl.Call(next, obj)
	if err != nil {
		i.done = true
		i.release()
		return Undefined, true, err
	}
	if !result.IsObject() {
		i.done = true
		i.release()
		return Undefined, true, TypeErrorf("iterator result must be an object")
	}
	done, err := rl.Get(result, "done")
	if err != nil {
		i.done = true
		i.release()
		return Undefined, true, err
	}
	if rl.Runtime().ToBool(done) {
		i.done = true
		i.release()
		return Undefined, true, nil
	}
	value, err := rl.Get(result, "value")
	if err != nil {
		i.done = true
		i.release()
		return Undefined, true, err
	}
	return value, false, nil
}

// closeDirect performs IteratorClose. A pending throw completion wins over
// errors while looking up or calling return.
func closeDirect(rl *Realm, object Value, original error) error {
	ret, err := rl.Get(object, "return")
	if err == nil && !ret.IsNullish() {
		if !rl.Runtime().IsCallable(ret) {
			err = TypeErrorf("iterator.return must be callable")
		} else {
			var result Value
			result, err = rl.Call(ret, object)
			if err == nil && !result.IsObject() {
				err = TypeErrorf("iterator.return must return an object")
			}
		}
	}
	if original != nil {
		return original
	}
	return err
}

func integerArg(v Value, max float64, name string) (int, error) {
	f, ok := v.Float()
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, TypeErrorf("%s must be an integer Number", name)
	}
	if f < 1 || f > max || math.IsInf(f, 0) {
		return 0, &Error{RangeError, name + " is out of range"}
	}
	return int(f), nil
}

func iteratorIncludes(c *Call) (Value, error) {
	if !c.This().IsObject() {
		return Undefined, TypeErrorf("Iterator.prototype.includes called on non-object")
	}
	var skipped int
	skipAll := false
	if c.Arg(1).IsUndefined() {
		skipped = 0
	} else {
		f, ok := c.Arg(1).Float()
		if !ok || math.IsNaN(f) || math.Trunc(f) != f {
			return Undefined, closeDirect(c.Realm, c.This(), TypeErrorf("skippedElements must be an integer Number"))
		}
		if f < 0 || !math.IsInf(f, 0) && f > 9007199254740991 {
			return Undefined, closeDirect(c.Realm, c.This(), &Error{RangeError, "skippedElements is out of range"})
		}
		if math.IsInf(f, 1) {
			skipAll = true
		} else {
			skipped = int(math.Min(f, float64(int(^uint(0)>>1))))
		}
	}
	it, err := direct(c.Realm, c.This())
	if err != nil {
		return Undefined, err
	}
	for range skipped {
		_, done, e := it.step(c.Realm)
		if e != nil {
			return Undefined, e
		}
		if done {
			return False, nil
		}
	}
	if skipAll {
		for {
			_, done, e := it.step(c.Realm)
			if e != nil {
				return Undefined, e
			}
			if done {
				return False, nil
			}
		}
	}
	target := c.Arg(0)
	for {
		value, done, e := it.step(c.Realm)
		if e != nil {
			return Undefined, e
		}
		if done {
			return False, nil
		}
		if sameValueZero(c.Realm.Runtime(), value, target) {
			it.release()
			return Bool(true), closeDirect(c.Realm, c.This(), nil)
		}
	}
}

func sameValueZero(r *Runtime, a, b Value) bool {
	if x, ok := a.Float(); ok {
		if y, yes := b.Float(); yes {
			return x == y || math.IsNaN(x) && math.IsNaN(y)
		}
	}
	return r.Same(a, b)
}

func iteratorJoin(c *Call) (Value, error) {
	if !c.This().IsObject() {
		return Undefined, TypeErrorf("Iterator.prototype.join called on non-object")
	}
	sep := ","
	if !c.Arg(0).IsUndefined() {
		var err error
		sep, err = c.Realm.ToString(c.Arg(0))
		if err != nil {
			return Undefined, closeDirect(c.Realm, c.This(), err)
		}
	}
	it, err := direct(c.Realm, c.This())
	if err != nil {
		return Undefined, err
	}
	var b strings.Builder
	first := true
	for {
		value, done, e := it.step(c.Realm)
		if e != nil {
			return Undefined, e
		}
		if done {
			return c.Realm.NewString(b.String())
		}
		if !first {
			b.WriteString(sep)
		}
		first = false
		if !value.IsNullish() {
			text, e := c.Realm.ToString(value)
			if e != nil {
				return Undefined, closeDirect(c.Realm, c.This(), e)
			}
			b.WriteString(text)
		}
	}
}

type batchIterator struct {
	underlying *directIterator
	size       int
	window     bool
	partial    bool
	buffer     []*Ref
	done       bool
	busy       bool
}

var batchIteratorClass *Class

func init() {
	batchIteratorClass = &Class{
		Name: "IteratorBatch",
		Base: IteratorPrototype,
		New:  func(*Call) (any, error) { return nil, TypeErrorf("Illegal constructor") },
		Members: []*Member{
			{Name: "next", Length: 0, Call: func(c *Call) (Value, error) {
				s, err := batchState(c)
				if err != nil {
					return Undefined, err
				}
				return batchNext(c, s)
			}},
			{Name: "return", Length: 1, Call: func(c *Call) (Value, error) {
				s, err := batchState(c)
				if err != nil {
					return Undefined, err
				}
				return batchReturn(c, s)
			}},
			{Name: "[Symbol.iterator]", Also: SymbolIterator, Length: 0, Call: func(c *Call) (Value, error) { return c.This(), nil }},
		},
	}
}

func batchState(c *Call) (*batchIterator, error) {
	x, err := c.Receiver(batchIteratorClass)
	if err != nil {
		return nil, err
	}
	return x.(*batchIterator), nil
}

func batchNext(c *Call, state *batchIterator) (Value, error) {
	if state.busy {
		return Undefined, TypeErrorf("iterator is already running")
	}
	if state.done {
		return iteratorResult(c.Realm, Undefined, true)
	}
	state.busy = true
	defer func() { state.busy = false }()
	if !state.window {
		values := make([]Value, 0, state.size)
		for len(values) < state.size {
			v, done, err := state.underlying.step(c.Realm)
			if err != nil {
				state.done = true
				return Undefined, err
			}
			if done {
				state.done = true
				break
			}
			values = append(values, v)
		}
		if len(values) == 0 {
			return iteratorResult(c.Realm, Undefined, true)
		}
		a, err := c.Realm.NewArray(values...)
		if err != nil {
			return Undefined, err
		}
		return iteratorResult(c.Realm, a, false)
	}
	for len(state.buffer) < state.size && !state.done {
		v, done, err := state.underlying.step(c.Realm)
		if err != nil {
			state.done = true
			return Undefined, err
		}
		if done {
			state.done = true
			break
		}
		ref, err := c.Realm.Runtime().NewRef(state, v)
		if err != nil {
			return Undefined, err
		}
		state.buffer = append(state.buffer, ref)
	}
	if len(state.buffer) == state.size {
		values := batchValues(state.buffer)
		a, err := c.Realm.NewArray(values...)
		if err != nil {
			return Undefined, err
		}
		state.buffer[0].Release()
		state.buffer = state.buffer[1:]
		return iteratorResult(c.Realm, a, false)
	}
	if state.partial && len(state.buffer) > 0 {
		values := batchValues(state.buffer)
		a, err := c.Realm.NewArray(values...)
		for _, ref := range state.buffer {
			ref.Release()
		}
		state.buffer = nil
		state.done = true
		if err != nil {
			return Undefined, err
		}
		return iteratorResult(c.Realm, a, false)
	}
	for _, ref := range state.buffer {
		ref.Release()
	}
	state.buffer = nil
	state.done = true
	return iteratorResult(c.Realm, Undefined, true)
}

func batchValues(refs []*Ref) []Value {
	values := make([]Value, 0, len(refs))
	for _, ref := range refs {
		if value, ok := ref.Value(); ok {
			values = append(values, value)
		}
	}
	return values
}

func iteratorResult(rl *Realm, value Value, done bool) (Value, error) {
	result, err := rl.NewObject()
	if err != nil {
		return Undefined, err
	}
	if err = rl.Define(result, "value", value, Writable|Enumerable|Configurable); err == nil {
		err = rl.Define(result, "done", Bool(done), Writable|Enumerable|Configurable)
	}
	return result, err
}

func batchReturn(c *Call, state *batchIterator) (Value, error) {
	if state.busy {
		return Undefined, TypeErrorf("iterator is already running")
	}
	if !state.done {
		state.done = true
		if obj, ok := state.underlying.object.Value(); ok {
			err := closeDirect(c.Realm, obj, nil)
			state.underlying.done = true
			state.underlying.release()
			if err != nil {
				return Undefined, err
			}
		}
	}
	return iteratorResult(c.Realm, c.Arg(0), true)
}

func batchIteratorObject(rl *Realm, state *batchIterator) (Value, error) {
	if _, err := rl.classInfo(batchIteratorClass); err != nil {
		return Undefined, err
	}
	cell, err := rl.wrap(batchIteratorClass, state, nil)
	if err != nil {
		return Undefined, err
	}
	return rl.r.own(rl.r.dup(cell.value)), nil
}

func iteratorChunks(c *Call) (Value, error) { return iteratorBatch(c, false) }

func iteratorWindows(c *Call) (Value, error) { return iteratorBatch(c, true) }

func iteratorBatch(c *Call, window bool) (Value, error) {
	if !c.This().IsObject() {
		return Undefined, TypeErrorf("Iterator batch method called on non-object")
	}
	name := "chunkSize"
	if window {
		name = "windowSize"
	}
	size, err := integerArg(c.Arg(0), math.MaxUint32, name)
	if err != nil {
		return Undefined, closeDirect(c.Realm, c.This(), err)
	}
	partial := false
	if window {
		undersized := c.Arg(1)
		mode := "only-full"
		if !undersized.IsUndefined() {
			if undersized.Kind() != KindString {
				return Undefined, closeDirect(c.Realm, c.This(), TypeErrorf("invalid undersized mode"))
			}
			mode, err = c.Realm.ToString(undersized)
			if err != nil {
				return Undefined, closeDirect(c.Realm, c.This(), err)
			}
		}
		if mode == "allow-partial" {
			partial = true
		} else if mode != "only-full" {
			return Undefined, closeDirect(c.Realm, c.This(), TypeErrorf("invalid undersized mode"))
		}
	}
	state := &batchIterator{size: size, window: window, partial: partial}
	obj, err := batchIteratorObject(c.Realm, state)
	if err != nil {
		return Undefined, err
	}
	it, err := directOwned(c.Realm, c.This(), state, true)
	if err != nil {
		return Undefined, err
	}
	state.underlying = it
	return obj, nil
}

func installIteratorMethods(rl *Realm) error {
	proto := rl.Intrinsic(IteratorPrototype)
	for _, spec := range []struct {
		name string
		len  int
		call HostFunc
	}{{"includes", 1, iteratorIncludes}, {"join", 1, iteratorJoin}, {"chunks", 1, iteratorChunks}, {"windows", 1, iteratorWindows}} {
		fn, err := rl.NewFunction(spec.name, spec.len, spec.call)
		if err != nil {
			return err
		}
		if err := rl.Define(proto, spec.name, fn, Configurable|Writable); err != nil {
			return err
		}
	}
	return nil
}
