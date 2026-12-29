// Package js connects Go objects to JavaScript. It is a small API over
// QuickJS, translated to Go. README.md has the ownership rules.
package js

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

const (
	defaultMemory = 512 << 20
	firstGC       = 1 << 20
)

var (
	// ErrBusy means that the runtime is in use, by this or another goroutine.
	ErrBusy = errors.New("js: runtime in use")
	// ErrClosed means that the runtime was closed.
	ErrClosed = errors.New("js: runtime closed")
	// ErrBroken means that the engine itself failed. Only Close is left.
	ErrBroken = errors.New("js: engine failure")
	// ErrInterrupted means that the context of Do ended while a script ran.
	ErrInterrupted = errors.New("js: interrupted")
)

// usageError is a mistake by the host, such as using a value too late. Do
// returns it as an error.
type usageError string

func (e usageError) Error() string { return "js: " + string(e) }

// Options configure a runtime. The zero value works.
type Options struct {
	// Budget shares a heap limit with other runtimes.
	Budget *Budget
	// OnClose releases host resources after the last turn.
	OnClose func()
	// MemoryLimit bounds the JavaScript heap in bytes. The default is 512 MiB.
	// Memory of Go objects does not count.
	MemoryLimit int64
	// StackLimit bounds recursion, in stack slots of the translated C code. A
	// script call takes one to nine. The default is that of libquickjs.
	StackLimit int
	// Loader finds modules. Without it every import fails.
	Loader Loader
	// OnError gets errors that no script caught. The realm may be nil.
	OnError func(*Realm, error)
	// OnRejection gets promises that were rejected without a handler, after
	// the microtask checkpoint, and again if a handler is added later.
	OnRejection func(*Realm, Rejection)
	// OnPanic gets panics of host functions. The script sees a plain error.
	OnPanic func(value any, stack []byte)
	// StressGC collects garbage at every function call and loop iteration of
	// scripts. It is for tests of packages with wrapped objects.
	StressGC bool
}

// Runtime is one JavaScript engine instance with its own heap. One goroutine
// at a time may use it, through Do. Everything else in this package except
// Loop.Post and similar documented methods must run inside Do.
type Runtime struct {
	opt  Options
	mu   sync.Mutex // held during Do
	ctx  context.Context
	tls  *libc.TLS
	rt   uintptr
	base uintptr // context without globals, alive until Close
	heap *cHeap
	id   uintptr

	closing        atomic.Bool
	turn           atomic.Pointer[turn] // the running Do
	closed, broken bool
	pollGC         bool // collect at every poll
	depth          int  // host functions on the stack
	inJobs         bool
	collecting     bool

	scopes  []scope
	scopeID uint64

	realms   map[uintptr]*Realm // by JSContext
	globals  map[uintptr]*cell  // by global object
	released []uintptr          // contexts to free at the end of Do

	cells    []*cell
	freeCell []int
	wrappers map[any]*cell
	roots    map[*slot]struct{}
	newRefs  int // since Go last looked for unused ones

	funcs   []hostFunc
	funcIDs map[funcKey]int32

	wellKnown map[string]raw

	rejected  []*rejection
	rejecting map[uintptr]*rejection // the unhandled ones, by promise
	ordinary  bool                   // exotic lookups find nothing
	jobs      map[int32]func() error
	jobID     int32

	external   map[uintptr]any // what external buffers hold, by number
	externalID uintptr

	dropMu  sync.Mutex
	dropped []*slot // refs that Go no longer uses
}

// turn is one run of Do.
type turn struct {
	stop atomic.Int64 // when scripts had to stop, by the clock of started, or 0
}

var started = time.Now()

func (t *turn) interrupt() { t.stop.CompareAndSwap(0, max(int64(time.Since(started)), 1)) }

// Overdue tells how long ago the running Do had to stop, because its context
// ended or Close was called. It is 0 if no Do runs or it need not stop. It may
// be called from any goroutine.
//
// Scripts stop soon after that moment, but some built-in functions do not. See
// README.md. If this passes a few seconds, the goroutine is lost and only the
// end of the process stops it.
func (r *Runtime) Overdue() time.Duration {
	if t := r.turn.Load(); t != nil {
		if at := t.stop.Load(); at != 0 {
			return max(time.Since(started)-time.Duration(at), 1) // clocks can be coarse
		}
	}
	return 0
}

// scope holds the references that Values made inside it own.
type scope struct {
	id   uint64
	vals []raw
}

var classIDs struct {
	sync.Once
	plain, exotic uint32
}

