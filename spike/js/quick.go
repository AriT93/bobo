package jsrt

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"modernc.org/libc"
	q "modernc.org/libquickjs"
)

type value = q.TJSValue
type Quick struct {
	*tree
	tls               *libc.TLS
	rt, ctx           uintptr
	class, collection uint32
	exotic            uintptr
	pins, states      map[int]value
	funcs             []func([]value) value
	loader            func(string) (string, error)
	stop              atomic.Bool
	deadline          time.Time
}

var engines sync.Map
var classIDs struct {
	sync.Once
	node, collection uint32
}

func engine(rt uintptr) *Quick {
	v, _ := engines.Load(rt)
	return v.(*Quick)
}

func callback[F any](f F) uintptr { return *(*uintptr)(unsafe.Pointer(&f)) }

// ccgo passes addresses as integers, including its callback argument arrays.
func ptr[T any](p uintptr) *T { return *(**T)(unsafe.Pointer(&p)) }

func NewQuick() *Quick {
	t := libc.NewTLS()
	r := &Quick{tree: newTree(), tls: t, rt: q.XJS_NewRuntime(t), pins: map[int]value{}, states: map[int]value{}}
	engines.Store(r.rt, r)
	r.ctx = q.XJS_NewContext(t, r.rt)
	q.XJS_SetInterruptHandler(t, r.rt, callback(interrupt), 0)
	q.XJS_SetModuleLoaderFunc(t, r.rt, 0, callback(load), 0)
	r.exotic = libc.Xcalloc(t, 1, libc.Tsize_t(unsafe.Sizeof(q.TJSClassExoticMethods{})))
	ptr[q.TJSClassExoticMethods](r.exotic).Fget_own_property = callback(property)
	classIDs.Do(func() {
		p := t.Alloc(4)
		defer t.Free(4)
		*ptr[uint32](p) = 0
		classIDs.node = q.XJS_NewClassID(t, p)
		*ptr[uint32](p) = 0
		classIDs.collection = q.XJS_NewClassID(t, p)
	})
	r.class, r.collection = classIDs.node, classIDs.collection
	r.register(r.class, "Node", 0)
	r.register(r.collection, "HTMLCollection", r.exotic)
	r.Exotic(r.lookup)
	r.bind("create", func(args []value) value {
		id := r.add()
		obj := r.object(r.class, args[0], id)
		if obj.Ftag == q.EJS_TAG_EXCEPTION {
			delete(r.nodes, id)
			return obj
		}
		state := q.XJS_NewArray(t, r.ctx)
		if state.Ftag == q.EJS_TAG_EXCEPTION {
			r.free(obj)
			return state
		}
		r.states[id] = state
		return obj
	})
	r.bind("collection", func(args []value) value { return r.object(r.collection, args[1], int(args[0].Fu.Fuint641)) })
	r.bind("pin", func(args []value) value {
		id := int(q.XJS_GetOpaque(t, args[0], r.class))
		if id == 0 {
			panic("invalid node")
		}
		if _, ok := r.pins[id]; !ok {
			r.pins[id] = r.dup(args[0])
		}
		return value{Ftag: q.EJS_TAG_UNDEFINED}
	})
	r.bind("state", func(args []value) value {
		state, ok := r.states[int(q.XJS_GetOpaque(t, args[0], r.class))]
		if !ok {
			panic("invalid receiver")
		}
		return r.dup(state)
	})
	r.bind("call", func(args []value) value {
		return r.str(r.call(r.text(args[0]), int(args[1].Fu.Fuint641), int(args[2].Fu.Fuint641), r.text(args[3])))
	})
	install(r)
	return r
}

func (r *Quick) register(id uint32, name string, exotic uintptr) {
	t := r.tls

	s, _ := libc.CString(name)
	defer libc.Xfree(t, s)
	addr := t.Alloc(int(unsafe.Sizeof(q.TJSClassDef{})))
	defer t.Free(int(unsafe.Sizeof(q.TJSClassDef{})))
	def := ptr[q.TJSClassDef](addr)
	*def = q.TJSClassDef{Fclass_name: s, Fexotic: exotic}
	if exotic == 0 {
		def.Ffinalizer = callback(finalize)
		def.Fgc_mark = callback(mark)
	}
	if q.XJS_NewClass(t, r.rt, id, addr) != 0 {
		panic("class registration")
	}
}

