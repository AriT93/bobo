package js

import (
	"strconv"
	"unsafe"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// Exotic gives a class indexed and named properties, as Web IDL describes for
// legacy platform objects. Nil functions mean that the operation is missing.
type Exotic struct {
	Len         func(obj any) uint32
	Index       func(rl *Realm, obj any, i uint32) (Value, error) // i is below Len
	SetIndex    func(rl *Realm, obj any, i uint32, v Value) error
	DeleteIndex func(rl *Realm, obj any, i uint32) (bool, error)

	Names  func(obj any) []string
	HasKey func(obj any, name string) bool // supported by name
	Named  func(rl *Realm, obj any, name string) (Value, error)
	// SetNamed also creates names, and DeleteNamed gets supported ones.
	SetNamed    func(rl *Realm, obj any, name string, v Value) error
	DeleteNamed func(rl *Realm, obj any, name string) (bool, error)

	FixedNames       bool // SetNamed creates no names, others are ordinary
	OverrideBuiltins bool // names hide inherited properties
	HiddenNames      bool // names are not enumerable
	// WritableNames is for an object in a prototype chain: an assignment to a
	// name defines a property of the object at the start.
	WritableNames bool
}

// exoticCall runs one of the operations with the protection of invoke. The
// result is what f returns, or -1 with an exception pending.
func exoticCall(ctx uintptr, v raw, f func(rl *Realm, c *cell, e *Exotic) (int32, error)) int32 {
	r, rl := byContext(ctx)
	c := r.hostCell(v)
	if rl == nil || c == nil || c.obj == nil {
		return 0
	}
	n := int32(-1)
	res := rl.invoke(func(*Call) (_ Value, err error) {
		n, err = f(rl, c, c.class.exotic())
		return Value{}, err
	}, nil)
	if res.Ftag == q.EJS_TAG_EXCEPTION {
		return -1
	}
	return n
}

// index gives the array index that a property key stands for.
func (r *Runtime) index(ctx uintptr, a q.TJSAtom) (uint32, bool) {
	if a&(1<<31) != 0 { // small numbers are stored in the atom itself
		return a &^ (1 << 31), true
	}
	if !r.isStringKey(ctx, a) {
		return 0, false
	}
	s := r.atomText(ctx, a)
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 1<<32-1 || strconv.FormatUint(n, 10) != s {
		return 0, false
	}
	return uint32(n), true
}

func (r *Runtime) isStringKey(ctx uintptr, a q.TJSAtom) bool {
	v := q.XJS_AtomToValue(r.tls, ctx, a)
	defer r.free(v)
	return v.Ftag != q.EJS_TAG_SYMBOL
}

// strict tells whether the running script code is in strict mode.
func (r *Runtime) strict() bool {
	f := at[q.TJSRuntime](r.rt).Fcurrent_stack_frame
	return f != 0 && at[q.TJSStackFrame](f).Fjs_mode&q.MJS_MODE_STRICT != 0
}

// hasOwn tells whether v has an own property other than the exotic ones.
func (r *Runtime) hasOwn(ctx uintptr, v raw, a q.TJSAtom) bool {
	r.ordinary = true
	defer func() { r.ordinary = false }()
	return q.XJS_GetOwnProperty(r.tls, ctx, 0, v, a) > 0
}

// visible implements the named property visibility algorithm, except that the
// caller has checked the object's own ordinary properties.
func (rl *Realm) visible(ctx uintptr, v raw, c *cell, e *Exotic, a q.TJSAtom) (string, bool, error) {
	r := rl.r
	if e.HasKey == nil || !r.isStringKey(ctx, a) {
		return "", false, nil
	}
	name := r.atomText(ctx, a)
	if !e.HasKey(c.obj, name) {
		return name, false, nil
	}
	if e.OverrideBuiltins {
		return name, true, nil
	}
	proto, err := rl.result(q.XJS_GetPrototype(r.tls, ctx, v))
	if err != nil || !proto.IsObject() {
		return name, err == nil, err
	}
	n := q.XJS_HasProperty(r.tls, ctx, r.raw(proto), a)
	if n < 0 {
		return name, false, rl.exception()
	}
	return name, n == 0, nil
}

func exoticGet(t *libc.TLS, ctx, desc uintptr, v raw, a q.TJSAtom) int32 {
	if r, _ := byContext(ctx); r.ordinary {
		return 0
	}
	return exoticCall(ctx, v, func(rl *Realm, c *cell, e *Exotic) (int32, error) {
		r := rl.r
		var (
			x     Value
			flags int32
			err   error
		)
		if i, ok := r.index(ctx, a); ok && e.Index != nil {
			if i >= e.Len(c.obj) {
				return 0, nil
			}
			flags = q.MJS_PROP_CONFIGURABLE | q.MJS_PROP_ENUMERABLE
			if e.SetIndex != nil {
				flags |= q.MJS_PROP_WRITABLE
			}
			if desc != 0 {
				x, err = e.Index(rl, c.obj, i)
			}
		} else {
			name, ok, err1 := rl.visible(ctx, v, c, e, a)
			if err1 != nil || !ok {
				return 0, err1
			}
			flags = q.MJS_PROP_CONFIGURABLE
			if !e.HiddenNames {
				flags |= q.MJS_PROP_ENUMERABLE
			}
			if e.SetNamed != nil || e.WritableNames {
				flags |= q.MJS_PROP_WRITABLE
			}
			if desc != 0 {
				x, err = e.Named(rl, c.obj, name)
			}
		}
		if err != nil {
			return -1, err
		}
		if desc != 0 {
			*at[q.TJSPropertyDescriptor](desc) = q.TJSPropertyDescriptor{
				Fflags: flags, Fvalue: r.dup(r.raw(x)), Fgetter: rawUndefined, Fsetter: rawUndefined}
		}
		return 1, nil
	})
}

func exoticNames(t *libc.TLS, ctx, ptab, plen uintptr, v raw) int32 {
	return exoticCall(ctx, v, func(rl *Realm, c *cell, e *Exotic) (int32, error) {
		r := rl.r
		var atoms []q.TJSAtom
		done := false
		defer func() {
			if !done {
				for _, a := range atoms {
					q.XJS_FreeAtom(r.tls, ctx, a)
				}
			}
		}()
		add := func(a q.TJSAtom) error {
			if a == 0 {
				return rl.exception()
			}
			atoms = append(atoms, a)
			return nil
		}
		if e.Index != nil {
			for i := range e.Len(c.obj) {
				if err := add(q.XJS_NewAtomUInt32(r.tls, ctx, i)); err != nil {
					return -1, err
				}
			}
		}
		if e.Names != nil {
			for _, name := range e.Names(c.obj) {
				a := r.atom(ctx, name)
				if err := add(a); err != nil {
					return -1, err
				}
				if _, ok, err := rl.visible(ctx, v, c, e, a); err != nil {
					return -1, err
				} else if !ok || r.hasOwn(ctx, v, a) {
					atoms = atoms[:len(atoms)-1]
					q.XJS_FreeAtom(r.tls, ctx, a)
				}
			}
		}
		size := unsafe.Sizeof(q.TJSPropertyEnum{})
		tab := q.Xjs_malloc(r.tls, ctx, q.Tsize_t(size*uintptr(max(len(atoms), 1))))
		if tab == 0 {
			return -1, rl.exception()
		}
		for i, a := range atoms {
			*at[q.TJSPropertyEnum](tab + uintptr(i)*size) = q.TJSPropertyEnum{Fatom: a}
		}
		done = true
		*at[uintptr](ptab), *at[uint32](plen) = tab, uint32(len(atoms))
		return 0, nil
	})
}

func exoticDelete(t *libc.TLS, ctx uintptr, v raw, a q.TJSAtom) int32 {
	return exoticCall(ctx, v, func(rl *Realm, c *cell, e *Exotic) (int32, error) {
		ok := true
		var err error
		if i, isIndex := rl.r.index(ctx, a); isIndex && e.Index != nil {
			switch {
			case i >= e.Len(c.obj):
			case e.DeleteIndex == nil:
				ok = false
			default:
				ok, err = e.DeleteIndex(rl, c.obj, i)
			}
		} else {
			var name string
			var supported bool
			name, supported, err = rl.visible(ctx, v, c, e, a)
			if supported && err == nil {
				ok = false
				if e.DeleteNamed != nil {
					ok, err = e.DeleteNamed(rl, c.obj, name)
				}
			}
		}
		if ok {
			return 1, err
		}
		return 0, err
	})
}

// reject is the result of an operation that a script may not do.
func (r *Runtime) reject(flags int32) (int32, error) {
	if flags&q.MJS_PROP_THROW != 0 || flags&q.MJS_PROP_THROW_STRICT != 0 && r.strict() {
		return -1, TypeErrorf("cannot set or define the property")
	}
	return 0, nil
}

// exoticSet is called for assignments that find no ordinary own property. A
// setter comes before anything on the prototypes, even an accessor.
func exoticSet(t *libc.TLS, ctx uintptr, v raw, a q.TJSAtom, val, receiver raw, flags int32) int32 {
	return exoticCall(ctx, v, func(rl *Realm, c *cell, e *Exotic) (int32, error) {
		r := rl.r
		i, isIndex := r.index(ctx, a)
		isIndex = isIndex && e.Index != nil
		if receiver.Ftag == q.EJS_TAG_OBJECT && address(receiver) == address(v) {
			x := r.own(r.dup(val))
			if isIndex && e.SetIndex != nil {
				return 1, e.SetIndex(rl, c.obj, i, x)
			}
			if !isIndex && e.SetNamed != nil && r.isStringKey(ctx, a) {
				if name := r.atomText(ctx, a); !e.FixedNames || e.HasKey(c.obj, name) {
					return 1, e.SetNamed(rl, c.obj, name, x)
				}
			}
		}
		own, writable := false, false
		if isIndex {
			own, writable = i < e.Len(c.obj), e.SetIndex != nil
		} else {
			var err error
			if _, own, err = rl.visible(ctx, v, c, e, a); err != nil {
				return -1, err
			}
			writable = e.SetNamed != nil || e.WritableNames
		}
		if own && (!writable || receiver.Ftag != q.EJS_TAG_OBJECT) {
			return r.reject(flags)
		}
		var n int32
		proto, err := rl.result(q.XJS_GetPrototype(r.tls, ctx, v))
		switch {
		case err != nil:
			return -1, err
		case own || !proto.IsObject():
			if receiver.Ftag != q.EJS_TAG_OBJECT {
				return r.reject(flags)
			}
			n = q.XJS_DefinePropertyValue(r.tls, ctx, receiver, a, r.dup(val), flags|q.MJS_PROP_C_W_E)
		default:
			n = q.XJS_SetPropertyInternal(r.tls, ctx, r.raw(proto), a, r.dup(val), receiver, flags)
		}
		if n < 0 {
			return -1, rl.exception()
		}
		return n, nil
	})
}

func exoticDefine(t *libc.TLS, ctx uintptr, v raw, a q.TJSAtom, val, get, set raw, flags int32) int32 {
	return exoticCall(ctx, v, func(rl *Realm, c *cell, e *Exotic) (int32, error) {
		r := rl.r
		accessor := flags&(q.MJS_PROP_HAS_GET|q.MJS_PROP_HAS_SET) != 0
		x := r.own(r.dup(val))
		if i, ok := r.index(ctx, a); ok && e.Index != nil {
			if accessor || e.SetIndex == nil {
				return r.reject(flags)
			}
			return 1, e.SetIndex(rl, c.obj, i, x)
		}
		if e.HasKey != nil && r.isStringKey(ctx, a) {
			name := r.atomText(ctx, a)
			creating := !e.HasKey(c.obj, name)
			own := !e.OverrideBuiltins && r.hasOwn(ctx, v, a)
			if !own && (e.SetNamed != nil && !e.FixedNames || !creating) {
				if accessor || e.SetNamed == nil {
					return r.reject(flags)
				}
				return 1, e.SetNamed(rl, c.obj, name, x)
			}
		}
		n := q.XJS_DefineProperty(r.tls, ctx, v, a, val, get, set, flags|q.MJS_PROP_NO_EXOTIC)
		if n < 0 {
			return -1, rl.exception()
		}
		return n, nil
	})
}
