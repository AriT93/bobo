package main

import (
	"strings"
	"sync"
	"sync/atomic"

	"modernc.org/libc"
	q "modernc.org/libquickjs"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/internal/conformance"
)

// memoryLimit bounds what one runtime may allocate, so a greedy test gets an
// out-of-memory error instead of exhausting the machine.
const memoryLimit = 256 << 20

type engine struct{ pageFeatures bool }

func (engine) Name() string { return "quickjs" }

func (e engine) NewRealm(h conformance.JSHost) (conformance.JSRealm, error) {
	stop := &stopper{c: make(chan struct{})}
	r := newRuntime(h, stop, h.CanBlock)
	r.pageFeatures = e.pageFeatures
	r.agents = &agents{stop: stop}
	r.main = r.newContext()
	return r, nil
}

// stopper is shared by a test's runtime and the agents it starts.
type stopper struct {
	stopped atomic.Bool
	once    sync.Once
	c       chan struct{}
}

func (s *stopper) stop() {
	s.stopped.Store(true)
	s.once.Do(func() { close(s.c) })
}

// runtime is one QuickJS runtime with its contexts, one per realm. A single
// goroutine uses it.
type runtime struct {
	tls          *libc.TLS
	rt           uintptr
	main         uintptr
	contexts     []uintptr
	host         conformance.JSHost
	stop         *stopper
	agents       *agents
	agent        *agent // set in an agent's own runtime
	pageFeatures bool

	jsonModules map[uintptr]value // values of JSON modules not yet evaluated
	loads       int               // modules requested so far
}

var runtimes sync.Map // JSRuntime address -> *runtime

func lookup(t *libc.TLS, ctx uintptr) *runtime {
	r, _ := runtimes.Load(q.XJS_GetRuntime(t, ctx))
	return r.(*runtime)
}

func newRuntime(h conformance.JSHost, stop *stopper, canBlock bool) *runtime {
	t := libc.NewTLS()
	r := &runtime{tls: t, rt: q.XJS_NewRuntime(t), host: h, stop: stop, jsonModules: map[uintptr]value{}}
	runtimes.Store(r.rt, r)
	q.XJS_SetMemoryLimit(t, r.rt, memoryLimit)
	q.XJS_SetInterruptHandler(t, r.rt, callback(interrupted), 0)
	q.XJS_SetModuleLoaderFunc2(t, r.rt, 0, callback(loadModule), callback(checkAttributes), 0)
	block := q.TBOOL(0)
	if canBlock {
		block = 1
	}
	q.XJS_SetCanBlock(t, r.rt, block)
	return r
}

func interrupted(t *libc.TLS, rt, _ uintptr) int32 {
	if r, ok := runtimes.Load(rt); ok && r.(*runtime).stop.stopped.Load() {
		return 1
	}
	return 0
}

// newContext creates a realm with the test262 host object.
func (r *runtime) newContext() uintptr {
	ctx := q.XJS_NewContext(r.tls, r.rt)
	if ctx == 0 {
		panic("no memory for a context")
	}
	r.contexts = append(r.contexts, ctx)
	r.install(ctx)
	if r.pageFeatures {
		source := js.PageFeatureSource()
		v := r.eval(ctx, "bobo:page-features", source, q.MJS_EVAL_TYPE_GLOBAL)
		if v.Ftag == q.EJS_TAG_EXCEPTION {
			q.XFreeValue(r.tls, ctx, q.XJS_GetException(r.tls, ctx))
			panic("could not install page realm features")
		}
		q.XFreeValue(r.tls, ctx, v)
	}
	return ctx
}

func (r *runtime) Interrupt() { r.stop.stop() }

func (r *runtime) Close() {
	// Agents may still use shared buffers that this runtime allocated. If one
	// is stuck, leaking everything is the safe choice.
	if r.agents != nil && !r.agents.close() {
		return
	}
	r.free()
}

func (r *runtime) free() {
	for _, v := range r.jsonModules {
		q.XFreeValue(r.tls, r.main, v)
	}
	for _, ctx := range r.contexts {
		q.XJS_FreeContext(r.tls, ctx)
	}
	q.XJS_RunGC(r.tls, r.rt)
	// An address may be reused as soon as the runtime is freed.
	runtimes.Delete(r.rt)
	q.XJS_FreeRuntime(r.tls, r.rt)
	r.tls.Close()
}

