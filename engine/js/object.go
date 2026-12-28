package js

import (
	"fmt"
	"unsafe"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// Symbol is a well-known symbol, usable as a property key.
type Symbol uint32

// The well-known symbols.
const (
	SymbolIterator      Symbol = q.EJS_ATOM_Symbol_iterator
	SymbolAsyncIterator Symbol = q.EJS_ATOM_Symbol_asyncIterator
	SymbolToStringTag   Symbol = q.EJS_ATOM_Symbol_toStringTag
	SymbolUnscopables   Symbol = q.EJS_ATOM_Symbol_unscopables
)

// key returns an owned atom for a property key: a string, int, uint32, Symbol
// or a Value.
func (rl *Realm) key(ctx uintptr, key any) (q.TJSAtom, error) {
	r := rl.r
	var a q.TJSAtom
	switch k := key.(type) {
	case string:
		a = r.atom(ctx, k)
	case int:
		a = q.XJS_NewAtomUInt32(r.tls, ctx, uint32(k))
	case uint32:
		a = q.XJS_NewAtomUInt32(r.tls, ctx, k)
	case Symbol:
		a = q.XJS_DupAtom(r.tls, ctx, q.TJSAtom(k))
	case Value:
		a = q.XJS_ValueToAtom(r.tls, ctx, r.raw(k))
	default:
		panic(usageError(fmt.Sprintf("%T is not a property key", key)))
	}
	if a == 0 {
		return 0, rl.exception()
	}
	return a, nil
}

func (rl *Realm) withKey(key any, f func(ctx uintptr, a q.TJSAtom) int32) (bool, error) {
	ctx := rl.use()
	a, err := rl.key(ctx, key)
	if err != nil {
		return false, err
	}
	defer q.XJS_FreeAtom(rl.r.tls, ctx, a)
	n := f(ctx, a)
	if n < 0 {
		return false, rl.exception()
	}
	return n > 0, nil
}

// Get reads a property. In this and the other methods a key is a string, an
// int, a uint32, a Symbol or a Value.
func (rl *Realm) Get(obj Value, key any) (v Value, err error) {
	x := rl.r.raw(obj)
	_, err = rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		res := q.XJS_GetPropertyInternal(rl.r.tls, ctx, x, a, x, 0)
		if res.Ftag == q.EJS_TAG_EXCEPTION {
			return -1
		}
		v = rl.r.own(res)
		return 0
	})
	return v, err
}

// Set writes a property as a strict mode assignment does.
func (rl *Realm) Set(obj Value, key any, v Value) error {
	_, err := rl.set(obj, key, v, q.MJS_PROP_THROW)
	return err
}

// Put writes a property as a sloppy mode assignment does. It is false if the
// property is read-only.
func (rl *Realm) Put(obj Value, key any, v Value) (bool, error) { return rl.set(obj, key, v, 0) }

func (rl *Realm) set(obj Value, key any, v Value, flags int32) (bool, error) {
	r, x, y := rl.r, rl.r.raw(obj), rl.r.raw(v)
	return rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		return q.XJS_SetPropertyInternal(r.tls, ctx, x, a, r.dup(y), x, flags)
	})
}

// Has tells whether obj has the property, itself or by inheritance.
func (rl *Realm) Has(obj Value, key any) (bool, error) {
	x := rl.r.raw(obj)
	return rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		return q.XJS_HasProperty(rl.r.tls, ctx, x, a)
	})
}

// Delete removes a property. It is false if the property cannot be removed.
func (rl *Realm) Delete(obj Value, key any) (bool, error) {
	x := rl.r.raw(obj)
	return rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		return q.XJS_DeleteProperty(rl.r.tls, ctx, x, a, 0)
	})
}

// Flags are the attributes of a property.
type Flags uint8

// The attributes. Zero is a hidden constant.
const (
	Configurable Flags = q.MJS_PROP_CONFIGURABLE
	Writable     Flags = q.MJS_PROP_WRITABLE
	Enumerable   Flags = q.MJS_PROP_ENUMERABLE
	AllFlags     Flags = q.MJS_PROP_C_W_E
)

