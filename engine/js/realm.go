package js

import (
	_ "embed"
	"fmt"
	q "modernc.org/libquickjs"
)

//go:embed disposable.js
var disposableSource string

// PageFeatureSource returns the realm features used by pages and workers, for
// conformance adapters that need to exercise the browser-facing surface.
func PageFeatureSource() string { return disposableSource }

// Realm is a global environment: a global object with its own set of built-in
// objects. A page has one, and one more for each frame.
type Realm struct {
	r    *Runtime
	ctx  uintptr
	dead bool

	// Exposure is the name of the global that Exposed refers to, such as
	// "Window". Set it before the first class is used.
	Exposure string
	// Secure tells that the realm is a secure context. Set it as early.
	Secure bool
	// Data is for the host.
	Data any

	anchor   *cell // reports the values below, alive as long as the context
	released bool
	held     bool // the running Do holds the context
	scanning bool // CompileModule runs
	noEval   bool
	evalFunc uintptr // the engine's, while noEval

	classes map[*Class]*classInfo
	funcs   map[funcKey]raw

	// Originals, borrowed from the anchor. Host code uses these and never the
	// globals, which a script can replace.
	keeper     raw // a function of the realm, so it keeps the context alive
	global     raw
	intrinsics map[Intrinsic]raw
	symbol     raw
	then       raw
	view       raw // DataView
	viewBuffer raw
	viewSize   [2]raw // byteOffset, byteLength
}

const realmReserve = 4 << 20 // more than a new context needs

// Intrinsic names a built-in object of a realm.
type Intrinsic string

// The built-in objects that Realm.Intrinsic gives, whatever a script did to the
// globals.
const (
	ErrorPrototype    Intrinsic = "Error.prototype"
	IteratorPrototype Intrinsic = "Iterator.prototype"
	ArrayValues       Intrinsic = "Array.prototype.values"
	ArrayKeys         Intrinsic = "Array.prototype.keys"
	ArrayEntries      Intrinsic = "Array.prototype.entries"
	ArrayForEach      Intrinsic = "Array.prototype.forEach"
)

// Intrinsic returns a built-in object.
func (rl *Realm) Intrinsic(i Intrinsic) Value {
	rl.use()
	return rl.r.own(rl.r.dup(rl.intrinsics[i]))
}

// NewRealm makes a realm. It lives until Release and until nothing in the
// heap uses it.
func (r *Runtime) NewRealm() (*Realm, error) {
	r.check()
	// The engine leaves a freed context in its lists if memory runs out while
	// it makes one. So lift the limit, and give up if that is not enough.
	r.heap.limit += realmReserve
	ctx := q.XJS_NewContext(r.tls, r.rt)
	r.heap.limit -= realmReserve
	if ctx == 0 {
		r.broken = true
		return nil, ErrBroken
	}
	rl := &Realm{r: r, ctx: ctx, classes: map[*Class]*classInfo{}, funcs: map[funcKey]raw{}}
	if err := rl.setup(); err != nil {
		// Without its anchor the realm holds nothing of ours.
		delete(r.realms, ctx)
		r.released = append(r.released, ctx)
		rl.dead = true
		return nil, err
	}
	return rl, nil
}

