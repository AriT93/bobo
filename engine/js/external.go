package js

// Buffers over memory of the host, and Go data on functions. Both are what
// WebAssembly needs beyond the DOM.

import (
	"unsafe"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// NewExternalBuffer makes an ArrayBuffer over b itself, without a copy. The
// runtime holds keep until the buffer is detached or collected or the runtime
// closes. As long as something holds keep, b must stay mapped at its address.
// b must be memory that Go's heap does not manage, such as a mapping.
//
// Scripts cannot detach the buffer. DetachExternalBuffer does.
func (rl *Realm) NewExternalBuffer(b []byte, keep any) (Value, error) {
	r, ctx := rl.r, rl.use()
	r.externalID++
	id := r.externalID
	r.external[id] = keep
	v, err := rl.result(q.XJS_NewArrayBuffer(r.tls, ctx, uintptr(unsafe.Pointer(unsafe.SliceData(b))), q.Tsize_t(len(b)), callback(freeExternal), id, 0))
	if err != nil {
		delete(r.external, id) // the engine does not free what it did not take
	}
	return v, err
}

func freeExternal(_ *libc.TLS, rt, id, _ uintptr) { delete(byRT(rt).external, id) }

// IsExternalBuffer tells whether v came from NewExternalBuffer and is still
// attached.
func (r *Runtime) IsExternalBuffer(v Value) bool {
	if r.BufferKind(v) != "ArrayBuffer" {
		return false
	}
	b := at[q.TJSArrayBuffer](at[q.TJSObject](address(r.raw(v))).Fu.Fopaque)
	return b.Ffree_func == callback(freeExternal) && b.Fdetached == 0
}

// DetachExternalBuffer ends the use of the host's memory by scripts. The
// buffer and its views have length zero from then on.
func (r *Runtime) DetachExternalBuffer(v Value) {
	if r.IsExternalBuffer(v) {
		q.XJS_DetachArrayBuffer(r.tls, r.base, r.raw(v))
	}
}

// guardTransfer replaces the methods that would move the host's memory to
// another buffer.
func (rl *Realm) guardTransfer() error {
	r := rl.r
	proto := r.own(r.dup(rl.global))
	var err error
	for _, name := range []string{"ArrayBuffer", "prototype"} {
		if proto, err = rl.Get(proto, name); err != nil {
			return err
		}
	}
	for _, name := range []string{"transfer", "transferToFixedLength"} {
		original, err := rl.Get(proto, name)
		if err != nil {
			return err
		}
		f, err := rl.NewFunction(name, 0, func(c *Call) (Value, error) {
			if r.IsExternalBuffer(c.This()) {
				return Value{}, TypeErrorf("the buffer cannot be detached")
			}
			args := make([]Value, c.Len())
			for i := range args {
				args[i] = c.Arg(i)
			}
			return c.Realm.Call(c.Kept(0), c.This(), args...)
		}, original)
		if err != nil {
			return err
		}
		if err := rl.Define(proto, name, f, Configurable|Writable); err != nil {
			return err
		}
	}
	return nil
}

// NewFunctionFor is NewFunction for a function that stands for a Go value.
// FunctionData gives data back.
func (rl *Realm) NewFunctionFor(data any, name string, length int, f func(*Call) (Value, error), keep ...Value) (Value, error) {
	v, err := rl.NewFunction(name, length, f, keep...)
	if err == nil {
		rl.r.functionCell(v).data = data
	}
	return v, err
}

// FunctionData returns the data of a function from NewFunctionFor, or nil for
// any other value. Scripts cannot forge it.
func (r *Runtime) FunctionData(v Value) any {
	if c := r.functionCell(v); c != nil {
		return c.data
	}
	return nil
}

func (r *Runtime) functionCell(v Value) *cell {
	x := r.raw(v)
	if x.Ftag != q.EJS_TAG_OBJECT || at[q.TJSObject](address(x)).Fclass_id != q.EJS_CLASS_C_FUNCTION_DATA {
		return nil
	}
	rec := at[q.TJSObject](address(x)).Fu.Fopaque
	d := at[q.TJSCFunctionDataRecord](rec)
	if d.Ffunc1 != callback(callClosure) || d.Fdata_len == 0 {
		return nil // one of the engine's own
	}
	return r.hostCell(*at[raw](rec + unsafe.Sizeof(*d)))
}

// Contain runs f for a host function that is called through foreign code which
// recovers panics, as a WebAssembly engine does. If the JavaScript engine fails
// in f, that code would hide it. Contain returns ErrBroken instead, and every
// host function further out passes the failure on to Do.
func (r *Runtime) Contain(f func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			if !r.broken && !fromEngine() {
				panic(p)
			}
			r.broken, err = true, ErrBroken
		}
	}()
	return f()
}
