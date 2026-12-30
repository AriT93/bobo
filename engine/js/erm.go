package js

import (
	"errors"
)

type erRecord struct {
	fn, receiver, arg *Ref
	withArg           bool
	awaitOnly         bool
	awaitResult       bool
}

type erStack struct {
	async      bool
	state      uint8 // pending, disposing, disposed
	records    []erRecord
	promise    *Promise
	hasErr     bool
	err        *Ref
	needsAwait bool
}

var disposableStackClass = &Class{Name: "DisposableStack", Length: 0, New: func(*Call) (any, error) {
	return &erStack{}, nil
}}
var asyncDisposableStackClass = &Class{Name: "AsyncDisposableStack", Length: 0, New: func(*Call) (any, error) {
	return &erStack{async: true}, nil
}}
var suppressedErrorClass = &Class{Name: "SuppressedError", Length: 3, Base: ErrorPrototype, Callable: true}

func init() {
	for _, spec := range []struct {
		cl    *Class
		async bool
	}{{disposableStackClass, false}, {asyncDisposableStackClass, true}} {
		async := spec.async
		members := []*Member{
			{Name: "use", Length: 1, Hidden: true, Call: func(c *Call) (Value, error) { return erUse(c, async) }},
			{Name: "adopt", Length: 2, Hidden: true, Call: func(c *Call) (Value, error) { return erAdopt(c, async) }},
			{Name: "defer", Length: 1, Hidden: true, Call: func(c *Call) (Value, error) { return erDefer(c, async) }},
			{Name: "move", Length: 0, Hidden: true, Call: func(c *Call) (Value, error) { return erMove(c, async) }},
		}
		if async {
			members = append(members, &Member{Name: "disposeAsync", Length: 0, Hidden: true, Call: erDisposeAsync})
		} else {
			members = append(members, &Member{Name: "dispose", Length: 0, Hidden: true, Call: func(c *Call) (Value, error) { return erDispose(c, false) }})
		}
		spec.cl.Members = members
	}
	suppressedErrorClass.New = newSuppressedError
}

func stackFor(c *Call, async bool) (*erStack, error) {
	cl := disposableStackClass
	if async {
		cl = asyncDisposableStackClass
	}
	x, err := c.Receiver(cl)
	if err != nil {
		return nil, err
	}
	return x.(*erStack), nil
}

func erUse(c *Call, async bool) (Value, error) {
	s, err := stackFor(c, async)
	if err != nil {
		return Undefined, err
	}
	if s.state != 0 {
		return Undefined, &Error{ReferenceError, "DisposableStack is already disposed"}
	}
	v := c.Arg(0)
	if v.IsNullish() {
		if async {
			s.records = append(s.records, erRecord{awaitOnly: true})
			return v, nil
		}
		return v, nil
	}
	disposeName := "dispose"
	awaitResult := false
	if async {
		disposeName = "asyncDispose"
	}
	sym := erSymbol(c.Realm, disposeName)
	fn, err := c.Realm.Get(v, sym)
	if err != nil {
		return Undefined, err
	}
	if async && fn.IsNullish() {
		fn, err = c.Realm.Get(v, erSymbol(c.Realm, "dispose"))
	} else if async {
		awaitResult = true
	}
	if err != nil {
		return Undefined, err
	}
	if !c.Realm.Runtime().IsCallable(fn) {
		return Undefined, TypeErrorf("Resource is not disposable")
	}
	if err = addER(c, s, fn, v, Undefined, false, awaitResult); err != nil {
		return Undefined, err
	}
	return v, nil
}

func erAdopt(c *Call, async bool) (Value, error) {
	s, err := stackFor(c, async)
	if err != nil {
		return Undefined, err
	}
	fn := c.Arg(1)
	if !c.Realm.Runtime().IsCallable(fn) {
		return Undefined, TypeErrorf("onDispose must be callable")
	}
	if s.state != 0 {
		return Undefined, &Error{ReferenceError, "DisposableStack is already disposed"}
	}
	if err = addER(c, s, fn, Undefined, c.Arg(0), true, async); err != nil {
		return Undefined, err
	}
	return c.Arg(0), nil
}

