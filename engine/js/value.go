package js

import (
	"math"
	"slices"
	"unicode/utf8"
	"unsafe"

	q "modernc.org/libquickjs"
)

// Value is a JavaScript value. The zero Value is undefined. Values that are
// objects, strings, symbols or big integers belong to the scope they were made
// in: a call of a host function, Scope or Do. Using one later panics, which a
// script sees as an error and Do returns as one. Keep a Ref instead.
type Value struct {
	bits  uint64
	tag   int64 // the engine's tag xor that of undefined
	scope uint64
	level int32
}

// Undefined, Null, True and False are the constant values.
var (
	Undefined = Value{}
	Null      = simple(rawNull)
	False     = simple(raw{Ftag: q.EJS_TAG_BOOL})
	True      = simple(raw{Ftag: q.EJS_TAG_BOOL, Fu: q.TJSValueUnion{Fuint641: 1}})
)

func simple(v raw) Value {
	return Value{bits: v.Fu.Fuint641, tag: v.Ftag ^ q.EJS_TAG_UNDEFINED}
}

// Bool returns a boolean value.
func Bool(b bool) Value {
	if b {
		return True
	}
	return False
}

// Number returns a number value.
func Number(f float64) Value {
	if i := int32(f); float64(i) == f && (i != 0 || !math.Signbit(f)) {
		return Int(i)
	}
	return simple(raw{Ftag: q.EJS_TAG_FLOAT64, Fu: q.TJSValueUnion{Fuint641: math.Float64bits(f)}})
}

// Int returns a number value.
func Int(i int32) Value {
	return simple(raw{Ftag: q.EJS_TAG_INT, Fu: q.TJSValueUnion{Fuint641: uint64(uint32(i))}})
}

// own makes a Value of v and gives the reference to the current scope.
func (r *Runtime) own(v raw) Value {
	x := simple(v)
	if v.Ftag < 0 {
		top := len(r.scopes) - 1
		s := &r.scopes[top]
		s.vals = append(s.vals, v)
		x.scope, x.level = s.id, int32(top)
	}
	return x
}

// raw checks that v is still valid and returns it, borrowed.
func (r *Runtime) raw(v Value) raw {
	r.check()
	x := raw{Fu: q.TJSValueUnion{Fuint641: v.bits}, Ftag: v.tag ^ q.EJS_TAG_UNDEFINED}
	if x.Ftag < 0 && (int(v.level) >= len(r.scopes) || r.scopes[v.level].id != v.scope) {
		panic(usageError("use of a value after its scope ended"))
	}
	return x
}

// Escape makes v, a value of a Scope, valid in the scope around it.
func (r *Runtime) Escape(v Value) Value {
	x := r.raw(v)
	if x.Ftag >= 0 || len(r.scopes) < 2 {
		return v
	}
	top := len(r.scopes) - 2
	s := &r.scopes[top]
	s.vals = append(s.vals, r.dup(x))
	v.scope, v.level = s.id, int32(top)
	return v
}

// Kind is the type of a value.
type Kind uint8

// The kinds of values.
const (
	KindUndefined Kind = iota
	KindNull
	KindBool
	KindNumber
	KindString
	KindSymbol
	KindBigInt
	KindObject
)

// Kind returns the type of v.
func (v Value) Kind() Kind {
	switch v.tag ^ q.EJS_TAG_UNDEFINED {
	case q.EJS_TAG_UNDEFINED:
		return KindUndefined
	case q.EJS_TAG_NULL:
		return KindNull
	case q.EJS_TAG_BOOL:
		return KindBool
	case q.EJS_TAG_INT, q.EJS_TAG_FLOAT64:
		return KindNumber
	case q.EJS_TAG_STRING, q.EJS_TAG_STRING_ROPE:
		return KindString
	case q.EJS_TAG_SYMBOL:
		return KindSymbol
	case q.EJS_TAG_BIG_INT, q.EJS_TAG_SHORT_BIG_INT:
		return KindBigInt
	}
	return KindObject
}