// Define defines a data property, without running setters.
func (rl *Realm) Define(obj Value, key any, v Value, flags Flags) error {
	r, x, y := rl.r, rl.r.raw(obj), rl.r.raw(v)
	_, err := rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		return q.XJS_DefinePropertyValue(r.tls, ctx, x, a, r.dup(y), int32(flags)|q.MJS_PROP_THROW)
	})
	return err
}

// define is Define for a string key. It takes v.
func (r *Runtime) define(ctx uintptr, obj raw, name string, v raw, flags int32) bool {
	a := r.atom(ctx, name)
	defer q.XJS_FreeAtom(r.tls, ctx, a)
	return q.XJS_DefinePropertyValue(r.tls, ctx, obj, a, v, flags) >= 0
}

// DefineAccessor defines a property with a getter and a setter. Either may be
// undefined.
func (rl *Realm) DefineAccessor(obj Value, key any, get, set Value, flags Flags) error {
	r, x, g, s := rl.r, rl.r.raw(obj), rl.r.raw(get), rl.r.raw(set)
	_, err := rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		return q.XJS_DefinePropertyGetSet(r.tls, ctx, x, a, r.dup(g), r.dup(s), int32(flags)|q.MJS_PROP_THROW)
	})
	return err
}

// Property is an own property.
type Property struct {
	Value    Value
	Get, Set Value // functions, for an accessor
	Flags    Flags
}

// GetOwn reads an own property without running its getter.
func (rl *Realm) GetOwn(obj Value, key any) (p Property, ok bool, err error) {
	r, x := rl.r, rl.r.raw(obj)
	const size = int(unsafe.Sizeof(q.TJSPropertyDescriptor{}))
	d := r.tls.Alloc(size)
	defer r.tls.Free(size)
	ok, err = rl.withKey(key, func(ctx uintptr, a q.TJSAtom) int32 {
		return q.XJS_GetOwnProperty(r.tls, ctx, d, x, a)
	})
	if ok {
		d := *at[q.TJSPropertyDescriptor](d)
		p = Property{r.own(d.Fvalue), r.own(d.Fgetter), r.own(d.Fsetter), Flags(d.Fflags) & AllFlags}
	}
	return p, ok, err
}

// OwnKeys lists the own string keys, or the symbols too. With enumerable, it
// leaves out hidden ones.
func (rl *Realm) OwnKeys(obj Value, symbols, enumerable bool) ([]Value, error) {
	r, ctx, x := rl.r, rl.use(), rl.r.raw(obj)
	flags := int32(q.MJS_GPN_STRING_MASK)
	if symbols {
		flags |= q.MJS_GPN_SYMBOL_MASK
	}
	if enumerable {
		flags |= q.MJS_GPN_ENUM_ONLY
	}
	p := r.tls.Alloc(16)
	defer r.tls.Free(16)
	if q.XJS_GetOwnPropertyNames(r.tls, ctx, p, p+8, x, flags) < 0 {
		return nil, rl.exception()
	}
	tab, n := *at[uintptr](p), *at[uint32](p + 8)
	defer q.XJS_FreePropertyEnum(r.tls, ctx, tab, n)
	keys := make([]Value, 0, n)
	for i := range uintptr(n) {
		a := at[q.TJSPropertyEnum](tab + i*unsafe.Sizeof(q.TJSPropertyEnum{})).Fatom
		v, err := rl.result(q.XJS_AtomToValue(r.tls, ctx, a))
		if err != nil {
			return nil, err
		}
		keys = append(keys, v)
	}
	return keys, nil
}

// Prototype returns the prototype of obj, or Null.
func (rl *Realm) Prototype(obj Value) (Value, error) {
	return rl.result(q.XJS_GetPrototype(rl.r.tls, rl.use(), rl.r.raw(obj)))
}

// SetPrototype changes the prototype of obj.
func (rl *Realm) SetPrototype(obj, proto Value) error {
	if q.XJS_SetPrototype(rl.r.tls, rl.use(), rl.r.raw(obj), rl.r.raw(proto)) < 0 {
		return rl.exception()
	}
	return nil
}

