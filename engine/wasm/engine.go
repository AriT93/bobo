// Package wasm gives scripts of engine/js the WebAssembly JavaScript API. It
// runs modules with wazero. README.md has the design and the ownership rules.
package wasm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	"github.com/AriT93/bobo/engine/js"
)

// Options configure an engine. The zero value works.
type Options struct {
	// Budget shares the memory limit between engines in a process.
	Budget *Budget
	// Context ends when the worker that owns this engine terminates.
	Context context.Context
	// Loop makes compile and instantiate work in the background. Without it
	// they compile at once, and only their promises settle later.
	Loop *js.Loop
	// Response reads the argument of compileStreaming and instantiateStreaming.
	// Without it those functions do not exist.
	Response func(rl *js.Realm, v js.Value) (*Response, error)

	// Interpreter selects wazero's interpreter. The default is its compiler,
	// where the platform has it. See README.md for the risk of each.
	Interpreter bool

	MaxModule    int   // bytes of a module; default 64 MiB
	MaxFunctions int   // functions of a module; default 200,000
	MaxMemory    int64 // bytes of all memories together; default 1 GiB
	MaxDepth     int   // calls into modules inside each other; default 1000, or 100 with the interpreter
	// MaxComplexity bounds the work of compiling one function. The default of
	// 400,000,000 is about 12 seconds of a fast processor in the worst case.
	MaxComplexity int64
}

// Response is what the streaming functions need from a Response object.
type Response struct {
	ContentType string // the header's value
	OK          bool   // the status is 200 to 299
	Body        io.Reader
}

// Engine runs the modules of one js.Runtime. All realms of the runtime share
// it, so they can exchange memories and functions. Everything happens inside
// Runtime.Do, except that modules may compile on a goroutine of their own.
type Engine struct {
	opt     Options
	rt      *js.Runtime
	runtime wazero.Runtime
	checker wazero.Runtime // an interpreter for validate, made on first use
	tick    *native
	tickRef uintptr

	classes   classes
	templates map[string]wazero.CompiledModule // of objects that scripts make

	compiling chan struct{} // held during a compilation
	jobs      jobs

	natives   []weak.Pointer[native]
	instances map[uintptr]weak.Pointer[Instance] // by funcKey.module
	pruneAt   int

	memory   *Budget
	failed   time.Time
	pressure int64 // allocated since the last forced collection

	pending error // the reason why host code unwinds a module
	busy    int   // entries of the API on the stack
	depth   int   // calls into modules on the stack
	stacks  int   // bytes of their stacks, except for the innermost
	running api.Function

	hub       *hub
	externs   []bool // handles in use
	free      []int
	fresh     []int // handles that the current entry has made
	nextSweep int
}

func (o *Options) defaults() {
	if o.Context == nil {
		o.Context = context.Background()
	}
	def := func(p *int, v int) {
		if *p <= 0 {
			*p = v
		}
	}
	def(&o.MaxModule, 64<<20)
	def(&o.MaxFunctions, 200_000)
	def(&o.MaxDepth, map[bool]int{false: 1000, true: 100}[o.Interpreter])
	if o.MaxMemory <= 0 {
		o.MaxMemory = 1 << 30
	}
	if o.MaxComplexity <= 0 {
		o.MaxComplexity = 400_000_000
	}
}

const features = api.CoreFeaturesV2 | experimental.CoreFeaturesExtendedConst

// creating guards the start of a runtime. wazero finds its own version then and
// keeps it in a variable without a lock, and workers start at the same time.
var creating sync.Mutex

func newRuntime(interpreter bool) wazero.Runtime {
	creating.Lock()
	defer creating.Unlock()
	c := wazero.NewRuntimeConfig()
	if interpreter {
		c = wazero.NewRuntimeConfigInterpreter()
	}
	return wazero.NewRuntimeWithConfig(context.Background(), c.WithCoreFeatures(features).WithDebugInfoEnabled(false))
}