// IsUndefined tells whether v is undefined.
func (v Value) IsUndefined() bool { return v.tag == 0 }

// IsNullish tells whether v is undefined or null.
func (v Value) IsNullish() bool { return v.tag == 0 || v.Kind() == KindNull }

// IsObject tells whether v is an object. Functions are objects.
func (v Value) IsObject() bool { return v.Kind() == KindObject }

// Float returns the value of a number. It is false for other kinds.
func (v Value) Float() (float64, bool) {
	switch v.tag ^ q.EJS_TAG_UNDEFINED {
	case q.EJS_TAG_INT:
		return float64(int32(uint32(v.bits))), true
	case q.EJS_TAG_FLOAT64:
		return math.Float64frombits(v.bits), true
	}
	return 0, false
}

// IsCallable tells whether v can be called.
func (r *Runtime) IsCallable(v Value) bool {
	x := r.raw(v)
	return x.Ftag == q.EJS_TAG_OBJECT && q.XJS_IsFunction(r.tls, r.base, x) != 0
}

// IsConstructor tells whether v can be used as a new.target. It does not call v.
func (r *Runtime) IsConstructor(v Value) bool {
	x := r.raw(v)
	return x.Ftag == q.EJS_TAG_OBJECT && q.XJS_IsConstructor(r.tls, r.base, x) != 0
}

// Same tells whether a and b are the same value.
func (r *Runtime) Same(a, b Value) bool {
	return q.XJS_SameValue(r.tls, r.base, r.raw(a), r.raw(b)) != 0
}

// ToBool converts as JavaScript does. It never runs a script.
func (r *Runtime) ToBool(v Value) bool { return q.XJS_ToBool(r.tls, r.base, r.raw(v)) > 0 }

// ToNumber converts as JavaScript does, which may run a script.
func (rl *Realm) ToNumber(v Value) (float64, error) {
	if f, ok := v.Float(); ok {
		return f, nil
	}
	r, ctx := rl.r, rl.use()
	p := r.tls.Alloc(8)
	defer r.tls.Free(8)
	if q.XJS_ToFloat64(r.tls, ctx, p, r.raw(v)) < 0 {
		return 0, rl.exception()
	}
	return *at[float64](p), nil
}

// ToString converts as JavaScript does, which may run a script. The result is
// UTF-8, except that a lone surrogate gives the three bytes that UTF-8 would
// use for it. NewString accepts that form and USVString replaces it.
func (rl *Realm) ToString(v Value) (string, error) {
	r, ctx := rl.r, rl.use()
	n := r.tls.Alloc(8)
	defer r.tls.Free(8)
	p := q.XJS_ToCStringLen2(r.tls, ctx, n, r.raw(v), 0)
	if p == 0 {
		return "", rl.exception()
	}
	return r.takeCString(ctx, p, n), nil
}

// USVString replaces lone surrogates in a string from ToString.
func USVString(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		c, n := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && n == 1 && i+2 < len(s) && s[i] == 0xed {
			n = 3
		}
		b = utf8.AppendRune(b, c)
		i += n
	}
	return string(b)
}

// NewString makes a string value.
func (rl *Realm) NewString(s string) (Value, error) {
	return rl.result(rl.r.newString(rl.use(), s))
}

// ToBigInt64 converts a big integer modulo 2^64.
func (rl *Realm) ToBigInt64(v Value) (int64, error) {
	r, ctx := rl.r, rl.use()
	p := r.tls.Alloc(8)
	defer r.tls.Free(8)
	if q.XJS_ToBigInt64(r.tls, ctx, p, r.raw(v)) < 0 {
		return 0, rl.exception()
	}
	return *at[int64](p), nil
}

// NewBigInt64 makes a big integer.
func (rl *Realm) NewBigInt64(i int64) (Value, error) {
	return rl.result(q.XJS_NewBigInt64(rl.r.tls, rl.use(), i))
}

// result takes the outcome of an engine call.
func (rl *Realm) result(v raw) (Value, error) {
	if v.Ftag == q.EJS_TAG_EXCEPTION {
		return Value{}, rl.exception()
	}
	return rl.r.own(v), nil
}