var mallocFuncs = sync.OnceValue(func() uintptr {
	// This table is shared by all runtimes and lives as long as the process.
	t := libc.NewTLS()
	p := libc.Xcalloc(t, 1, libc.Tsize_t(unsafe.Sizeof(q.TJSMallocFunctions{})))
	*at[q.TJSMallocFunctions](p) = q.TJSMallocFunctions{
		Fjs_malloc:             callback(heapMalloc),
		Fjs_free:               callback(heapFree),
		Fjs_realloc:            callback(heapRealloc),
		Fjs_malloc_usable_size: callback(heapUsable),
	}
	return p
})

// New creates a runtime without realms.
func New(opt Options) (*Runtime, error) {
	if opt.MemoryLimit <= 0 {
		opt.MemoryLimit = defaultMemory
	}
	r := &Runtime{
		opt: opt, tls: libc.NewTLS(), id: heapID.Add(1),
		heap:   &cHeap{budget: opt.Budget, limit: uintptr(opt.MemoryLimit), due: firstGC},
		realms: map[uintptr]*Realm{}, globals: map[uintptr]*cell{},
		wrappers: map[any]*cell{}, roots: map[*slot]struct{}{},
		wellKnown: map[string]raw{},
		funcIDs:   map[funcKey]int32{}, jobs: map[int32]func() error{},
		rejecting: map[uintptr]*rejection{}, external: map[uintptr]any{},
	}
	r.scopeID = uint64(r.id) << 40 // so no other runtime accepts its values
	r.heap.onDue = r.pollSoon
	r.pollGC = opt.StressGC
	heaps.Store(r.id, r.heap)
	if !r.setup() {
		r.discard()
		return nil, errors.New("js: no memory for a runtime")
	}
	return r, nil
}

func (r *Runtime) setup() bool {
	t := r.tls
	r.rt = q.XJS_NewRuntime2(t, mallocFuncs(), r.id)
	if r.rt == 0 {
		return false
	}
	runtimes.Store(r.rt, r)
	// Collections are started here, because Go's edges must be added first.
	q.XJS_SetGCThreshold(t, r.rt, math.MaxUint64)
	if r.opt.StackLimit > 0 {
		q.XJS_SetMaxStackSize(t, r.rt, q.Tsize_t(r.opt.StackLimit))
	}
	q.XJS_SetInterruptHandler(t, r.rt, callback(onInterrupt), 0)
	q.XJS_SetHostPromiseRejectionTracker(t, r.rt, callback(onRejection), 0)
	q.XJS_SetModuleLoaderFunc2(t, r.rt, callback(resolveModule), callback(loadModule), callback(checkAttributes), 0)
	q.XJS_SetCanBlock(t, r.rt, 0)
	r.base = q.XJS_NewContextRaw(t, r.rt)
	return r.base != 0 && r.registerClasses()
}

// Do runs f with exclusive use of the runtime. Scripts stop with
// ErrInterrupted once ctx ends. Values made in f are invalid after it.
func (r *Runtime) Do(ctx context.Context, f func() error) (err error) {
	if !r.mu.TryLock() {
		return ErrBusy
	}
	defer func() {
		r.mu.Unlock()
		r.tryDiscard() // Close may have come in between
	}()
	switch {
	case r.closing.Load():
		return ErrClosed
	case r.broken:
		return ErrBroken
	}
	r.ctx = ctx
	run := &turn{}
	r.turn.Store(run)
	defer r.turn.Store(nil)
	defer context.AfterFunc(ctx, run.interrupt)()
	if r.closing.Load() {
		run.interrupt() // Close came before it could see this run
	}
	// The engine has faults after a failed allocation. Panic, so that it ends in
	// ErrBroken and not the process.
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	r.heap.full = false
	r.drainDropped()
	r.push()
	defer func() {
		p := recover()
		if p != nil {
			if e, ok := p.(usageError); ok && !r.broken {
				err, p = e, nil
			} else if r.broken || fromEngine() {
				err, p = fmt.Errorf("%w: %v", ErrBroken, p), nil
				r.broken = true
			}
		}
		if !r.broken {
			r.finish()
		}
		r.ctx = nil
		if p != nil {
			panic(p) // the host's own
		}
	}()
	return f()
}

func (r *Runtime) finish() {
	r.depth, r.inJobs, r.collecting = 0, false, false
	if q.XJS_HasException(r.tls, r.base) != 0 {
		r.dropException()
	}
	for len(r.scopes) > 0 {
		r.pop()
	}
	for _, ctx := range r.released {
		if rl := r.realms[ctx]; rl != nil {
			rl.held = false
		}
		q.XJS_FreeContext(r.tls, ctx)
	}
	r.released = r.released[:0]
	if r.heap.want {
		r.collect()
	} else {
		r.heap.due = min(r.heap.due, r.nextGC())
	}
}