// FreezeArray makes an array and its elements read-only, as Object.freeze does.
func (rl *Realm) FreezeArray(a Value) error {
	r := rl.r
	v, err := rl.Get(a, "length")
	if err != nil {
		return err
	}
	n, _ := v.Float()
	for i := range uint32(n) {
		x, err := rl.Get(a, i)
		if err == nil {
			err = rl.Define(a, i, x, Enumerable)
		}
		if err != nil {
			return err
		}
	}
	if err := rl.Define(a, "length", v, 0); err != nil {
		return err
	}
	if q.XJS_PreventExtensions(r.tls, rl.use(), r.raw(a)) < 0 {
		return rl.exception()
	}
	return nil
}

// NewObject makes a plain object.
func (rl *Realm) NewObject() (Value, error) {
	return rl.result(q.XJS_NewObject(rl.r.tls, rl.use()))
}

// NewArray makes an array of the values.
func (rl *Realm) NewArray(vs ...Value) (Value, error) {
	a, err := rl.result(q.XJS_NewArray(rl.r.tls, rl.use()))
	for i := 0; i < len(vs) && err == nil; i++ {
		err = rl.Define(a, i, vs[i], AllFlags)
	}
	return a, err
}

// NewSymbol makes a symbol with a description.
func (rl *Realm) NewSymbol(description string) (Value, error) {
	d, err := rl.NewString(description)
	if err != nil {
		return Value{}, err
	}
	return rl.callRaw(rl.symbol, rawUndefined, []Value{d})
}

// SymbolValue returns a well-known symbol as a value.
func (rl *Realm) SymbolValue(s Symbol) (Value, error) {
	return rl.result(q.XJS_AtomToValue(rl.r.tls, rl.use(), q.TJSAtom(s)))
}

// ParseJSON parses JSON text.
func (rl *Realm) ParseJSON(text string) (Value, error) {
	r, ctx := rl.r, rl.use()
	src, name := r.cstring(text), r.cstring("<json>")
	defer r.cfree(src)
	defer r.cfree(name)
	return rl.result(q.XJS_ParseJSON(r.tls, ctx, src, q.Tsize_t(len(text)), name))
}

// Call calls a function.
func (rl *Realm) Call(fn, this Value, args ...Value) (Value, error) {
	return rl.callRaw(rl.r.raw(fn), rl.r.raw(this), args)
}

func (rl *Realm) callRaw(fn, this raw, args []Value) (Value, error) {
	r, ctx := rl.r, rl.use()
	p, free := r.args(r.raws(args))
	defer free()
	v, err := rl.result(q.XJS_Call(r.tls, ctx, fn, this, int32(len(args)), p))
	if x, ok := err.(*Exception); ok && x.Stack == "" {
		if b := bytecode(fn); b != nil {
			x.Source = r.atomText(ctx, b.Fdebug.Ffilename)
		}
	}
	return v, err
}

func (r *Runtime) raws(vs []Value) []raw {
	out := make([]raw, len(vs))
	for i, v := range vs {
		out[i] = r.raw(v)
	}
	return out
}

// Construct calls a constructor, as new does.
func (rl *Realm) Construct(fn Value, args ...Value) (Value, error) {
	r, ctx, f := rl.r, rl.use(), rl.r.raw(fn)
	p, free := r.args(r.raws(args))
	defer free()
	return rl.result(q.XJS_CallConstructor(r.tls, ctx, f, int32(len(args)), p))
}

// Call is one call of a host function.
type Call struct {
	Realm *Realm // of the function

	this      raw
	newTarget raw
	argc      int
	argv      uintptr
	kept      uintptr
	keptLen   int
	after     []func(any)
}

// This returns the receiver.
func (c *Call) This() Value { return c.Realm.r.own(c.Realm.r.dup(c.this)) }

// NewTarget returns new.target in a constructor.
func (c *Call) NewTarget() Value { return c.Realm.r.own(c.Realm.r.dup(c.newTarget)) }

// Len is the number of arguments passed.
func (c *Call) Len() int { return c.argc }

// Arg returns an argument, or undefined past the end.
func (c *Call) Arg(i int) Value {
	if i < 0 || i >= c.argc {
		return Undefined
	}
	return c.Realm.r.own(c.Realm.r.dup(*at[raw](c.argv + uintptr(i)*rawSize)))
}

// Kept returns a value given to NewFunction.
func (c *Call) Kept(i int) Value {
	if i < 0 || i >= c.keptLen {
		return Undefined
	}
	return c.Realm.r.own(c.Realm.r.dup(*at[raw](c.kept + uintptr(i)*rawSize)))
}