func erDefer(c *Call, async bool) (Value, error) {
	s, err := stackFor(c, async)
	if err != nil {
		return Undefined, err
	}
	fn := c.Arg(0)
	if !c.Realm.Runtime().IsCallable(fn) {
		return Undefined, TypeErrorf("onDispose must be callable")
	}
	if s.state != 0 {
		return Undefined, &Error{ReferenceError, "DisposableStack is already disposed"}
	}
	return Undefined, addER(c, s, fn, Undefined, Undefined, false, async)
}

func addER(c *Call, s *erStack, fn, receiver, arg Value, withArg, awaitResult bool) error {
	var rec erRecord
	var err error
	for i, v := range []Value{fn, receiver, arg} {
		if i == 2 && !withArg {
			break
		}
		if recRef, e := c.Realm.Runtime().NewRef(s, v); e != nil {
			return e
		} else if i == 0 {
			rec.fn = recRef
		} else if i == 1 {
			rec.receiver = recRef
		} else {
			rec.arg = recRef
		}
	}
	rec.withArg = withArg
	rec.awaitResult = awaitResult
	s.records = append(s.records, rec)
	return err
}

func releaseER(rec erRecord) {
	if rec.fn != nil {
		rec.fn.Release()
	}
	if rec.receiver != nil {
		rec.receiver.Release()
	}
	if rec.arg != nil {
		rec.arg.Release()
	}
}

func refValue(ref *Ref) Value {
	if ref == nil {
		return Undefined
	}
	v, _ := ref.Value()
	return v
}

func erMove(c *Call, async bool) (Value, error) {
	s, err := stackFor(c, async)
	if err != nil {
		return Undefined, err
	}
	if s.state != 0 {
		return Undefined, &Error{ReferenceError, "DisposableStack is already disposed"}
	}
	name := "DisposableStack"
	if async {
		name = "AsyncDisposableStack"
	}
	ctor := c.Realm.Cached("erm:" + name)
	movedValue, err := c.Realm.Construct(ctor)
	if err != nil {
		return Undefined, err
	}
	movedAny, _ := c.Realm.Runtime().Unwrap(movedValue)
	moved := movedAny.(*erStack)
	for _, rec := range s.records {
		var next erRecord
		for i, old := range []*Ref{rec.fn, rec.receiver, rec.arg} {
			if old == nil {
				continue
			}
			v := refValue(old)
			ref, e := c.Realm.Runtime().NewRef(moved, v)
			if e != nil {
				return Undefined, e
			}
			if i == 0 {
				next.fn = ref
			} else if i == 1 {
				next.receiver = ref
			} else {
				next.arg = ref
			}
		}
		releaseER(rec)
		next.withArg = rec.withArg
		next.awaitOnly = rec.awaitOnly
		next.awaitResult = rec.awaitResult
		moved.records = append(moved.records, next)
	}
	s.records = nil
	s.state = 2
	return movedValue, nil
}

func erDispose(c *Call, _ bool) (Value, error) {
	s, err := stackFor(c, false)
	if err != nil {
		return Undefined, err
	}
	if s.state != 0 {
		return Undefined, nil
	}
	s.state = 1
	for len(s.records) > 0 {
		rec := s.records[len(s.records)-1]
		s.records = s.records[:len(s.records)-1]
		args := []Value{}
		if rec.withArg {
			args = append(args, refValue(rec.arg))
		}
		callErr := c.Realm.Runtime().Scope(func() error {
			_, err := c.Realm.Call(refValue(rec.fn), refValue(rec.receiver), args...)
			if err != nil {
				erAccumulate(c.Realm, s, err)
			}
			return nil
		})
		releaseER(rec)
		if callErr != nil {
			erAccumulate(c.Realm, s, callErr)
		}
	}
	s.state = 2
	if s.hasErr {
		return Undefined, c.Realm.NewException(refValue(s.err))
	}
	return Undefined, nil
}

