package js

import (
	"slices"
	"unsafe"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// HostFunc is a Go function that scripts can call.
type HostFunc func(*Call) (Value, error)

// Class describes wrappers. It is constant data, shared by all runtimes.
type Class struct {
	Name   string
	Parent *Class
	// Base is the prototype's prototype if there is no Parent. The default is
	// Object.prototype.
	Base Intrinsic
	// New returns the Go object for a constructor call. If nil, the
	// constructor throws. The object may already have a wrapper: it then gets
	// the prototype of new.target.
	New      func(*Call) (any, error)
	Length   int  // of the constructor
	Callable bool // also permit a direct call, with the constructor as new.target
	Exposed  []string
	// Global puts the members on the instance. Use it with SetGlobal.
	Global  bool
	Members []*Member
	Exotic  *Exotic // indexed and named access, inherited
	Secure  bool    // only in realms with Secure
	// Factory makes the constructor a legacy factory function, such as Image,
	// for objects of that class.
	Factory *Class
}

// Member is one property of a class.
type Member struct {
	Name   string // or
	Symbol Symbol
	// Call makes a method, Get and Set an accessor, otherwise Value is a
	// constant.
	Call, Get, Set HostFunc
	Value          Value     // a simple value
	Intrinsic      Intrinsic // a method that is a built-in function
	Also           Symbol    // a second key for the same method
	Length         int
	Exposed        []string
	Static         bool
	Unforgeable    bool // on the instance and not configurable
	Hidden         bool // not enumerable
	Secure         bool // only in realms with Secure
	Unscopable     bool
}

func (c *Class) is(of *Class) bool {
	for ; c != nil; c = c.Parent {
		if c == of {
			return true
		}
	}
	return false
}

// Is tells whether c is of or derives from it.
func (c *Class) Is(of *Class) bool { return c.is(of) }

func (c *Class) exotic() *Exotic {
	for ; c != nil; c = c.Parent {
		if c.Exotic != nil {
			return c.Exotic
		}
	}
	return nil
}

// classInfo holds the objects of a class in one realm.
type classInfo struct {
	proto, ctor raw
	own         []*Member // members of the instance
}

type funcKey struct {
	owner any // *Member or *Class
	kind  byte
}

type hostFunc struct {
	call  HostFunc
	class *Class // for a constructor
}

// function returns the realm's function for key, made on first use. Its magic
// number selects the Go function. All realms share the numbers.
func (rl *Realm) function(ctx uintptr, key funcKey, f hostFunc, name string, length int) (raw, error) {
	r := rl.r
	if v, ok := rl.funcs[key]; ok {
		return v, nil
	}
	id, ok := r.funcIDs[key]
	if !ok {
		if len(r.funcs) > 1<<15-1 {
			return raw{}, usageError("too many host functions")
		}
		id = int32(len(r.funcs))
		r.funcs = append(r.funcs, f)
		r.funcIDs[key] = id
	}
	p := r.cstring(name)
	defer r.cfree(p)
	fp, proto := callback(callHost), int32(q.EJS_CFUNC_generic_magic)
	if f.class != nil {
		proto = q.EJS_CFUNC_constructor_magic
		if f.class.Callable {
			proto = q.EJS_CFUNC_constructor_or_func_magic
		}
	}
	v := q.XJS_NewCFunction2(r.tls, ctx, fp, p, int32(length), proto, id)
	if v.Ftag == q.EJS_TAG_EXCEPTION {
		return raw{}, rl.exception()
	}
	r.own(v)
	rl.funcs[key] = rl.hold(v)
	return v, nil
}

func callHost(t *libc.TLS, ctx uintptr, this raw, argc int32, argv uintptr, magic int32) raw {
	r, rl := byContext(ctx)
	f := r.funcs[magic]
	c := &Call{Realm: rl, this: this, newTarget: rawUndefined, argc: int(argc), argv: argv}
	if f.class == nil {
		return rl.invoke(f.call, c)
	}
	c.this, c.newTarget = rawUndefined, this
	if f.class.Callable && q.XJS_IsConstructor(t, ctx, this) == 0 {
		info, err := rl.classInfo(f.class)
		if err != nil {
			return rl.throw(err)
		}
		c.newTarget = info.ctor
	}
	return rl.invoke(f.class.construct, c)
}

func (cl *Class) construct(c *Call) (Value, error) {
	rl := c.Realm
	if cl.New == nil {
		return Value{}, TypeErrorf("Illegal constructor")
	}
	newTarget := c.NewTarget()
	if newTarget.IsUndefined() {
		info, err := rl.classInfo(cl)
		if err != nil {
			return Undefined, err
		}
		newTarget = rl.r.own(rl.r.dup(info.ctor))
	}
	p, err := rl.Get(newTarget, "prototype")
	if err != nil {
		return Value{}, err
	}
	obj, err := cl.New(c)
	if err != nil {
		return Value{}, err
	}
	if v, ok := obj.(Value); ok {
		return v, nil // a legacy factory
	}
	var proto *raw
	if p.IsObject() {
		x := rl.r.raw(p)
		proto = &x
	}
	if cl.Factory != nil {
		cl, proto = cl.Factory, nil
	}
	w, err := rl.wrap(cl, obj, proto)
	if err != nil {
		return Value{}, err
	}
	for _, f := range c.after {
		f(obj)
	}
	return rl.r.own(rl.r.dup(w.value)), nil
}

// AfterWrap calls f with the new object once a constructor has given it a
// wrapper. Refs that a constructor makes get their owner that way.
func (c *Call) AfterWrap(f func(obj any)) { c.after = append(c.after, f) }

func (rl *Realm) exposed(names []string, secure bool) bool {
	return (!secure || rl.Secure) && (len(names) == 0 || rl.Exposure == "" || slices.Contains(names, "*") || slices.Contains(names, rl.Exposure))
}

// classInfo makes the prototype and constructor of a class on first use.
func (rl *Realm) classInfo(class *Class) (*classInfo, error) {
	if info := rl.classes[class]; info != nil {
		return info, nil
	}
	r, ctx := rl.r, rl.use()
	if class.Factory != nil {
		info, err := rl.classInfo(class.Factory)
		if err != nil {
			return nil, err
		}
		ctor, err := rl.function(ctx, funcKey{class, 'n'}, hostFunc{class: class}, class.Name, class.Length)
		if err != nil {
			return nil, err
		}
		if err := rl.Define(r.own(r.dup(ctor)), "prototype", r.own(r.dup(info.proto)), 0); err != nil {
			return nil, err
		}
		rl.classes[class] = &classInfo{proto: info.proto, ctor: ctor}
		return rl.classes[class], nil
	}
	protoProto := at[raw](at[q.TJSContext](ctx).Fclass_proto + q.EJS_CLASS_OBJECT*rawSize)
	parent := &classInfo{proto: *protoProto, ctor: rawUndefined}
	if class.Base != "" {
		parent.proto = rl.intrinsics[class.Base]
	}
	if class.Parent != nil {
		var err error
		if parent, err = rl.classInfo(class.Parent); err != nil {
			return nil, err
		}
	}
	proto, err := rl.result(q.XJS_NewObjectProto(r.tls, ctx, parent.proto))
	if err != nil {
		return nil, err
	}
	ctor, err := rl.function(ctx, funcKey{class, 'n'}, hostFunc{class: class}, class.Name, class.Length)
	if err != nil {
		return nil, err
	}
	if q.XJS_SetConstructor(r.tls, ctx, ctor, r.raw(proto)) < 0 {
		return nil, rl.exception()
	}
	if parent.ctor.Ftag == q.EJS_TAG_OBJECT && q.XJS_SetPrototype(r.tls, ctx, ctor, parent.ctor) < 0 {
		return nil, rl.exception()
	}
	info := &classInfo{proto: r.raw(proto), ctor: ctor, own: slices.Clone(parent.own)}
	tag, err := rl.NewString(class.Name)
	if err != nil {
		return nil, err
	}
	if err := rl.Define(proto, SymbolToStringTag, tag, Configurable); err != nil {
		return nil, err
	}
	var unscopables Value
	for _, m := range class.Members {
		if m.Unscopable && rl.exposed(m.Exposed, m.Secure) {
			if unscopables.IsUndefined() {
				if unscopables, err = rl.result(q.XJS_NewObjectProto(r.tls, ctx, rawNull)); err != nil {
					return nil, err
				}
			}
			if err := rl.Define(unscopables, m.Name, True, AllFlags); err != nil {
				return nil, err
			}
		}
		constant := m.Call == nil && m.Intrinsic == "" && m.Get == nil && m.Set == nil
		switch {
		case !rl.exposed(m.Exposed, m.Secure):
			continue
		case m.Static:
			err = rl.defineMember(ctx, ctor, m)
		case constant:
			if err = rl.defineMember(ctx, ctor, m); err == nil {
				err = rl.defineMember(ctx, info.proto, m)
			}
		case m.Unforgeable || class.Global:
			info.own = append(info.own, m)
		default:
			err = rl.defineMember(ctx, info.proto, m)
		}
		if err != nil {
			return nil, err
		}
	}
	if !unscopables.IsUndefined() {
		if err := rl.Define(proto, SymbolUnscopables, unscopables, Configurable); err != nil {
			return nil, err
		}
	}
	rl.hold(info.proto)
	rl.classes[class] = info
	return info, nil
}

func (rl *Realm) defineMember(ctx uintptr, target raw, m *Member) error {
	r := rl.r
	var key any = m.Name
	name := m.Name
	if m.Symbol != 0 {
		key = m.Symbol
		name = map[Symbol]string{SymbolIterator: "[Symbol.iterator]", SymbolAsyncIterator: "[Symbol.asyncIterator]"}[m.Symbol]
	}
	flags := AllFlags
	if m.Hidden {
		flags &^= Enumerable
	}
	if m.Unforgeable {
		flags &^= Configurable | Writable
	}
	obj := r.own(r.dup(target))
	switch {
	case m.Call != nil:
		f, err := rl.function(ctx, funcKey{m, 'c'}, hostFunc{call: m.Call}, name, m.Length)
		if err != nil {
			return err
		}
		if m.Also != 0 {
			if err := rl.Define(obj, m.Also, r.own(r.dup(f)), flags&^Enumerable); err != nil {
				return err
			}
		}
		return rl.Define(obj, key, r.own(r.dup(f)), flags)
	case m.Intrinsic != "":
		return rl.Define(obj, key, rl.Intrinsic(m.Intrinsic), flags)
	case m.Get != nil || m.Set != nil:
		var fs [2]Value
		for i, f := range []HostFunc{m.Get, m.Set} {
			if f == nil {
				continue
			}
			v, err := rl.function(ctx, funcKey{m, "gs"[i]}, hostFunc{call: f}, []string{"get ", "set "}[i]+name, i)
			if err != nil {
				return err
			}
			fs[i] = r.own(r.dup(v))
		}
		return rl.DefineAccessor(obj, key, fs[0], fs[1], flags&^Writable)
	}
	return rl.Define(obj, key, m.Value, Enumerable)
}

// Install defines the constructor of a class as a global, if it is exposed in
// this realm.
func (rl *Realm) Install(class *Class) error {
	if !rl.exposed(class.Exposed, class.Secure) {
		return nil
	}
	info, err := rl.classInfo(class)
	if err != nil {
		return err
	}
	ctor := rl.r.own(rl.r.dup(info.ctor))
	return rl.Define(rl.Global(), class.Name, ctor, Configurable|Writable)
}

// Proto returns the prototype object of a class in this realm.
func (rl *Realm) Proto(class *Class) (Value, error) {
	info, err := rl.classInfo(class)
	if err != nil {
		return Value{}, err
	}
	return rl.r.own(rl.r.dup(info.proto)), nil
}

func (r *Runtime) registerClasses() bool {
	t := r.tls
	classIDs.Do(func() {
		p := t.Alloc(4)
		defer t.Free(4)
		for _, id := range []*uint32{&classIDs.plain, &classIDs.exotic} {
			*at[uint32](p) = 0
			*id = q.XJS_NewClassID(t, p)
		}
	})
	exotic, err := r.heap.mem.UintptrCalloc(int(unsafe.Sizeof(q.TJSClassExoticMethods{})))
	if err != nil {
		return false
	}
	*at[q.TJSClassExoticMethods](exotic) = q.TJSClassExoticMethods{
		Fget_own_property:       callback(exoticGet),
		Fget_own_property_names: callback(exoticNames),
		Fdelete_property:        callback(exoticDelete),
		Fdefine_own_property:    callback(exoticDefine),
		Fset_property:           callback(exoticSet),
	}
	name := r.cstring("Object")
	defer r.cfree(name)
	size := int(unsafe.Sizeof(q.TJSClassDef{}))
	def := t.Alloc(size)
	defer t.Free(size)
	for id, methods := range map[uint32]uintptr{classIDs.plain: 0, classIDs.exotic: exotic} {
		*at[q.TJSClassDef](def) = q.TJSClassDef{Fclass_name: name, Ffinalizer: callback(finalize), Fgc_mark: callback(mark), Fexotic: methods}
		if q.XJS_NewClass(t, r.rt, id, def) != 0 {
			return false
		}
	}
	return true
}
