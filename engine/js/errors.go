package js

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// ErrorKind selects the constructor of a JavaScript error.
type ErrorKind uint8

// The kinds of errors.
const (
	PlainError ErrorKind = iota
	TypeError
	RangeError
	SyntaxError
	ReferenceError
)

// Error is a Go error that a script sees as the matching JavaScript error.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string {
	return [...]string{"Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError"}[e.Kind] + ": " + e.Message
}

// TypeErrorf returns a TypeError.
func TypeErrorf(format string, args ...any) error {
	return &Error{TypeError, fmt.Sprintf(format, args...)}
}

// Thrower is implemented by Go errors that choose the value to throw.
type Thrower interface {
	error
	ThrowJS(*Realm) (Value, error)
}

// Exception is a value that a script threw. Returned from a host function in
// the scope it was caught in, it is thrown again unchanged. Later only the
// texts are left.
type Exception struct {
	Value   Value
	Name    string // such as "TypeError"; empty if the value is not an error
	Message string
	Stack   string
	Source  string // callback source when the thrown value has no stack

	r *Runtime
}

func (e *Exception) Error() string {
	if e.Name == "" {
		return "uncaught " + e.Message
	}
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

// exception takes the pending exception as an error.
func (rl *Realm) exception() error { return rl.r.exception() }

func (r *Runtime) exception() error {
	if r.Interrupted() {
		// Keep the pending exception while nested host calls unwind. Their
		// invoke wrappers can then propagate it without constructing a new
		// backtrace at every native boundary. The outermost call drops it.
		if r.depth == 0 {
			r.dropException()
		}
		return ErrInterrupted
	}
	v := q.XJS_GetException(r.tls, r.base)
	if v.Ftag == q.EJS_TAG_UNINITIALIZED {
		return errors.New("js: failure without an exception")
	}
	return r.newException(r.own(v))
}

// NewException is the error for a script that throws v.
func (rl *Realm) NewException(v Value) *Exception { rl.use(); return rl.r.newException(v) }

func (r *Runtime) newException(v Value) *Exception {
	e := &Exception{Value: v, r: r}
	x := r.raw(v)
	switch v.Kind() {
	case KindNull:
		e.Message = "null"
		if r.heap.full { // too full for an error object
			e.Name, e.Message = "InternalError", "out of memory"
		}
	case KindObject:
		e.Name = r.dataString(x, "name")
		e.Message = r.dataString(x, "message")
		e.Stack = r.dataString(x, "stack")
		if e.Name == "" && e.Message == "" {
			e.Message = "[object]"
		}
	case KindSymbol:
		e.Message = "[symbol]"
	default:
		e.Message = r.plainText(x)
	}
	return e
}

// plainText converts a primitive other than a symbol.
func (r *Runtime) plainText(v raw) string {
	n := r.tls.Alloc(8)
	defer r.tls.Free(8)
	return r.takeCString(r.base, q.XJS_ToCStringLen2(r.tls, r.base, n, v, 0), n)
}

// dataString reads a string property without running a script: it skips
// getters and stops at a proxy or another exotic object.
func (r *Runtime) dataString(v raw, name string) string {
	a := r.atom(r.base, name)
	defer q.XJS_FreeAtom(r.tls, r.base, a)
	const size = 56 // of TJSPropertyDescriptor
	p := r.tls.Alloc(size)
	defer r.tls.Free(size)
	r.dup(v)
	defer func() { r.free(v) }()
	for range 100 {
		if v.Ftag != q.EJS_TAG_OBJECT || r.isExotic(v) {
			return ""
		}
		switch q.XJS_GetOwnProperty(r.tls, r.base, p, v, a) {
		case 0:
			next := q.XJS_GetPrototype(r.tls, r.base, v)
			r.free(v)
			v = next
			continue
		case 1:
			d := *at[q.TJSPropertyDescriptor](p)
			defer r.free(d.Fvalue)
			defer r.free(d.Fgetter)
			defer r.free(d.Fsetter)
			if k := simple(d.Fvalue).Kind(); d.Fflags&q.MJS_PROP_GETSET == 0 && k == KindString {
				return r.plainText(d.Fvalue)
			}
			return ""
		default:
			r.dropException()
			return ""
		}
	}
	return ""
}

func (r *Runtime) isExotic(v raw) bool {
	id := at[q.TJSObject](address(v)).Fclass_id
	return id == q.EJS_CLASS_PROXY || uint32(id) == classIDs.exotic
}

// throw raises err in the realm and returns the exception marker.
func (rl *Realm) throw(err error) raw {
	r, ctx := rl.r, rl.ctx
	var (
		e *Exception
		t Thrower
		j *Error
	)
	switch {
	case errors.Is(err, ErrInterrupted) || r.Interrupted():
		// During a nested host call the interrupt exception can already be
		// pending. Re-throwing it here builds a fresh stack at every native
		// boundary, making a deep interrupted call expensive to unwind.
		if q.XJS_HasException(r.tls, ctx) == 0 {
			r.throwNew(ctx, q.EJS_INTERNAL_ERROR, "interrupted")
		}
		q.XJS_SetUncatchableException(r.tls, ctx, 1)
		return rawException
	case errors.As(err, &e):
		if e.r == r && r.valid(e.Value) {
			return q.XJS_Throw(r.tls, ctx, r.dup(r.raw(e.Value)))
		}
		return r.throwNew(ctx, -1, e.Error())
	case errors.As(err, &t):
		v, err := t.ThrowJS(rl)
		if err != nil {
			if _, again := err.(Thrower); again {
				err = errors.New(err.Error())
			}
			return rl.throw(err)
		}
		return q.XJS_Throw(r.tls, ctx, r.dup(r.raw(v)))
	case errors.As(err, &j):
		kinds := [...]int32{-1, q.EJS_TYPE_ERROR, q.EJS_RANGE_ERROR, q.EJS_SYNTAX_ERROR, q.EJS_REFERENCE_ERROR}
		return r.throwNew(ctx, kinds[j.Kind], j.Message)
	}
	return r.throwNew(ctx, -1, strings.TrimPrefix(err.Error(), "js: "))
}

func (r *Runtime) valid(v Value) bool {
	return v.scope == 0 || int(v.level) < len(r.scopes) && r.scopes[v.level].id == v.scope
}

// throwNew raises a new error with a stack. A kind of -1 is a plain Error. It
// uses the realm's original prototypes, whatever a script did to the globals.
func (r *Runtime) throwNew(ctx uintptr, kind int32, message string) raw {
	// The engine formats into 256 bytes, so a longer message is set again.
	short := message
	if len(short) > 200 {
		short = short[:200]
		for len(short) > 0 && !utf8.ValidString(short[len(short)-1:]) {
			short = short[:len(short)-1]
		}
	}
	p := r.cstring(short)
	defer r.cfree(p)
	format := r.cstring("%s")
	defer r.cfree(format)
	va := r.tls.Alloc(16)
	defer r.tls.Free(16)
	args := libc.VaList(va, p)
	switch kind {
	case q.EJS_RANGE_ERROR:
		q.XJS_ThrowRangeError(r.tls, ctx, format, args)
	case q.EJS_SYNTAX_ERROR:
		q.XJS_ThrowSyntaxError(r.tls, ctx, format, args)
	case q.EJS_REFERENCE_ERROR:
		q.XJS_ThrowReferenceError(r.tls, ctx, format, args)
	case q.EJS_INTERNAL_ERROR:
		q.XJS_ThrowInternalError(r.tls, ctx, format, args)
	default:
		q.XJS_ThrowTypeError(r.tls, ctx, format, args)
	}
	if kind >= 0 && short == message {
		return rawException
	}
	e := q.XJS_GetException(r.tls, ctx)
	if e.Ftag != q.EJS_TAG_OBJECT {
		return q.XJS_Throw(r.tls, ctx, e) // out of memory
	}
	if short != message {
		s := r.newString(ctx, message)
		if s.Ftag == q.EJS_TAG_EXCEPTION {
			r.free(e)
			return rawException
		}
		r.define(ctx, e, "message", s, q.MJS_PROP_CONFIGURABLE|q.MJS_PROP_WRITABLE)
	}
	if rl := r.realms[ctx]; kind < 0 && rl != nil {
		q.XJS_SetPrototype(r.tls, ctx, e, rl.intrinsics[ErrorPrototype])
	}
	return q.XJS_Throw(r.tls, ctx, e)
}

// NewError makes an error object with a stack.
func (rl *Realm) NewError(err error) (Value, error) {
	rl.use()
	rl.throw(err)
	if rl.r.Interrupted() {
		return Value{}, rl.exception()
	}
	return rl.r.own(q.XJS_GetException(rl.r.tls, rl.ctx)), nil
}