func erDisposeAsync(c *Call) (Value, error) {
	s, err := stackFor(c, true)
	if err != nil {
		p, e := c.Realm.NewPromise()
		if e != nil {
			return Undefined, e
		}
		if e = p.Reject(err); e != nil {
			return Undefined, e
		}
		return p.Value(), nil
	}
	if s.state != 0 {
		p, e := c.Realm.NewPromise()
		if e != nil {
			return Undefined, e
		}
		if e = p.Resolve(Undefined); e != nil {
			return Undefined, e
		}
		return p.Value(), nil
	}
	s.state = 2
	s.promise, err = c.Realm.NewPromiseFor(s)
	if err != nil {
		return Undefined, err
	}
	asyncERStep(c.Realm, s)
	return s.promise.Value(), nil
}

func asyncERStep(rl *Realm, s *erStack) {
	for {
		for len(s.records) > 0 {
			rec := s.records[len(s.records)-1]
			if rec.fn != nil || rec.receiver != nil || rec.arg != nil || rec.withArg {
				break
			}
			s.records = s.records[:len(s.records)-1]
			s.needsAwait = true
		}
		if s.needsAwait {
			s.needsAwait = false
			promise, err := rl.Call(rl.Cached("erm:Promise.resolve"), rl.Cached("erm:Promise"), Undefined)
			if err != nil {
				erAccumulate(rl, s, err)
				continue
			}
			if err = rl.Then(promise, func(*Call) (Value, error) { asyncERStep(rl, s); return Undefined, nil }, nil); err != nil {
				erAccumulate(rl, s, err)
				continue
			}
			return
		}
		if len(s.records) == 0 {
			if s.hasErr {
				_ = s.promise.Reject(rl.NewException(refValue(s.err)))
			} else {
				_ = s.promise.Resolve(Undefined)
			}
			return
		}
		rec := s.records[len(s.records)-1]
		s.records = s.records[:len(s.records)-1]
		args := []Value{}
		if rec.withArg {
			args = append(args, refValue(rec.arg))
		}
		result, err := rl.Call(refValue(rec.fn), refValue(rec.receiver), args...)
		releaseER(rec)
		if err != nil {
			erAccumulate(rl, s, err)
			continue
		}
		if !rec.awaitResult {
			result = Undefined
		}
		promise, err := rl.Call(rl.Cached("erm:Promise.resolve"), rl.Cached("erm:Promise"), result)
		if err != nil {
			erAccumulate(rl, s, err)
			continue
		}
		if err = rl.Then(promise, func(*Call) (Value, error) { asyncERStep(rl, s); return Undefined, nil }, func(c *Call) (Value, error) {
			erAccumulateValue(rl, s, c.Arg(0))
			asyncERStep(rl, s)
			return Undefined, nil
		}); err != nil {
			erAccumulate(rl, s, err)
			continue
		}
		return
	}
}

func erAccumulate(rl *Realm, s *erStack, err error) {
	var ex *Exception
	if errors.As(err, &ex) {
		erAccumulateValue(rl, s, ex.Value)
		return
	}
	v, e := rl.NewError(err)
	if e != nil {
		v = Undefined
	}
	erAccumulateValue(rl, s, v)
}

func erAccumulateValue(rl *Realm, s *erStack, v Value) {
	if !s.hasErr {
		s.err, _ = rl.Runtime().NewRef(s, v)
		s.hasErr = true
		return
	}
	next, err := makeSuppressed(rl, v, refValue(s.err))
	if err == nil {
		ref, refErr := rl.Runtime().NewRef(s, next)
		if refErr == nil {
			if s.err != nil && s.err != ref {
				s.err.Release()
			}
			s.err = ref
		} else {
			next = v
			ref, _ = rl.Runtime().NewRef(s, next)
			s.err = ref
		}
	} else {
		ref, _ := rl.Runtime().NewRef(s, v)
		if s.err != nil {
			s.err.Release()
		}
		s.err = ref
	}
}

