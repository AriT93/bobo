package js

import (
	"math"
	"strings"
	"unicode/utf8"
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

func (i *directIterator) visit(rl *Realm, use func(Value) error) (bool, error) {
	var done bool
	err := rl.Runtime().Scope(func() error {
		if rl.Runtime().Interrupted() {
			return ErrInterrupted
		}
		value, finished, err := i.stepInScope(rl)
		done = finished
		if err != nil || done {
			return err
		}
		return use(value)
	})
	return done, err
}

func (i *directIterator) stepInScope(rl *Realm) (Value, bool, error) {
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
		done, e := it.visit(c.Realm, func(Value) error { return nil })
		if e != nil {
			return Undefined, e
		}
		if done {
			return False, nil
		}
	}
	if skipAll {
		for {
			done, e := it.visit(c.Realm, func(Value) error { return nil })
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
		matched := false
		done, e := it.visit(c.Realm, func(value Value) error {
			matched = sameValueZero(c.Realm.Runtime(), value, target)
			return nil
		})
		if e != nil {
			return Undefined, e
		}
		if done {
			return False, nil
		}
		if matched {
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
	if int64(len(sep)) > (c.Realm.r.opt.MemoryLimit-c.Realm.r.used())/4 {
		return Undefined, closeDirect(c.Realm, c.This(), &Error{RangeError, "join separator exceeds the memory limit"})
	}
	it, err := direct(c.Realm, c.This())
	if err != nil {
		return Undefined, err
	}
	var b strings.Builder
	first := true
	var units int64
	for {
		done, e := it.visit(c.Realm, func(value Value) error {
			if !first {
				if err := appendJoin(&b, sep, &units, c.Realm); err != nil {
					return closeDirect(c.Realm, c.This(), err)
				}
			}
			first = false
			if !value.IsNullish() {
				text, err := c.Realm.ToString(value)
				if err != nil {
					return closeDirect(c.Realm, c.This(), err)
				}
				if err = appendJoin(&b, text, &units, c.Realm); err != nil {
					return closeDirect(c.Realm, c.This(), err)
				}
			}
			return nil
		})
		if e != nil {
			return Undefined, e
		}
		if done {
			return c.Realm.NewString(b.String())
		}
	}
}

const maxJoinStringUnits = int64(1<<30 - 1)

func appendJoin(b *strings.Builder, s string, units *int64, rl *Realm) error {
	var added int64
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == 0xed && s[i+1]&0xe0 == 0xa0 {
			i += 3 // ToString's encoded lone surrogate is one UTF-16 unit.
			added++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r > 0xffff {
			added += 2
		} else {
			added++
		}
		i += n
	}
	if *units+added > maxJoinStringUnits {
		return &Error{RangeError, "joined string is too long"}
	}
	// The builder is outside the JavaScript heap. Charge room for its growth,
	// the final JS string, and the conversion buffer against the heap budget.
	newLen := int64(b.Len()) + int64(len(s))
	available := rl.r.opt.MemoryLimit - rl.r.used()
	if newLen > available/4 {
		return &Error{RangeError, "joined string exceeds the memory limit"}
	}
	b.WriteString(s)
	*units += added
	return nil
}

type batchIterator struct {
	underlying *directIterator
	size       int
	window     bool
	partial    bool
	buffer     *Ref // of the window: an array with count elements, the oldest at head
	head       int
	count      int
	done       bool
	busy       bool
}

var batchIteratorClass *Class

func init() {
	batchIteratorClass = &Class{
		Name: "IteratorBatch",
		Base: IteratorHelperPrototype,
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
		values, err := c.Realm.NewArray()
		if err != nil {
			return Undefined, err
		}
		count := 0
		for count < state.size {
			done, err := state.underlying.visit(c.Realm, func(v Value) error {
				if err := c.Realm.Define(values, count, v, AllFlags); err != nil {
					return err
				}
				count++
				return nil
			})
			if err != nil {
				state.done = true
				return Undefined, err
			}
			if done {
				state.done = true
				break
			}
		}
		if count == 0 {
			return iteratorResult(c.Realm, Undefined, true)
		}
		return iteratorResult(c.Realm, values, false)
	}
	return windowNext(c, state)
}

// windowNext gives the next window. The buffer is an array of the page, a ring
// once it is full, so that it counts as memory of the page.
func windowNext(c *Call, s *batchIterator) (Value, error) {
	rl := c.Realm
	if s.buffer == nil {
		array, err := rl.NewArray()
		if err != nil {
			return Undefined, err
		}
		if s.buffer, err = rl.Runtime().NewRef(s, array); err != nil {
			return Undefined, err
		}
	}
	buffer, ok := s.buffer.Value()
	if !ok {
		return Undefined, TypeErrorf("iterator is no longer available")
	}
	full := s.count == s.size
	for first := true; first || s.count < s.size; first = false {
		done, err := s.underlying.visit(rl, func(v Value) error {
			at := s.count
			if full {
				at = s.head
			}
			if err := rl.Define(buffer, at, v, AllFlags); err != nil {
				return err
			}
			if full {
				s.head = (s.head + 1) % s.size
			} else {
				s.count++
			}
			return nil
		})
		if err != nil {
			s.finish()
			return Undefined, err
		}
		if done {
			partial := s.partial && !full && s.count > 0
			s.finish()
			if !partial {
				return iteratorResult(rl, Undefined, true)
			}
			break
		}
	}
	window, err := rl.NewArray()
	if err != nil {
		return Undefined, err
	}
	for i := range s.count {
		err := rl.Runtime().Scope(func() error {
			if rl.Runtime().Interrupted() {
				return ErrInterrupted
			}
			v, err := rl.Get(buffer, (s.head+i)%s.count)
			if err != nil {
				return err
			}
			return rl.Define(window, i, v, AllFlags)
		})
		if err != nil {
			return Undefined, err
		}
	}
	return iteratorResult(rl, window, false)
}

func (s *batchIterator) finish() {
	s.done = true
	if s.buffer != nil {
		s.buffer.Release()
		s.buffer = nil
	}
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
		state.finish()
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
	value := rl.r.own(rl.r.dup(cell.value))
	classProto, err := rl.Proto(batchIteratorClass)
	if err != nil {
		return Undefined, err
	}
	for _, name := range []string{"next", "return"} {
		method, e := rl.Get(classProto, name)
		if e != nil {
			return Undefined, e
		}
		if e = rl.Define(value, name, method, Writable|Configurable); e != nil {
			return Undefined, e
		}
	}
	if err = rl.SetPrototype(value, rl.r.own(rl.r.dup(rl.intrinsics[IteratorHelperPrototype]))); err != nil {
		return Undefined, err
	}
	return value, nil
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
	if err := installBatchPrototype(rl); err != nil {
		return err
	}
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

func installBatchPrototype(rl *Realm) error {
	iteratorProto := rl.Intrinsic(IteratorPrototype)
	mapFn, err := rl.Get(iteratorProto, "map")
	if err != nil {
		return err
	}
	valuesFn := rl.Intrinsic(ArrayValues)
	array, err := rl.NewArray()
	if err != nil {
		return err
	}
	iterator, err := rl.Call(valuesFn, array)
	if err != nil {
		return err
	}
	identity, err := rl.NewFunction("identity", 1, func(c *Call) (Value, error) { return c.Arg(0), nil })
	if err != nil {
		return err
	}
	helper, err := rl.Call(mapFn, iterator, identity)
	if err != nil {
		return err
	}
	prototype, err := rl.Prototype(helper)
	if err != nil {
		return err
	}
	rl.intrinsics[IteratorHelperPrototype] = rl.hold(rl.r.raw(prototype))
	return nil
}