func (rl *Realm) setup() error {
	r, ctx := rl.r, rl.ctx
	rl.global = at[q.TJSContext](ctx).Fglobal_obj
	a := q.XJS_NewObjectProtoClass(r.tls, ctx, rawNull, classIDs.plain)
	if a.Ftag == q.EJS_TAG_EXCEPTION {
		return r.exception()
	}
	c := r.newCell(anchorCell)
	c.realm = rl
	r.attach(c, a)
	rl.anchor = c
	q.XJS_SetClassProto(r.tls, ctx, classIDs.plain, a) // the context owns it
	r.realms[ctx] = rl

	var err error
	// keep reads a path of original objects and holds the result.
	keep := func(path ...string) raw {
		if err != nil {
			return rawUndefined
		}
		v := r.own(r.dup(rl.global))
		for _, name := range path {
			if v, err = rl.Get(v, name); err != nil {
				return rawUndefined
			}
		}
		return rl.hold(r.raw(v))
	}
	getter := func(name string) raw {
		proto := keep("DataView", "prototype")
		if err != nil {
			return rawUndefined
		}
		var p Property
		if p, _, err = rl.GetOwn(r.own(r.dup(proto)), name); err != nil {
			return rawUndefined
		}
		return rl.hold(r.raw(p.Get))
	}
	rl.intrinsics = map[Intrinsic]raw{
		ErrorPrototype:    keep("Error", "prototype"),
		IteratorPrototype: keep("Iterator", "prototype"),
		ArrayValues:       keep("Array", "prototype", "values"),
		ArrayKeys:         keep("Array", "prototype", "keys"),
		ArrayEntries:      keep("Array", "prototype", "entries"),
		ArrayForEach:      keep("Array", "prototype", "forEach"),
	}
	rl.symbol = keep("Symbol")
	rl.then = keep("Promise", "prototype", "then")
	rl.view = keep("DataView")
	rl.viewBuffer = getter("buffer")
	rl.viewSize = [2]raw{getter("byteOffset"), getter("byteLength")}
	if err != nil {
		return err
	}
	// Symbol.dispose is a tiny, realm-wide primitive that page code may rely
	// on before it touches either stack constructor. Create it eagerly; the
	// constructors and prototype methods remain lazy below.
	symbol := r.own(r.dup(rl.symbol))
	symbolDispose, err := rl.Get(symbol, "dispose")
	if err != nil {
		return err
	}
	if symbolDispose.Kind() == KindUndefined {
		symbolDispose, err = rl.NewSymbol("dispose")
		if err != nil {
			return err
		}
		if err = rl.Define(symbol, "dispose", symbolDispose, 0); err != nil {
			return err
		}
	}
	loaded := false
	array, err := rl.Get(rl.Global(), "Array")
	if err != nil {
		return err
	}
	for _, prop := range []struct {
		name string
	}{{"DisposableStack"}, {"AsyncDisposableStack"}, {"SuppressedError"}, {"fromAsync"}} {
		prop := prop
		get, e := rl.NewFunction("get "+prop.name, 0, func(*Call) (Value, error) {
			if !loaded {
				if _, e := rl.Eval("bobo:disposable", disposableSource); e != nil {
					return Undefined, e
				}
				makeBuiltin, e := rl.Get(rl.Global(), "__boboMakeBuiltin")
				if e != nil {
					return Undefined, e
				}
				rl.SetCached("realm.disposable.makeBuiltin", makeBuiltin)
				if _, e = rl.Delete(rl.Global(), "__boboMakeBuiltin"); e != nil {
					return Undefined, e
				}
				symbolObject, e := rl.Get(rl.Global(), "Symbol")
				if e != nil {
					return Undefined, e
				}
				disposeSymbol, e := rl.Get(symbolObject, "dispose")
				if e != nil {
					return Undefined, e
				}
				asyncDisposeSymbol, e := rl.Get(symbolObject, "asyncDispose")
				if e != nil {
					return Undefined, e
				}
				for _, spec := range []struct {
					constructor string
					methods     []struct {
						name   string
						length int
						alias  Value
					}
				}{{"DisposableStack", []struct {
					name   string
					length int
					alias  Value
				}{{"use", 1, Undefined}, {"adopt", 2, Undefined}, {"defer", 1, Undefined}, {"dispose", 0, disposeSymbol}, {"move", 0, Undefined}}}, {"AsyncDisposableStack", []struct {
					name   string
					length int
					alias  Value
				}{{"use", 1, Undefined}, {"adopt", 2, Undefined}, {"defer", 1, Undefined}, {"disposeAsync", 0, asyncDisposeSymbol}, {"move", 0, Undefined}}}} {
					constructor, err := rl.Get(rl.Global(), spec.constructor)
					if err != nil {
						return Undefined, err
					}
					proto, err := rl.Get(constructor, "prototype")
					if err != nil {
						return Undefined, err
					}
					for _, method := range spec.methods {
						original, err := rl.Get(proto, method.name)
						if err != nil {
							return Undefined, err
						}
						cache := "realm.disposable.method." + spec.constructor + "." + method.name
						rl.SetCached(cache, original)
						fn, err := rl.NewFunction(method.name, method.length, func(c *Call) (Value, error) {
							args := make([]Value, c.Len())
							for i := range args {
								args[i] = c.Arg(i)
							}
							return rl.Call(rl.Cached(cache), c.This(), args...)
						})
						if err != nil {
							return Undefined, err
						}
						nameValue, err := rl.NewString(method.name)
						if err != nil {
							return Undefined, err
						}
						builtin, err := rl.Call(rl.Cached("realm.disposable.makeBuiltin"), Undefined, fn, nameValue, Number(float64(method.length)))
						if err != nil {
							return Undefined, err
						}
						if err = rl.Define(proto, method.name, builtin, Configurable|Writable); err != nil {
							return Undefined, err
						}
						if method.alias.Kind() != KindUndefined {
							if err = rl.Define(proto, method.alias, builtin, Configurable|Writable); err != nil {
								return Undefined, err
							}
						}
					}
				}
				arrayObject, e := rl.Get(rl.Global(), "Array")
				if e != nil {
					return Undefined, e
				}
				impl, e := rl.Get(arrayObject, "fromAsync")
				if e != nil {
					return Undefined, e
				}
				rl.SetCached("realm.fromAsync.impl", impl)
				fn, e := rl.NewFunction("fromAsync", 1, func(c *Call) (Value, error) {
					args := make([]Value, c.Len())
					for i := range args {
						args[i] = c.Arg(i)
					}
					return rl.Call(rl.Cached("realm.fromAsync.impl"), c.This(), args...)
				})
				if e != nil {
					return Undefined, e
				}
				nameValue, e := rl.NewString("fromAsync")
				if e != nil {
					return Undefined, e
				}
				builtin, e := rl.Call(rl.Cached("realm.disposable.makeBuiltin"), Undefined, fn, nameValue, Number(1))
				if e != nil {
					return Undefined, e
				}
				if e = rl.Define(arrayObject, "fromAsync", builtin, Configurable|Writable); e != nil {
					return Undefined, e
				}
				loaded = true
			}
			target := rl.Global()
			if prop.name == "fromAsync" {
				var err error
				target, err = rl.Get(target, "Array")
				if err != nil {
					return Undefined, err
				}
			}
			return rl.Get(target, prop.name)
		})
		if e != nil {
			return e
		}
		target := rl.Global()
		if prop.name == "fromAsync" {
			target = array
		}
		if e = rl.DefineAccessor(target, prop.name, get, Undefined, Configurable); e != nil {
			return e
		}
	}
	object, err := rl.Get(rl.Global(), "Object")
	if err != nil {
		return err
	}
	reflect, err := rl.Get(rl.Global(), "Reflect")
	if err != nil {
		return err
	}
	for _, x := range []struct {
		obj    Value
		name   string
		length int
		keys   []string
	}{
		{object, "getOwnPropertyDescriptor", 2, []string{"DisposableStack", "AsyncDisposableStack", "SuppressedError", "fromAsync"}},
		{reflect, "getOwnPropertyDescriptor", 2, []string{"DisposableStack", "AsyncDisposableStack", "SuppressedError", "fromAsync"}},
		{object, "getOwnPropertyDescriptors", 1, []string{"DisposableStack", "AsyncDisposableStack", "SuppressedError", "fromAsync"}},
	} {
		original, e := rl.Get(x.obj, x.name)
		if e != nil {
			return e
		}
		cache := "realm.disposable." + x.name + fmt.Sprint(len(x.keys))
		rl.SetCached(cache, original)
		rl.SetCached(cache+".object", x.obj)
		fn, e := rl.NewFunction(x.name, x.length, func(c *Call) (Value, error) {
			target := c.Arg(0)
			globalTarget := r.Same(target, rl.Global())
			arrayTarget := false
			if !globalTarget {
				arrayObject, e := rl.Get(rl.Global(), "Array")
				if e != nil {
					return Undefined, e
				}
				arrayTarget = r.Same(target, arrayObject)
			}
			for _, key := range x.keys {
				if (globalTarget && key != "fromAsync") || (arrayTarget && key == "fromAsync") {
					load := x.name == "getOwnPropertyDescriptors"
					if !load && c.Len() > 1 && c.Arg(1).Kind() == KindString {
						name, err := rl.ToString(c.Arg(1))
						if err != nil {
							return Undefined, err
						}
						load = name == key
					}
					if load {
						if _, err := rl.Get(target, key); err != nil {
							return Undefined, err
						}
					}
				}
			}
			args := make([]Value, c.Len())
			for i := range args {
				args[i] = c.Arg(i)
			}
			return rl.Call(rl.Cached(cache), rl.Cached(cache+".object"), args...)
		})
		if e != nil {
			return e
		}
		if e = rl.Define(x.obj, x.name, fn, Configurable|Writable); e != nil {
			return e
		}
	}
	k := q.XJS_NewCFunction2(r.tls, ctx, callback(doNothing), 0, 0, q.EJS_CFUNC_generic, 0)
	if k.Ftag == q.EJS_TAG_EXCEPTION {
		return r.exception()
	}
	rl.keeper = rl.hold(k)
	r.free(k)
	c.handle = rl.keeper
	return rl.guardTransfer()
}