// Receiver returns the Go object of the receiver. It fails unless the receiver
// is a wrapper of the class or of one derived from it. An undefined receiver
// means the global object, as for alert().
func (c *Call) Receiver(class *Class) (any, error) {
	r := c.Realm.r
	w := r.wrapperOf(c.this)
	if c.this.Ftag == q.EJS_TAG_UNDEFINED || c.this.Ftag == q.EJS_TAG_NULL {
		w = c.Realm.anchor
	}
	if w == nil || w.obj == nil || w.kind == outerCell || !w.class.is(class) {
		return nil, TypeErrorf("Illegal invocation")
	}
	return w.obj, nil
}

// maxDepth bounds the calls of host functions inside each other. The engine
// counts its own frames, but a host function that calls the next one takes
// none of them, only Go stack. Go ends the process when a stack passes 1 GB.
// A level takes 1 to 8 KB of our stack, and all engine frames together at most
// about 64 MB (TestDepth measures it). That leaves 400 KB per level to the
// host's own functions.
const maxDepth = 2000

// invoke runs a host function for the engine and turns errors and panics into
// exceptions.
func (rl *Realm) invoke(f func(*Call) (Value, error), c *Call) (res raw) {
	r := rl.r
	r.push()
	r.depth++
	if r.depth > maxDepth {
		r.depth--
		r.pop()
		return r.throwNew(rl.ctx, q.EJS_INTERNAL_ERROR, "stack overflow")
	}
	level := len(r.scopes)
	defer func() {
		p := recover()
		if p != nil && (r.broken || fromEngine()) {
			// The heap may be damaged, so unwind up to Do without using it.
			r.broken = true
			panic(p)
		}
		for len(r.scopes) > level {
			r.pop()
		}
		if p != nil {
			err, ok := p.(usageError)
			if !ok {
				err = "internal error"
			}
			r.reportPanic(p)
			res = rl.throw(err)
		}
		if c != nil { // the arguments are gone, should f have kept c
			c.this, c.newTarget, c.argc, c.keptLen = rawUndefined, rawUndefined, 0, 0
		}
		r.depth--
		r.pop()
	}()
	v, err := f(c)
	if r.broken {
		panic(ErrBroken) // Contain caught it
	}
	if r.Interrupted() {
		err = ErrInterrupted // the host may have dropped it
	}
	if err != nil {
		return rl.throw(err)
	}
	return r.dup(r.raw(v))
}

// NewFunction makes a function that calls f. The function holds the kept
// values, visible to the collector. References that f needs belong there and
// not in Refs, which could make a cycle.
func (rl *Realm) NewFunction(name string, length int, f func(*Call) (Value, error), keep ...Value) (Value, error) {
	r, ctx := rl.r, rl.use()
	h := q.XJS_NewObjectProtoClass(r.tls, ctx, rawNull, classIDs.plain)
	if h.Ftag == q.EJS_TAG_EXCEPTION {
		return Value{}, rl.exception()
	}
	c := r.newCell(functionCell)
	c.realm, c.fn, c.kept = rl, f, len(keep)
	r.attach(c, h)
	// The engine stores the data in the function and copies the references.
	data, free := r.args(append([]raw{h, rl.keeper}, r.raws(keep)...))
	defer free()
	fn, err := rl.result(q.XJS_NewCFunctionData(r.tls, ctx, callback(callClosure), int32(length), 0, int32(len(keep)+2), data))
	r.free(h)
	if err != nil {
		return Value{}, err
	}
	s, err := rl.NewString(name)
	if err == nil {
		err = rl.Define(fn, "name", s, Configurable)
	}
	return fn, err
}

func callClosure(t *libc.TLS, ctx uintptr, this raw, argc int32, argv uintptr, _ int32, data uintptr) raw {
	r, _ := byContext(ctx)
	c := r.hostCell(*at[raw](data))
	return c.realm.invoke(c.fn, &Call{Realm: c.realm, this: this, newTarget: rawUndefined,
		argc: int(argc), argv: argv, kept: data + 2*rawSize, keptLen: c.kept})
}

func doNothing(*libc.TLS, uintptr, raw, int32, uintptr) raw { return rawUndefined }