// NewArrayBuffer makes an ArrayBuffer with a copy of b.
func (rl *Realm) NewArrayBuffer(b []byte) (Value, error) {
	r, ctx := rl.r, rl.use()
	p, err := r.heap.mem.UintptrMalloc(len(b) + 1)
	if err != nil {
		return Value{}, &Error{Kind: RangeError, Message: "no memory for the buffer"}
	}
	defer r.cfree(p)
	copy(unsafe.Slice(at[byte](p), len(b)+1), b)
	return rl.result(q.XJS_NewArrayBufferCopy(r.tls, ctx, p, q.Tsize_t(len(b))))
}

// The class numbers of ArrayBuffer to DataView follow each other.
const firstView = q.EJS_CLASS_UINT8C_ARRAY

var viewNames = [...]string{"Uint8ClampedArray", "Int8Array", "Uint8Array", "Int16Array", "Uint16Array",
	"Int32Array", "Uint32Array", "BigInt64Array", "BigUint64Array", "Float16Array", "Float32Array", "Float64Array", "DataView"}

// BufferKind returns the type name of a buffer or a view, such as
// "ArrayBuffer" or "Uint8Array", or "" for other values. Scripts cannot
// influence it.
func (r *Runtime) BufferKind(v Value) string {
	x := r.raw(v)
	if x.Ftag != q.EJS_TAG_OBJECT {
		return ""
	}
	switch id := int(at[q.TJSObject](address(x)).Fclass_id); {
	case id == q.EJS_CLASS_ARRAY_BUFFER:
		return "ArrayBuffer"
	case id == q.EJS_CLASS_SHARED_ARRAY_BUFFER:
		return "SharedArrayBuffer"
	case id >= firstView && id <= q.EJS_CLASS_DATAVIEW:
		return viewNames[id-firstView]
	}
	return ""
}

// BufferMemory tells whether the memory of a buffer or view is shared between
// agents, and whether it can change its size.
func (r *Runtime) BufferMemory(v Value) (shared, resizable bool) {
	obj := at[q.TJSObject](address(r.raw(v)))
	switch r.BufferKind(v) {
	case "":
		return false, false
	case "ArrayBuffer", "SharedArrayBuffer":
	default:
		view := at[q.TJSTypedArray](obj.Fu.Fopaque)
		obj = at[q.TJSObject](view.Fbuffer)
	}
	b := at[q.TJSArrayBuffer](obj.Fu.Fopaque)
	return b.Fshared != 0, b.Fmax_byte_length >= 0
}

// bytes finds the memory of a buffer or view. It is valid until the engine
// runs again.
func (rl *Realm) bytes(v Value) ([]byte, error) {
	r, ctx := rl.r, rl.use()
	x := r.raw(v)
	offset, length := 0, -1
	switch rl.r.BufferKind(v) {
	case "":
		return nil, TypeErrorf("not a buffer")
	case "ArrayBuffer", "SharedArrayBuffer":
	case "DataView":
		// The engine has no call for this, so use its original getters.
		var n [2]int
		for i, get := range rl.viewSize {
			g, err := rl.result(q.XJS_Call(r.tls, ctx, get, x, 0, 0))
			if err != nil {
				return nil, err
			}
			f, _ := g.Float()
			n[i] = int(f)
		}
		b := q.XJS_Call(r.tls, ctx, rl.viewBuffer, x, 0, 0)
		if b.Ftag == q.EJS_TAG_EXCEPTION {
			return nil, rl.exception()
		}
		x, offset, length = r.raw(r.own(b)), n[0], n[1]
	default:
		p := r.tls.Alloc(16)
		defer r.tls.Free(16)
		b := q.XJS_GetTypedArrayBuffer(r.tls, ctx, x, p, p+8, 0)
		if b.Ftag == q.EJS_TAG_EXCEPTION {
			return nil, rl.exception()
		}
		x, offset, length = r.raw(r.own(b)), int(*at[uint64](p)), int(*at[uint64](p + 8))
	}
	n := r.tls.Alloc(8)
	defer r.tls.Free(8)
	p := q.XJS_GetArrayBuffer(r.tls, ctx, n, x)
	if p == 0 {
		if q.XJS_HasException(r.tls, ctx) != 0 {
			return nil, rl.exception()
		}
		return nil, nil
	}
	size := int(*at[uint64](n))
	if length < 0 {
		length = size
	}
	if offset < 0 || offset > size || length > size-offset {
		return nil, TypeErrorf("view out of bounds")
	}
	return unsafe.Slice(at[byte](p), size)[offset : offset+length], nil
}