// hold makes the realm own a reference to v.
func (rl *Realm) hold(v raw) raw {
	rl.anchor.held = append(rl.anchor.held, rl.r.dup(v))
	return v
}

// use checks that the realm can be used and returns its context.
func (rl *Realm) use() uintptr {
	r := rl.r
	r.check()
	if rl.dead {
		panic(usageError("use of a dead realm"))
	}
	if rl.released && !rl.held {
		// Scripts may drop the last use of the realm at any time.
		rl.held = true
		r.released = append(r.released, q.XJS_DupContext(r.tls, rl.ctx))
	}
	return rl.ctx
}

// gone is called when the context dies.
func (rl *Realm) gone() {
	rl.dead = true
	delete(rl.r.realms, rl.ctx)
	delete(rl.r.globals, address(rl.global))
	clear(rl.classes)
	clear(rl.funcs)
}

// Alive tells whether the realm can still be used.
func (rl *Realm) Alive() bool { return !rl.dead }

// Runtime returns the runtime of the realm.
func (rl *Realm) Runtime() *Runtime { return rl.r }

// Release gives up the host's hold on the realm, as when a frame goes away.
// The realm stays usable while objects or functions of it are in use.
func (rl *Realm) Release() {
	rl.use()
	if !rl.released {
		rl.released, rl.held = true, true
		rl.r.released = append(rl.r.released, rl.ctx)
	}
}