// Close frees the whole heap at once. It runs no script and no engine code, so
// it is safe after an interrupt, an out-of-memory error or ErrBroken. If Do is
// running, on this or another goroutine, Close interrupts its script and the
// heap goes when Do ends.
func (r *Runtime) Close() {
	r.closing.Store(true)
	if t := r.turn.Load(); t != nil {
		t.interrupt()
	}
	r.tryDiscard()
}

func (r *Runtime) tryDiscard() {
	if r.closing.Load() && r.mu.TryLock() {
		defer r.mu.Unlock()
		if !r.closed {
			r.discard()
		}
	}
}

func (r *Runtime) discard() {
	r.closed = true
	if r.rt != 0 {
		runtimes.Delete(r.rt)
	}
	r.heap.mem.Close()
	if r.heap.budget != nil {
		r.heap.budget.used.Add(-r.heap.charged)
	}
	if r.opt.OnClose != nil {
		r.opt.OnClose()
	}
	heaps.Delete(r.id)
	r.tls.Close()
	for _, c := range r.cells {
		if c != nil {
			c.drop()
		}
	}
	for _, rl := range r.realms {
		rl.dead = true
	}
	r.dropMu.Lock()
	r.dropped, r.rt = nil, 0
	r.dropMu.Unlock()
	r.freeCell, r.funcIDs = nil, nil
	r.cells, r.wrappers, r.roots, r.realms, r.globals = nil, nil, nil, nil, nil
	r.scopes, r.funcs, r.jobs, r.rejected, r.external = nil, nil, nil, nil, nil
}

// check panics unless the runtime may run engine code now.
func (r *Runtime) check() {
	switch {
	case r.broken:
		panic(usageError("use after an engine failure"))
	case len(r.scopes) == 0:
		panic(usageError("use outside Do"))
	case r.collecting:
		panic(usageError("use during garbage collection"))
	}
}

func (r *Runtime) push() {
	r.scopeID++
	r.scopes = append(r.scopes, scope{id: r.scopeID})
}

func (r *Runtime) pop() {
	last := len(r.scopes) - 1
	vals := r.scopes[last].vals
	r.scopes[last] = scope{}
	r.scopes = r.scopes[:last]
	for _, v := range vals {
		r.free(v)
	}
}

// Scope runs f and then frees the Values made in it. Use it in long loops. The
// value of an Exception that f returns stays valid.
func (r *Runtime) Scope(f func() error) (err error) {
	r.check()
	r.push()
	defer func() {
		var e *Exception
		if !r.broken && errors.As(err, &e) && e.r == r && r.valid(e.Value) {
			e.Value = r.Escape(e.Value)
		}
		if !r.broken {
			r.pop()
		}
	}()
	return f()
}

// InScript tells whether a script is below the caller on the stack.
func (r *Runtime) InScript() bool { return r.depth > 0 }

// Interrupted tells whether scripts have to stop, because the context of the
// current Do has ended or the runtime is closing.
func (r *Runtime) Interrupted() bool {
	return r.closing.Load() || r.ctx != nil && r.ctx.Err() != nil
}

// Context is the context of the current Do.
func (r *Runtime) Context() context.Context { return r.ctx }

// onInterrupt is called often while a script runs. It is also the place where
// garbage is collected.
func onInterrupt(t *libc.TLS, rt, _ uintptr) int32 {
	r := byRT(rt)
	if r.heap.want || r.pollGC {
		r.collect()
	}
	if r.pollGC {
		r.pollSoon()
	}
	if r.Interrupted() {
		return 1
	}
	return 0
}

// pollSoon makes every realm call onInterrupt at its next call or loop.
func (r *Runtime) pollSoon() {
	for ctx := range r.realms {
		at[q.TJSContext](ctx).Finterrupt_counter = 1
	}
}

func byRT(rt uintptr) *Runtime {
	r, _ := runtimes.Load(rt)
	return r.(*Runtime)
}

func byContext(ctx uintptr) (*Runtime, *Realm) {
	r := byRT(at[q.TJSContext](ctx).Frt)
	return r, r.realms[ctx]
}

// Stats describe the memory in use.
type Stats struct {
	Heap     int64 // bytes of the JavaScript heap
	Limit    int64
	Wrappers int // live wrappers of Go objects
}

// Stats must be called inside Do.
func (r *Runtime) Stats() Stats {
	r.check()
	return Stats{Heap: r.used(), Limit: r.opt.MemoryLimit, Wrappers: len(r.wrappers)}
}

func (r *Runtime) used() int64 {
	return int64(at[q.TJSRuntime](r.rt).Fmalloc_ctx.Fmalloc_state.Fmalloc_size)
}

func (r *Runtime) report(rl *Realm, err error) {
	if r.opt.OnError != nil {
		r.opt.OnError(rl, err)
	}
}

func (r *Runtime) reportPanic(p any) {
	if r.opt.OnPanic != nil {
		r.opt.OnPanic(p, debug.Stack())
	}
}