func makeSuppressed(rl *Realm, errorValue, suppressedValue Value) (Value, error) {
	ctor := rl.Cached("erm:SuppressedError")
	var err error
	message, err := rl.NewString("An error was suppressed during disposal")
	if err != nil {
		return Undefined, err
	}
	e, err := rl.Construct(ctor, errorValue, suppressedValue, message)
	return e, err
}

func newSuppressedError(c *Call) (any, error) {
	returnValue := func() (Value, error) {
		base := c.Realm.Cached("erm:Error")
		e, err := c.Realm.Construct(base)
		if err != nil {
			return Undefined, err
		}
		p, err := c.Realm.Get(c.NewTarget(), "prototype")
		if err != nil {
			return Undefined, err
		}
		if !p.IsObject() {
			p, err = c.Realm.Proto(suppressedErrorClass)
		}
		if err == nil {
			err = c.Realm.SetPrototype(e, p)
		}
		if err == nil && c.Len() > 2 && !c.Arg(2).IsUndefined() {
			message, e2 := c.Realm.ToString(c.Arg(2))
			if e2 != nil {
				return Undefined, e2
			}
			var messageValue Value
			messageValue, e2 = c.Realm.NewString(message)
			if e2 != nil {
				return Undefined, e2
			}
			err = c.Realm.Define(e, "message", messageValue, Configurable|Writable)
		}
		if err == nil {
			err = c.Realm.Define(e, "error", c.Arg(0), Configurable|Writable)
		}
		if err == nil {
			err = c.Realm.Define(e, "suppressed", c.Arg(1), Configurable|Writable)
		}
		return e, err
	}
	v, err := returnValue()
	return v, err
}

func erSymbol(rl *Realm, name string) Value {
	return rl.Cached("erm:Symbol." + name)
}

func installER(rl *Realm) error {
	if err := rl.Install(disposableStackClass); err != nil {
		return err
	}
	if err := rl.Install(asyncDisposableStackClass); err != nil {
		return err
	}
	if err := rl.Install(suppressedErrorClass); err != nil {
		return err
	}
	suppressedCtor, err := rl.Get(rl.Global(), "SuppressedError")
	if err != nil {
		return err
	}
	errorCtor, err := rl.Get(rl.Global(), "Error")
	if err != nil {
		return err
	}
	if err = rl.SetPrototype(suppressedCtor, errorCtor); err != nil {
		return err
	}
	symbolObject, err := rl.Get(rl.Global(), "Symbol")
	if err != nil {
		return err
	}
	for _, name := range []string{"DisposableStack", "AsyncDisposableStack", "SuppressedError", "Error", "Promise"} {
		v, e := rl.Get(rl.Global(), name)
		if e != nil {
			return e
		}
		rl.SetCached("erm:"+name, v)
	}
	resolve, err := rl.Get(rl.Cached("erm:Promise"), "resolve")
	if err != nil {
		return err
	}
	rl.SetCached("erm:Promise.resolve", resolve)
	// Well-known symbols are initialized eagerly and exposed as immutable static values.
	for _, name := range []string{"dispose", "asyncDispose"} {
		key := "Symbol." + name
		var symbol Value
		if raw, ok := rl.r.wellKnown[key]; ok {
			symbol = rl.r.own(rl.r.dup(raw))
		} else {
			symbol, err = rl.NewSymbol(key)
			if err != nil {
				return err
			}
			rl.r.wellKnown[key] = rl.r.dup(rl.r.raw(symbol))
		}
		rl.SetCached("erm:Symbol."+name, symbol)
		if err = rl.Define(symbolObject, name, symbol, 0); err != nil {
			return err
		}
	}
	p, err := rl.Proto(suppressedErrorClass)
	if err != nil {
		return err
	}
	name, err := rl.NewString("SuppressedError")
	if err != nil {
		return err
	}
	if err = rl.Define(p, "name", name, Configurable|Writable); err != nil {
		return err
	}
	empty, err := rl.NewString("")
	if err != nil {
		return err
	}
	if err = rl.Define(p, "message", empty, Configurable|Writable); err != nil {
		return err
	}
	iteratorProto := rl.Intrinsic(IteratorPrototype)
	syncDispose, err := rl.NewFunction("[Symbol.dispose]", 0, iteratorDispose)
	if err != nil {
		return err
	}
	if err = rl.Define(iteratorProto, erSymbol(rl, "dispose"), syncDispose, Configurable|Writable); err != nil {
		return err
	}
	if err = installIteratorMethods(rl); err != nil {
		return err
	}
	asyncProto := rl.Intrinsic(AsyncIteratorPrototype)
	asyncDispose, err := rl.NewFunction("[Symbol.asyncDispose]", 0, asyncIteratorDispose)
	if err != nil {
		return err
	}
	if err = rl.Define(asyncProto, erSymbol(rl, "asyncDispose"), asyncDispose, Configurable|Writable); err != nil {
		return err
	}
	ds, err := rl.Proto(disposableStackClass)
	if err != nil {
		return err
	}
	ads, err := rl.Proto(asyncDisposableStackClass)
	if err != nil {
		return err
	}
	for _, item := range []struct {
		proto Value
		async bool
	}{{ds, false}, {ads, true}} {
		async := item.async
		get, e := rl.NewFunction("get disposed", 0, func(c *Call) (Value, error) {
			s, e := stackFor(c, async)
			if e != nil {
				return Undefined, e
			}
			return Bool(s.state != 0), nil
		})
		if e != nil {
			return e
		}
		if e = rl.DefineAccessor(item.proto, "disposed", get, Undefined, Configurable); e != nil {
			return e
		}
	}
	return installERSymbols(rl)
}