func (r *runtime) string(ctx uintptr, s string) value {
	p, free := cstring(r.tls, s)
	defer free()
	return q.XJS_NewStringLen(r.tls, ctx, p, q.Tsize_t(len(s)))
}

// text converts v to a string. A conversion that throws gives "".
func (r *runtime) text(ctx uintptr, v value) string {
	n := r.tls.Alloc(8)
	defer r.tls.Free(8)
	p := q.XJS_ToCStringLen2(r.tls, ctx, n, v, 0)
	if p == 0 {
		q.XFreeValue(r.tls, ctx, q.XJS_GetException(r.tls, ctx))
		return ""
	}
	defer q.XJS_FreeCString(r.tls, ctx, p)
	return string(libc.GoBytes(p, int(*at[q.Tsize_t](n))))
}

// get reads a property. The caller frees the result, which is undefined if the
// getter threw.
func (r *runtime) get(ctx uintptr, object value, name string) value {
	p, free := cstring(r.tls, name)
	defer free()
	v := q.XJS_GetPropertyStr(r.tls, ctx, object, p)
	if isException(v) {
		q.XFreeValue(r.tls, ctx, q.XJS_GetException(r.tls, ctx))
		return undefined
	}
	return v
}

// set stores v, taking ownership of it.
func (r *runtime) set(ctx uintptr, object value, name string, v value) {
	p, free := cstring(r.tls, name)
	defer free()
	q.XJS_SetPropertyStr(r.tls, ctx, object, p, v)
}

// jsError describes the thrown value e. It does not free it.
func (r *runtime) jsError(ctx uintptr, phase string, e value) error {
	err := &conformance.JSError{Phase: phase}
	if e.Ftag == q.EJS_TAG_OBJECT {
		c := r.get(ctx, e, "constructor")
		defer q.XFreeValue(r.tls, ctx, c)
		if c.Ftag == q.EJS_TAG_OBJECT {
			name := r.get(ctx, c, "name")
			defer q.XFreeValue(r.tls, ctx, name)
			err.Type = r.text(ctx, name)
		}
	}
	err.Message = r.text(ctx, e)
	return err
}

// exception takes the pending exception as an error.
func (r *runtime) exception(ctx uintptr, phase string) error {
	e := q.XJS_GetException(r.tls, ctx)
	defer q.XFreeValue(r.tls, ctx, e)
	return r.jsError(ctx, phase, e)
}

func (r *runtime) eval(ctx uintptr, name, source string, flags int32) value {
	src, freeSource := cstring(r.tls, source)
	defer freeSource()
	file, freeName := cstring(r.tls, name)
	defer freeName()
	return q.XJS_Eval(r.tls, ctx, src, q.Tsize_t(len(source)), file, flags)
}

// jobs runs queued promise jobs until none are left.
func (r *runtime) jobs() error {
	p := r.tls.Alloc(8)
	defer r.tls.Free(8)
	for {
		n := q.XJS_ExecutePendingJob(r.tls, r.rt, p)
		if n == 0 {
			return nil
		}
		if n < 0 {
			return r.exception(*at[uintptr](p), conformance.PhaseRuntime)
		}
		if r.stop.stopped.Load() {
			return &conformance.JSError{Phase: conformance.PhaseRuntime, Type: "InternalError", Message: "interrupted"}
		}
	}
}