// New makes the engine of a runtime.
func New(rt *js.Runtime, opt Options) (*Engine, error) {
	e := &Engine{rt: rt, runtime: newRuntime(opt.Interpreter),
		templates: map[string]wazero.CompiledModule{}, compiling: make(chan struct{}, 1),
		instances: map[uintptr]weak.Pointer[Instance]{}, pruneAt: 100, nextSweep: 1000}
	m, _, err := e.hostModule([]funcType{{}}, func(int, []uint64) {
		if rt.Interrupted() {
			e.unwind(js.ErrInterrupted)
		}
	})
	if err != nil {
		return nil, err
	}
	e.tick, e.tickRef = m, m.engine.FunctionInstanceReference(0)
	// wazero falls back to its interpreter where it has no compiler.
	opt.Interpreter = strings.HasPrefix(fmt.Sprintf("%T", m.engine), "*interpreter.")
	opt.defaults()
	e.opt = opt
	e.memory = opt.Budget
	if e.memory == nil {
		e.memory = NewBudget(opt.MaxMemory)
	}
	e.opt.MaxMemory = e.memory.limit
	e.classes = e.newClasses()
	return e, nil
}

// Close releases an engine after its last turn.
func (e *Engine) Close() {
	if e.checker != nil {
		e.checker.Close(context.Background())
	}
	e.runtime.Close(context.Background())
}

// hostModule makes a module of host functions. They get the number of the
// function and the parameters, and overwrite those with the results.
func (e *Engine) hostModule(types []funcType, call func(i int, stack []uint64)) (*native, wazero.CompiledModule, error) {
	ctx := context.Background()
	b := e.runtime.NewHostModuleBuilder("host")
	for i, t := range types {
		f := api.GoFunc(func(_ context.Context, stack []uint64) { call(i, stack) })
		b.NewFunctionBuilder().WithGoFunction(f, apiTypes(t.params), apiTypes(t.results)).Export(strconv.Itoa(i))
	}
	c, err := b.Compile(ctx)
	if err != nil {
		return nil, nil, err
	}
	n, err := e.instantiate(c, nil, nil)
	return n, c, err
}

func apiTypes(vs []valType) []api.ValueType {
	out := make([]api.ValueType, len(vs))
	for i, v := range vs {
		out[i] = api.ValueType(v)
	}
	return out
}

// template returns a module without code that defines and exports nothing but
// one object. Scripts make their memories, tables and globals with it.
func (e *Engine) template(x external) (wazero.CompiledModule, error) {
	w := &writer{b: []byte(header)}
	body := &writer{}
	body.u32(1)
	body.external(x)
	switch x.kind {
	case kindGlobal:
		switch x.val {
		case i32:
			body.raw(0x41, 0)
		case i64:
			body.raw(0x42, 0)
		case f32:
			body.raw(0x43, 0, 0, 0, 0)
		case f64:
			body.raw(0x44, 0, 0, 0, 0, 0, 0, 0, 0)
		default:
			body.raw(0xd0, byte(x.val))
		}
		body.raw(0x0b)
	}
	w.section(map[kind]int{kindTable: secTable, kindMemory: secMemory, kindGlobal: secGlobal}[x.kind], body.b)
	if x.kind == kindTable {
		w.section(secExport, []byte{1, 0, byte(kindTable), 0}) // wazero demands it for imports
	}
	if c := e.templates[string(w.b)]; c != nil {
		return c, nil
	}
	c, err := e.runtime.CompileModule(context.Background(), w.b)
	if err == nil {
		e.templates[string(w.b)] = c
	}
	return c, err
}

// enter begins an entry of the API that may hold references which the engine
// cannot see. The returned function ends it.
func (e *Engine) enter() func() {
	if e.busy == 0 {
		e.fresh = e.fresh[:0]
		if len(e.externs)-len(e.free) >= e.nextSweep {
			e.sweepExterns()
		}
	}
	e.busy++
	return func() { e.busy-- }
}

// watch arranges for an instance to be closed once Go has collected n. wazero
// lists all instances, so without this none would ever go. The cleanup runs on
// a goroutine of Go's, which wazero's locks allow.
func (e *Engine) watch(n *native) {
	usage := e.memory
	runtime.AddCleanup(n, func(n native) {
		usage.used.Add(-n.bytes.Load())
		if n.host != nil {
			n.host.close()
			n.compiledHost.Close(context.Background())
		}
		n.close()
	}, *n) // a copy, as a pointer would keep n alive
}

func (e *Engine) registerInstance(address uintptr, inst *Instance) {
	if len(e.instances) >= e.pruneAt {
		for k, w := range e.instances {
			if w.Value() == nil {
				delete(e.instances, k)
			}
		}
		e.pruneAt = 2*len(e.instances) + 100
	}
	e.instances[address] = weak.Make(inst)
}