// NewView makes a new buffer with a copy of b, and for other kinds than
// "ArrayBuffer" a view of the whole of it.
func (rl *Realm) NewView(kind string, b []byte) (Value, error) {
	buf, err := rl.NewArrayBuffer(b)
	if err != nil || kind == "ArrayBuffer" {
		return buf, err
	}
	i := slices.Index(viewNames[:], kind)
	if i < 0 {
		return Value{}, usageError("no buffer type " + kind)
	}
	if kind == "DataView" {
		return rl.Construct(rl.r.own(rl.r.dup(rl.view)), buf)
	}
	r, ctx := rl.r, rl.use()
	p, free := r.args([]raw{r.raw(buf), rawUndefined, rawUndefined}) // it reads all three
	defer free()
	return rl.result(q.XJS_NewTypedArray(r.tls, ctx, 3, p, q.TJSTypedArrayEnum(i)))
}

// Bytes copies the contents of an ArrayBuffer or a view of one.
func (rl *Realm) Bytes(v Value) ([]byte, error) {
	b, err := rl.bytes(v)
	return append([]byte{}, b...), err
}

// WriteBytes copies b into a buffer or view and returns how much fitted.
func (rl *Realm) WriteBytes(v Value, b []byte) (int, error) {
	dst, err := rl.bytes(v)
	return copy(dst, b), err
}

// DetachArrayBuffer detaches a buffer, as a transfer does.
func (rl *Realm) DetachArrayBuffer(v Value) error {
	if rl.r.BufferKind(v) != "ArrayBuffer" {
		return TypeErrorf("not an ArrayBuffer")
	}
	if rl.r.IsExternalBuffer(v) {
		return TypeErrorf("the buffer cannot be detached")
	}
	q.XJS_DetachArrayBuffer(rl.r.tls, rl.use(), rl.r.raw(v))
	return nil
}

// NullishThis tells whether the receiver is undefined or null, without making
// a Value of it.
func (c *Call) NullishThis() bool { return simple(c.this).IsNullish() }

// CompareStrings converts two arguments as ToString does, the one at i first,
// where -1 is the receiver, and calls compare with their UTF-8. The strings are
// those of the engine, not copies where they are ASCII: compare must not keep
// them or use the realm. It makes no Values, for functions that are called
// often.
func (c *Call) CompareStrings(i, j int, compare func(a, b string) int) (int, error) {
	rl := c.Realm
	r, ctx := rl.r, rl.use()
	arg := func(i int) raw {
		switch {
		case i < 0:
			return c.this
		case i < c.argc:
			return *at[raw](c.argv + uintptr(i)*rawSize)
		}
		return rawUndefined
	}
	n := r.tls.Alloc(16)
	defer r.tls.Free(16)
	p := q.XJS_ToCStringLen2(r.tls, ctx, n, arg(i), 0)
	if p == 0 {
		return 0, rl.exception()
	}
	defer q.XJS_FreeCString(r.tls, ctx, p)
	s := q.XJS_ToCStringLen2(r.tls, ctx, n+8, arg(j), 0)
	if s == 0 {
		return 0, rl.exception()
	}
	defer q.XJS_FreeCString(r.tls, ctx, s)
	return compare(unsafe.String(at[byte](p), int(*at[q.Tsize_t](n))), unsafe.String(at[byte](s), int(*at[q.Tsize_t](n + 8)))), nil
}