// Global returns the global object.
func (rl *Realm) Global() Value {
	rl.use()
	return rl.r.own(rl.r.dup(rl.global))
}

// SetGlobal makes the global object the wrapper of obj, such as a window. Its
// class is made the prototype. Members of classes marked Global are defined on
// the global object itself.
func (rl *Realm) SetGlobal(class *Class, obj any) error {
	r, ctx := rl.r, rl.use()
	if !validObject(obj) || rl.anchor.obj != nil || r.wrappers[obj] != nil {
		return usageError("SetGlobal needs a new object and a new realm")
	}
	info, err := rl.classInfo(class)
	if err != nil {
		return err
	}
	if q.XJS_SetPrototype(r.tls, ctx, rl.global, info.proto) < 0 {
		return rl.exception()
	}
	for _, m := range info.own {
		if err := rl.defineMember(ctx, rl.global, m); err != nil {
			return err
		}
	}
	rl.anchor.class, rl.anchor.obj = class, obj
	rl.anchor.value = rl.global
	r.globals[address(rl.global)] = rl.anchor
	r.wrappers[obj] = rl.anchor
	return nil
}

// Eval runs a classic script and returns its completion value. Promise jobs
// wait for Runtime.Checkpoint.
func (rl *Realm) Eval(name, source string) (Value, error) {
	if !rl.noEval {
		return rl.result(rl.compile(name, source, q.MJS_EVAL_TYPE_GLOBAL))
	}
	_, v, err := rl.EvalClassic(name, source)
	return v, err
}

// EvalClassic distinguishes a parse failure from an exception while running.
func (rl *Realm) EvalClassic(name, source string) (parsed bool, value Value, err error) {
	f := rl.compile(name, source, q.MJS_EVAL_TYPE_GLOBAL|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	if f.Ftag == q.EJS_TAG_EXCEPTION {
		return false, Value{}, rl.exception()
	}
	v, err := rl.result(q.XJS_EvalFunction(rl.r.tls, rl.ctx, f))
	return true, v, err // takes f
}

// ForbidEval makes eval() and new Function() throw, for a content security
// policy. Eval still works.
func (rl *Realm) ForbidEval() {
	if !rl.noEval {
		rl.noEval = true
		c := at[q.TJSContext](rl.ctx)
		rl.evalFunc, c.Feval_internal = c.Feval_internal, 0
	}
}

func (rl *Realm) compile(name, source string, flags int32) raw {
	r, ctx := rl.r, rl.use()
	src := r.cstring(source)
	defer r.cfree(src)
	file := r.cstring(name)
	defer r.cfree(file)
	if rl.noEval {
		c := at[q.TJSContext](ctx)
		c.Feval_internal = rl.evalFunc
		defer func() { c.Feval_internal = 0 }()
	}
	return q.XJS_EvalThis(r.tls, ctx, rl.anchor.face(), src, q.Tsize_t(len(source)), file, flags)
}