func (r *runtime) Run(name, source string) error {
	ctx := r.main
	fn := r.eval(ctx, name, source, q.MJS_EVAL_TYPE_GLOBAL|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	if isException(fn) {
		return r.exception(ctx, conformance.PhaseParse)
	}
	v := q.XJS_EvalFunction(r.tls, ctx, fn) // takes fn
	if isException(v) {
		return r.exception(ctx, conformance.PhaseRuntime)
	}
	q.XFreeValue(r.tls, ctx, v)
	return r.jobs()
}

func (r *runtime) RunModule(name, source string) error {
	ctx := r.main
	// Compiling also loads the imports, after parsing has succeeded. So an
	// error with no load is the module's own.
	loads := r.loads
	m := r.eval(ctx, name, source, q.MJS_EVAL_TYPE_MODULE|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	if isException(m) {
		phase := conformance.PhaseParse
		if r.loads != loads {
			phase = conformance.PhaseResolution
		}
		return r.exception(ctx, phase)
	}
	if q.XJS_ResolveModule(r.tls, ctx, m) < 0 {
		q.XFreeValue(r.tls, ctx, m)
		return r.exception(ctx, conformance.PhaseResolution)
	}
	// Linking errors are thrown here. Evaluation errors reject the promise.
	promise := q.XJS_EvalFunction(r.tls, ctx, m) // takes m
	if isException(promise) {
		return r.exception(ctx, conformance.PhaseResolution)
	}
	defer q.XFreeValue(r.tls, ctx, promise)
	if err := r.jobs(); err != nil {
		return err
	}
	switch q.XJS_PromiseState(r.tls, ctx, promise) {
	case q.EJS_PROMISE_REJECTED:
		e := q.XJS_PromiseResult(r.tls, ctx, promise)
		defer q.XFreeValue(r.tls, ctx, e)
		return r.jsError(ctx, conformance.PhaseRuntime, e)
	case q.EJS_PROMISE_PENDING:
		return &conformance.JSError{Phase: conformance.PhaseRuntime, Message: "module evaluation did not finish"}
	}
	return nil
}

// checkAttributes rejects import attributes other than type: "json".
func checkAttributes(t *libc.TLS, ctx, _ uintptr, attributes value) int32 {
	r := lookup(t, ctx)
	kind := r.get(ctx, attributes, "type")
	defer q.XFreeValue(t, ctx, kind)
	if kind.Ftag == q.EJS_TAG_UNDEFINED || r.text(ctx, kind) == "json" {
		return 0
	}
	r.throw(ctx, "TypeError", "unsupported module type")
	return -1
}

// throw raises an error made by the realm's constructor of that name.
func (r *runtime) throw(ctx uintptr, constructor, message string) value {
	e := q.XJS_NewError(r.tls, ctx)
	global := q.XJS_GetGlobalObject(r.tls, ctx)
	defer q.XFreeValue(r.tls, ctx, global)
	c := r.get(ctx, global, constructor)
	defer q.XFreeValue(r.tls, ctx, c)
	proto := r.get(ctx, c, "prototype")
	defer q.XFreeValue(r.tls, ctx, proto)
	q.XJS_SetPrototype(r.tls, ctx, e, proto)
	r.set(ctx, e, "message", r.string(ctx, message))
	return q.XJS_Throw(r.tls, ctx, e)
}

func loadModule(t *libc.TLS, ctx, namePtr, _ uintptr, attributes value) uintptr {
	r := lookup(t, ctx)
	name := libc.GoString(namePtr)
	r.loads++
	source, err := "", error(nil)
	if r.host.Load != nil {
		source, err = r.host.Load(name)
	}
	if r.host.Load == nil || err != nil {
		r.throw(ctx, "TypeError", "cannot load module "+name)
		return 0
	}
	kind := r.get(ctx, attributes, "type")
	defer q.XFreeValue(t, ctx, kind)
	if strings.HasSuffix(name, ".json") || kind.Ftag != q.EJS_TAG_UNDEFINED {
		return r.jsonModule(ctx, namePtr, source)
	}
	m := r.eval(ctx, name, source, q.MJS_EVAL_TYPE_MODULE|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	if isException(m) {
		return 0
	}
	// The context keeps the module alive.
	q.XFreeValue(t, ctx, m)
	return uintptr(m.Fu.Fuint641)
}

// jsonModule makes a module whose default export is the parsed source.
func (r *runtime) jsonModule(ctx, namePtr uintptr, source string) uintptr {
	src, freeSource := cstring(r.tls, source)
	defer freeSource()
	v := q.XJS_ParseJSON(r.tls, ctx, src, q.Tsize_t(len(source)), namePtr)
	if isException(v) {
		return 0
	}
	export, freeExport := cstring(r.tls, "default")
	defer freeExport()
	m := q.XJS_NewCModule(r.tls, ctx, namePtr, callback(initJSONModule))
	if m == 0 {
		q.XFreeValue(r.tls, ctx, v)
		return 0
	}
	q.XJS_AddModuleExport(r.tls, ctx, m, export)
	r.jsonModules[m] = v
	return m
}

func initJSONModule(t *libc.TLS, ctx, m uintptr) int32 {
	r := lookup(t, ctx)
	v := r.jsonModules[m]
	delete(r.jsonModules, m)
	export, free := cstring(t, "default")
	defer free()
	return q.XJS_SetModuleExport(t, ctx, m, export, v) // takes v
}
