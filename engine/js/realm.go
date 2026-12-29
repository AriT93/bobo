package js

import (
	q "modernc.org/libquickjs"
)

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
	ErrorPrototype          Intrinsic = "Error.prototype"
	IteratorPrototype       Intrinsic = "Iterator.prototype"
	IteratorHelperPrototype Intrinsic = "IteratorHelper.prototype"
	AsyncIteratorPrototype  Intrinsic = "AsyncIterator.prototype"
	ArrayValues             Intrinsic = "Array.prototype.values"
	ArrayKeys               Intrinsic = "Array.prototype.keys"
	ArrayEntries            Intrinsic = "Array.prototype.entries"
	ArrayForEach            Intrinsic = "Array.prototype.forEach"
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
		ErrorPrototype:         keep("Error", "prototype"),
		IteratorPrototype:      keep("Iterator", "prototype"),
		AsyncIteratorPrototype: rl.hold(at[q.TJSContext](ctx).Fasync_iterator_proto),
		ArrayValues:            keep("Array", "prototype", "values"),
		ArrayKeys:              keep("Array", "prototype", "keys"),
		ArrayEntries:           keep("Array", "prototype", "entries"),
		ArrayForEach:           keep("Array", "prototype", "forEach"),
	}
	rl.symbol = keep("Symbol")
	rl.then = keep("Promise", "prototype", "then")
	rl.view = keep("DataView")
	rl.viewBuffer = getter("buffer")
	rl.viewSize = [2]raw{getter("byteOffset"), getter("byteLength")}
	if err != nil {
		return err
	}
	k := q.XJS_NewCFunction2(r.tls, ctx, callback(doNothing), 0, 0, q.EJS_CFUNC_generic, 0)
	if k.Ftag == q.EJS_TAG_EXCEPTION {
		return r.exception()
	}
	rl.keeper = rl.hold(k)
	r.free(k)
	if err := installER(rl); err != nil {
		return err
	}
	if err := installFromAsync(rl); err != nil {
		return err
	}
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