func iteratorDispose(c *Call) (Value, error) {
	ret, err := c.Realm.Get(c.This(), "return")
	if err != nil {
		return Undefined, err
	}
	if ret.IsNullish() {
		return Undefined, nil
	}
	if !c.Realm.Runtime().IsCallable(ret) {
		return Undefined, TypeErrorf("iterator.return must be callable")
	}
	_, err = c.Realm.Call(ret, c.This())
	if err != nil {
		return Undefined, err
	}
	return Undefined, nil
}

func asyncIteratorDispose(c *Call) (Value, error) {
	p, err := c.Realm.NewPromise()
	if err != nil {
		return Undefined, err
	}
	ret, err := c.Realm.Get(c.This(), "return")
	if err != nil {
		_ = p.Reject(err)
		return p.Value(), nil
	}
	if ret.IsNullish() {
		_ = p.Resolve(Undefined)
		return p.Value(), nil
	}
	if !c.Realm.Runtime().IsCallable(ret) {
		_ = p.Reject(TypeErrorf("iterator.return must be callable"))
		return p.Value(), nil
	}
	v, err := c.Realm.Call(ret, c.This())
	if err != nil {
		_ = p.Reject(err)
		return p.Value(), nil
	}
	resolved, err := c.Realm.Call(c.Realm.Cached("erm:Promise.resolve"), c.Realm.Cached("erm:Promise"), v)
	if err != nil {
		_ = p.Reject(err)
		return p.Value(), nil
	}
	err = c.Realm.Then(resolved, func(*Call) (Value, error) {
		_ = p.Resolve(Undefined)
		return Undefined, nil
	}, func(call *Call) (Value, error) {
		_ = p.Reject(c.Realm.NewException(call.Arg(0)))
		return Undefined, nil
	})
	if err != nil {
		_ = p.Reject(err)
		return p.Value(), nil
	}
	return p.Value(), nil
}

func installERSymbols(rl *Realm) error {
	ds, err := rl.Proto(disposableStackClass)
	if err != nil {
		return err
	}
	ads, err := rl.Proto(asyncDisposableStackClass)
	if err != nil {
		return err
	}
	for _, spec := range []struct {
		proto  Value
		name   string
		method string
	}{
		{ds, "dispose", "dispose"}, {ads, "asyncDispose", "disposeAsync"},
	} {
		symbol := erSymbol(rl, spec.name)
		fn, e := rl.Get(spec.proto, spec.method)
		if e != nil {
			return e
		}
		if e = rl.Define(spec.proto, symbol, fn, Configurable|Writable); e != nil {
			return e
		}
	}
	return nil
}