func (r *Quick) object(class uint32, proto value, id int) value {
	obj := q.XJS_NewObjectProtoClass(r.tls, r.ctx, proto, class)
	if obj.Ftag == q.EJS_TAG_EXCEPTION {
		return obj
	}
	q.XJS_SetOpaque(r.tls, obj, uintptr(id))
	s, _ := libc.CString("id")
	defer libc.Xfree(r.tls, s)
	q.XJS_DefinePropertyValueStr(r.tls, r.ctx, obj, s, value{Fu: q.TJSValueUnion{Fuint641: uint64(id)}}, 0)
	return obj
}

func finalize(t *libc.TLS, rt uintptr, obj value) {
	r := engine(rt)
	id := int(q.XJS_GetOpaque(t, obj, r.class))
	state, ok := r.states[id]
	delete(r.states, id)
	delete(r.nodes, id)
	r.freed.Add(1)
	if ok {
		r.free(state)
	}
}

func mark(t *libc.TLS, rt uintptr, obj value, fn uintptr) {
	r := engine(rt)
	if state, ok := r.states[int(q.XJS_GetOpaque(t, obj, r.class))]; ok {
		q.XJS_MarkValue(t, rt, state, fn)
	}
}

func property(t *libc.TLS, ctx, desc uintptr, obj value, atom uint32) int32 {
	r := engine(q.XJS_GetRuntime(t, ctx))
	key := q.XJS_AtomToString(t, ctx, atom)
	defer r.free(key)
	id := r.resolve(int(q.XJS_GetOpaque(t, obj, r.collection)), r.text(key))
	if id == 0 {
		return 0
	}
	if desc != 0 {
		*ptr[q.TJSPropertyDescriptor](desc) = q.TJSPropertyDescriptor{Fflags: q.MJS_PROP_C_W_E, Fvalue: r.dup(r.pins[id])}
	}
	return 1
}

func (r *Quick) dup(v value) value { return q.XDupValue(r.tls, r.ctx, v) }
func (r *Quick) free(v value)      { q.XFreeValue(r.tls, r.ctx, v) }
func (r *Quick) str(s string) value {
	p, _ := libc.CString(s)
	defer libc.Xfree(r.tls, p)
	return q.XJS_NewStringLen(r.tls, r.ctx, p, q.Tsize_t(len(s)))
}
func (r *Quick) text(v value) string {
	p := q.XJS_ToCStringLen2(r.tls, r.ctx, 0, v, 0)
	if p == 0 {
		return ""
	}
	defer q.XJS_FreeCString(r.tls, r.ctx, p)
	return libc.GoString(p)
}
func (r *Quick) global(name string, v value) {
	o := q.XJS_GetGlobalObject(r.tls, r.ctx)
	defer r.free(o)
	p, _ := libc.CString(name)
	defer libc.Xfree(r.tls, p)
	q.XJS_SetPropertyStr(r.tls, r.ctx, o, p, v)
}