// allocated counts memory that neither collector sees and collects garbage now
// and then. The wrapper of an instance is small for the JavaScript collector,
// however much memory the instance has.
func (e *Engine) allocated(bytes int64) {
	const step = 128 << 20
	if e.pressure += bytes + 64<<10; e.pressure > max(step, e.memory.used.Load()/2) {
		e.pressure = 0
		e.rt.Collect()
		runtime.GC()
	}
}

// reclaim collects all garbage and waits until enough says so, or until there
// is little hope.
func (e *Engine) reclaim(enough func() bool) bool {
	// The two collectors take turns: a table that is gone frees its handles,
	// those free an instance, and Go then frees what that held.
	for i := range 8 {
		if e.depth == 0 {
			e.sweepExterns()
		}
		e.rt.Collect()
		runtime.GC()
		time.Sleep(time.Duration(i) * time.Millisecond) // for the cleanups
		if enough() {
			return true
		}
	}
	return false
}

var errUnwind = errors.New("unwind")

// unwind leaves the running module. The call into it fails with err.
func (e *Engine) unwind(err error) {
	e.pending = err
	panic(errUnwind)
}

// group is a set of objects between which references to functions can move. wazero
// holds those as plain addresses, so all members have to live as long as the
// longest-lived one. The collector of engine/js sees to that: the wrappers of a
// group die together, and they hold the Go objects. Groups only grow.
type group struct{ parent *group }

func (g *group) find() *group {
	for g.parent != nil {
		if g.parent.parent != nil {
			g.parent = g.parent.parent
		}
		g = g.parent
	}
	return g
}

func (g *group) join(h *group) {
	if g, h = g.find(), h.find(); g != h {
		h.parent = g
	}
}

// hub owns the JavaScript values that modules hold as externref. A module sees
// a handle: the value's number plus one. The hub lives as long as any object of
// this package.
type hub struct{ _ int }

// extern returns the handle of a value. An object of this package that will
// hold it must have a wrapper already.
func (e *Engine) extern(rl *js.Realm, v js.Value) (uint64, error) {
	if v == js.Null {
		return 0, nil
	}
	if e.hub == nil {
		e.hub = &hub{}
	}
	if _, ok := e.rt.Wrapped(e.hub); !ok {
		if _, err := rl.Wrap(e.classes.hub, e.hub); err != nil {
			return 0, err
		}
		e.externs, e.free, e.fresh = nil, nil, nil
	}
	var i int
	if n := len(e.free); n > 0 {
		i = e.free[n-1]
		e.free = e.free[:n-1]
		e.externs[i] = true
	} else {
		i = len(e.externs)
		e.externs = append(e.externs, true)
	}
	e.fresh = append(e.fresh, i)
	e.rt.SetCached(e.hub, strconv.Itoa(i), v, nil)
	return uint64(i + 1), nil
}

func (e *Engine) fromExtern(h uint64) js.Value {
	if h == 0 {
		return js.Null
	}
	v, _ := e.rt.Cached(e.hub, strconv.FormatUint(h-1, 10))
	return v
}

// sweepExterns frees the handles that no table and no global holds and that are
// not fresh. No module may be running, as its stack could hold more.
func (e *Engine) sweepExterns() {
	used := make([]bool, len(e.externs))
	for _, i := range e.fresh {
		used[i] = true
	}
	mark := func(h uint64) {
		if h > 0 && h <= uint64(len(used)) {
			used[h-1] = true
		}
	}
	kept := e.natives[:0]
	for _, w := range e.natives {
		n := w.Value()
		if n == nil {
			continue
		}
		kept = append(kept, w)
		tables, globals := n.v.FieldByName("Tables"), n.v.FieldByName("Globals")
		for i := range tables.Len() {
			if valType(tables.Index(i).Elem().FieldByName("Type").Uint()) == externref {
				for _, h := range *elements(n.table(i)) {
					mark(uint64(h))
				}
			}
		}
		for i := range globals.Len() {
			if valType(globals.Index(i).Elem().FieldByName("Type").FieldByName("ValType").Uint()) == externref {
				lo, _ := n.global(i).Value()
				mark(lo)
			}
		}
	}
	clear(e.natives[len(kept):])
	e.natives = kept
	for i, in := range e.externs {
		if in && !used[i] {
			e.externs[i] = false
			e.free = append(e.free, i)
			e.rt.SetCached(e.hub, strconv.Itoa(i), js.Undefined, nil)
		}
	}
	e.nextSweep = max(1000, 2*(len(e.externs)-len(e.free)))
}