func (r *Quick) bind(name string, f func([]value) value) {
	p, _ := libc.CString(name)
	defer libc.Xfree(r.tls, p)
	r.global(name, q.XJS_NewCFunction2(r.tls, r.ctx, callback(invoke), p, 1, q.EJS_CFUNC_generic_magic, int32(len(r.funcs))))
	r.funcs = append(r.funcs, f)
}
func invoke(t *libc.TLS, ctx uintptr, this value, n int32, args uintptr, magic int32) (v value) {
	r := engine(q.XJS_GetRuntime(t, ctx))
	defer func() {
		if p := recover(); p != nil {
			v = q.XJS_Throw(t, ctx, r.str(fmt.Sprint(p)))
		}
	}()
	return r.funcs[magic](unsafe.Slice(ptr[value](args), n))
}
func (r *Quick) Host(name string, f func(string) string) {
	r.bind(name, func(args []value) value { return r.str(f(r.text(args[0]))) })
}
func (r *Quick) Buffer(name string, b []byte) {
	p := libc.Xmalloc(r.tls, libc.Tsize_t(len(b)))
	defer libc.Xfree(r.tls, p)
	copy(libc.GoBytes(p, len(b)), b)
	r.global(name, q.XJS_NewArrayBufferCopy(r.tls, r.ctx, p, q.Tsize_t(len(b))))
}
func (r *Quick) Limit(n uint64) error { q.XJS_SetMemoryLimit(r.tls, r.rt, q.Tsize_t(n)); return nil }
func (r *Quick) Interrupt()           { r.stop.Store(true) }
func interrupt(t *libc.TLS, rt, opaque uintptr) int32 {
	r := engine(rt)
	if r.stop.Load() || !r.deadline.IsZero() && time.Now().After(r.deadline) {
		return 1
	}
	return 0
}
func (r *Quick) Load(f func(string) (string, error)) error { r.loader = f; return nil }
func load(t *libc.TLS, ctx, name, opaque uintptr) uintptr {
	r := engine(q.XJS_GetRuntime(t, ctx))
	if r.loader == nil {
		q.XJS_Throw(t, ctx, r.str("no module loader"))
		return 0
	}
	src, err := r.loader(libc.GoString(name))
	if err != nil {
		q.XJS_Throw(t, ctx, r.str(err.Error()))
		return 0
	}
	v := r.compile(src, name, q.MJS_EVAL_TYPE_MODULE|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	if v.Ftag != q.EJS_TAG_MODULE {
		return 0
	}
	r.free(v)
	return uintptr(v.Fu.Fuint641)
}
func (r *Quick) compile(src string, name uintptr, flags int32) value {
	p, _ := libc.CString(src)
	defer libc.Xfree(r.tls, p)
	return q.XJS_Eval(r.tls, r.ctx, p, q.Tsize_t(len(src)), name, flags)
}
func (r *Quick) Eval(src string, d time.Duration) (string, error) { return r.run(src, d, 0) }
func (r *Quick) Module(src string, d time.Duration) error {
	_, err := r.run(src, d, q.MJS_EVAL_TYPE_MODULE)
	return err
}
func (r *Quick) exception() error {
	e := q.XJS_GetException(r.tls, r.ctx)
	defer r.free(e)
	return errors.New(r.text(e))
}
func (r *Quick) run(src string, d time.Duration, flags int32) (string, error) {
	if d > 0 {
		r.deadline = time.Now().Add(d)
	}
	defer func() { r.deadline = time.Time{}; r.stop.Store(false) }()
	name, _ := libc.CString("main.js")
	defer libc.Xfree(r.tls, name)
	v := r.compile(src, name, flags)
	if v.Ftag == q.EJS_TAG_EXCEPTION {
		return "", r.exception()
	}
	defer r.free(v)
	if err := r.Jobs(); err != nil {
		return "", err
	}
	if flags != 0 && q.XJS_PromiseState(r.tls, r.ctx, v) == q.EJS_PROMISE_REJECTED {
		e := q.XJS_PromiseResult(r.tls, r.ctx, v)
		defer r.free(e)
		return "", errors.New(r.text(e))
	}
	result := r.text(v)
	if q.XJS_HasException(r.tls, r.ctx) != 0 {
		return "", r.exception()
	}
	return result, nil
}
func (r *Quick) Collect() { q.XJS_RunGC(r.tls, r.rt) }
func (r *Quick) Close() {
	for _, v := range r.pins {
		r.free(v)
	}
	r.pins = nil
	r.Collect()
	for id, v := range r.states {
		delete(r.states, id)
		r.free(v)
	}
	q.XJS_FreeContext(r.tls, r.ctx)
	q.XJS_FreeRuntime(r.tls, r.rt)
	engines.Delete(r.rt)
	libc.Xfree(r.tls, r.exotic)
	r.tls.Close()
}

func (r *Quick) Class(name, body string) error {
	_, err := r.Eval("class "+name+" {"+body+"}", 0)
	return err
}

func (r *Quick) Jobs() error {
	p := r.tls.Alloc(8)
	defer r.tls.Free(8)
	for {
		n := q.XJS_ExecutePendingJob(r.tls, r.rt, p)
		if n < 0 {
			return r.exception()
		}
		if n == 0 {
			break
		}
		if interrupt(r.tls, r.rt, 0) != 0 {
			return errors.New("interrupted")
		}
	}
	return nil
}
