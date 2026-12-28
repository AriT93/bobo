package wasm

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"weak"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/AriT93/bobo/engine/js"
)

// Module is the Go side of a WebAssembly.Module.
type Module struct {
	*binModule
	compiled wazero.CompiledModule
}

// build decodes and compiles a module. It may run on any goroutine, one at a
// time.
func (e *Engine) build(b []byte) (m *Module, err error) {
	select {
	case e.compiling <- struct{}{}:
	case <-e.opt.Context.Done():
		return nil, js.ErrInterrupted
	}
	defer e.jobs.begin()()
	defer func() {
		<-e.compiling
		if p := recover(); p != nil {
			// A failure of wazero's compiler. It holds nothing of ours.
			m, err = nil, compileError(fmt.Sprintf("the compiler failed: %v", p))
		}
	}()
	bin, err := decode(b, &e.opt)
	if err != nil {
		return nil, compileError(err.Error())
	}
	c, err := e.runtime.CompileModule(e.opt.Context, bin.code)
	if err != nil {
		return nil, compileError(err.Error())
	}
	bin.code = nil
	m = &Module{bin, c}
	runtime.AddCleanup(m, func(c wazero.CompiledModule) { c.Close(context.Background()) }, c)
	return m, nil
}

// valid compiles a module with the interpreter, which is much faster.
func (e *Engine) valid(b []byte) bool {
	opt := e.opt
	opt.Interpreter = true
	bin, err := decode(b, &opt)
	if err != nil {
		return false
	}
	c, err := e.checker.CompileModule(e.opt.Context, bin.code)
	if err == nil {
		c.Close(context.Background())
	}
	return err == nil
}

// wait runs f on its own goroutine until it is done or the script has to stop.
// The worker context also stops decoding and reaches the compiler.
func wait[T any](e *Engine, f func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := f()
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-e.rt.Context().Done():
		var none T
		return none, js.ErrInterrupted
	}
}

// Instance is the Go side of a WebAssembly.Instance.
type Instance struct {
	e      *Engine
	rl     *js.Realm
	module *Module
	group  group
	n      *native

	// What it imports, and in the same order as the module's index spaces also
	// what it defines and has been asked for.
	imported []any // *Func, *Table, *Memory, *Global, or nil for a function of a script
	funcs    map[int]*Func
	tables   []*Table
	memory   *Memory
	globals  map[int]*Global

	codes map[uintptr]int // functions by funcKey.code
}

// TraceJS implements js.Tracer.
func (inst *Instance) TraceJS(t js.Trace) {
	t.Group(inst.group.find())
	for _, x := range inst.imported {
		if f, ok := x.(*Func); ok {
			t.Keep(f.inst)
		} else {
			t.Keep(x)
		}
	}
	for _, x := range inst.tables {
		t.Keep(x)
	}
	for _, x := range inst.globals {
		t.Keep(x)
	}
	t.Keep(inst.memory)
	if inst.module.externs {
		t.Keep(inst.e.hub)
	}
}

// prepare makes an instance and reads its imports. It runs scripts.
//
// The instance gets its wrapper before wazero sees it. From the moment wazero
// writes its functions to an imported table, something else may need it, even if
// the instantiation fails later.
func (e *Engine) prepare(rl *js.Realm, m *Module, imports js.Value) (*Instance, error) {
	if len(m.imports) > 0 && imports.IsUndefined() {
		return nil, js.TypeErrorf("the module needs an import object")
	}
	inst := &Instance{e: e, rl: rl, module: m, imported: make([]any, len(m.imports)),
		funcs: map[int]*Func{}, tables: make([]*Table, len(m.tables)), globals: map[int]*Global{}}
	if _, err := rl.Wrap(e.classes.instance, inst); err != nil {
		return nil, err
	}
	var funcs, tables, globals int
	for i, x := range m.imports {
		fail := func(format string, args ...any) error {
			return linkError(fmt.Sprintf("import %q %q: ", x.module, x.name) + fmt.Sprintf(format, args...))
		}
		err := e.rt.Scope(func() error {
			o, err := rl.Get(imports, x.module)
			if err != nil {
				return err
			}
			if !o.IsObject() {
				return js.TypeErrorf("import %q is not an object", x.module)
			}
			v, err := rl.Get(o, x.name)
			if err != nil {
				return err
			}
			got, _ := e.rt.Unwrap(v)
			switch x.kind {
			case kindFunc:
				t := m.types[x.typ]
				if f, ok := e.rt.FunctionData(v).(*Func); ok {
					if !f.typ.equal(t) {
						return fail("the function has another signature")
					}
					if t.has(funcref) {
						inst.group.join(&f.inst.group)
					}
					inst.imported[i], inst.funcs[funcs] = f, f
				} else if e.rt.IsCallable(v) {
					e.rt.SetCached(inst, "import"+index(funcs), v, nil)
				} else {
					return fail("not a function")
				}
				funcs++
			case kindTable:
				t, ok := got.(*Table)
				if !ok {
					return fail("not a WebAssembly.Table")
				}
				size := uint32(len(*elements(t.native())))
				if t.typ != x.val {
					return fail("the table has other elements")
				}
				if msg := x.limits.mismatch(size, t.max); msg != "" {
					return fail("%s", msg)
				}
				if t.typ == funcref {
					inst.group.join(&t.group)
				}
				inst.imported[i], inst.tables[tables] = t, t
				tables++
			case kindMemory:
				mem, ok := got.(*Memory)
				if !ok {
					return fail("not a WebAssembly.Memory")
				}
				if msg := x.limits.mismatch(uint32(mem.block.size/pageSize), mem.max); msg != "" {
					return fail("%s", msg)
				}
				inst.imported[i], inst.memory = mem, mem
			case kindGlobal:
				g, ok := got.(*Global)
				if ok {
					if g.typ != x.val || g.mutable != x.mutable {
						return fail("the global has another type")
					}
				} else {
					k := v.Kind()
					switch {
					case x.mutable:
						return fail("not a WebAssembly.Global")
					case x.val == i64 && k != js.KindBigInt, x.val == v128,
						!x.val.isRef() && x.val != i64 && k != js.KindNumber:
						return fail("not a value of type %v", x.val)
					}
					if x.val == funcref {
						if _, err := e.toFunc(v); err != nil {
							return fail("%v", err)
						}
					}
					if g, err = e.newGlobal(rl, x.external, v); err != nil {
						return err
					}
				}
				if g.typ == funcref {
					inst.group.join(&g.group)
				}
				inst.imported[i], inst.globals[globals] = g, g
				globals++
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return inst, nil
}

func (want limits) mismatch(size uint32, max *uint32) string {
	if size < want.min {
		return fmt.Sprintf("size %d is below the minimum of %d", size, want.min)
	}
	if want.hasMax && (max == nil || *max > want.max) {
		return fmt.Sprintf("its maximum is missing or above %d", want.max)
	}
	return ""
}

// start creates the instance in wazero, runs the start function and makes the
// exports.
func (inst *Instance) start() error {
	e, m := inst.e, inst.module
	defer e.enter()()
	from := make([]api.Module, len(m.imports))
	var scripts []funcType // the functions of scripts
	var at []int
	funcs := 0
	for i, x := range m.imports {
		switch o := inst.imported[i].(type) {
		case nil:
			scripts, at = append(scripts, m.types[x.typ]), append(at, funcs)
		case *Func:
			from[i] = o.provide()
		case *Table:
			from[i] = o.n.provide(kindTable, o.index)
		case *Memory:
			from[i] = o.n.provide(kindMemory, 0)
		case *Global:
			from[i] = o.n.provide(kindGlobal, o.index)
		}
		if x.kind == kindFunc {
			funcs++
		}
	}
	var host *native
	var compiledHost wazero.CompiledModule
	if len(scripts) > 0 {
		self := weak.Make(inst)
		var err error
		host, compiledHost, err = e.hostModule(scripts, func(i int, stack []uint64) {
			if err := self.Value().callImport(at[i], stack); err != nil {
				e.unwind(err)
			}
		})
		if err != nil {
			return err
		}
		e.registerInstance(host.address(), inst)
		e.registerInstance(host.source(), inst)
		n := uint32(0)
		for i, x := range m.imports {
			if x.kind == kindFunc && from[i] == nil {
				from[i] = host.provide(kindFunc, n)
				n++
			}
		}
	}
	var mem *block
	if own := m.imported(kindMemory); own < len(m.memories) {
		l := m.memories[own].limits
		if mem = e.memoryBlock(l); mem == nil {
			return rangeError("could not allocate memory")
		}
	}
	n, err := e.instantiate(m.compiled, from, mem)
	runtime.KeepAlive(m)
	if err != nil {
		if host != nil {
			host.close()
			compiledHost.Close(context.Background())
		}
		return runtimeError(firstLine(err))
	}
	n.host, n.compiledHost = host, compiledHost
	inst.n = n
	e.watch(n)
	e.registerInstance(n.address(), inst)
	if m.externs {
		e.natives = append(e.natives, weak.Make(n))
	}
	if !inst.capTables() {
		return rangeError("could not allocate the tables")
	}
	if m.hooks >= 0 {
		hooks := *elements(n.table(m.hooks))
		if hooks[slotMark] == 0 {
			return runtimeError("out of bounds table access")
		}
		hooks[slotTick] = e.tickRef
	}
	e.allocated(int64(len(m.funcs))*32 + inst.n.bytes.Load())
	if m.start >= 0 {
		if err := inst.fn(m.start).invoke(nil); err != nil {
			return err
		}
	}
	return inst.export()
}

func (e *Engine) memoryBlock(l limits) *block {
	max := uint32(maxPages)
	if l.hasMax {
		max = l.max
	}
	b := e.newBlock(max)
	if b == nil || b.Reallocate(uint64(l.min)*pageSize) == nil {
		return nil
	}
	return b
}

// capTables shares the limit of the sizes between the tables of the instance,
// and counts their memory.
func (inst *Instance) capTables() bool {
	m := inst.module
	first := m.imported(kindTable)
	own := m.tables[first:]
	left := uint32(maxTableSize)
	for _, t := range own {
		left -= t.limits.min
	}
	for i, t := range own {
		limit := t.limits.min + left/uint32(len(own))
		if max := tableMax(inst.n.table(first + i)); *max == nil || **max > limit {
			*max = &limit
		}
	}
	return inst.audit()
}

// audit counts the memory of the tables. Modules grow tables without asking.
func (inst *Instance) audit() bool {
	for _, t := range inst.tables {
		if t != nil && t.owner == nil {
			t.n.charge(t.e, 8*int64(cap(*elements(t.native()))))
		}
	}
	bytes := int64(0)
	for i := inst.module.imported(kindTable); i < len(inst.module.tables); i++ {
		bytes += 8 * int64(cap(*elements(inst.n.table(i))))
	}
	return inst.n.charge(inst.e, bytes)
}

// export makes the exports object.
func (inst *Instance) export() error {
	rl := inst.rl
	return inst.e.rt.Scope(func() error {
		o, err := rl.NewObject()
		if err != nil {
			return err
		}
		if err := rl.SetPrototype(o, js.Null); err != nil {
			return err
		}
		for _, x := range inst.module.exports {
			err := inst.e.rt.Scope(func() error {
				v, err := inst.object(rl, x)
				if err != nil {
					return err
				}
				key, err := rl.NewString(x.name)
				if err != nil {
					return err
				}
				return rl.Define(o, key, v, js.Enumerable)
			})
			if err != nil {
				return err
			}
		}
		if _, err := rl.Call(rl.Cached("wasm.freeze"), js.Undefined, o); err != nil {
			return err
		}
		inst.e.rt.SetCached(inst, "exports", o, nil)
		return nil
	})
}

// object returns the JavaScript object of an entry of an index space. There is
// one per entry, and an imported entry has the object it came from.
func (inst *Instance) object(rl *js.Realm, x exportDesc) (js.Value, error) {
	e, i := inst.e, int(x.index)
	switch x.kind {
	case kindFunc:
		return inst.fn(i).value(rl)
	case kindTable:
		t := inst.tables[i]
		if t == nil {
			t = &Table{e: e, n: inst.n, index: x.index, typ: inst.module.tables[i].val, owner: inst}
			if l := inst.module.tables[i].limits; l.hasMax {
				t.max = &l.max
			}
			if t.typ == funcref {
				t.group.join(&inst.group)
			}
			inst.tables[i] = t
		}
		return rl.Wrap(e.classes.table, t)
	case kindMemory:
		if inst.memory == nil {
			l := inst.module.memories[0].limits
			inst.memory = &Memory{e: e, n: inst.n, block: inst.n.block, owner: inst}
			if l.hasMax {
				inst.memory.max = &l.max
			}
			inst.memory.block.owner = weak.Make(inst.memory)
		}
		return rl.Wrap(e.classes.memory, inst.memory)
	}
	g := inst.globals[i]
	if g == nil {
		t := inst.module.global[i]
		g = &Global{e: e, n: inst.n, index: x.index, typ: t.val, mutable: t.mutable, owner: inst}
		if g.typ == funcref {
			g.group.join(&inst.group)
		}
		inst.globals[i] = g
	}
	return rl.Wrap(e.classes.global, g)
}

// Func is a function of an instance: one that the module defines, or one of a
// script that it imports. An imported WebAssembly function is the Func of the
// instance that it came from.
type Func struct {
	inst      *Instance
	index     int
	typ       funcType
	script    bool
	reference uintptr
	idle      []api.Function // each can run one call at a time
}

func (inst *Instance) fn(i int) *Func {
	f := inst.funcs[i]
	if f == nil {
		f = &Func{inst: inst, index: i, typ: inst.module.funcType(uint32(i)), script: i < inst.module.imported(kindFunc)}
		inst.funcs[i] = f
	}
	return f
}

// funcByCode finds a function that the module may take a reference of.
func (inst *Instance) funcByCode(code uintptr) *Func {
	if inst.codes == nil {
		inst.codes = map[uintptr]int{}
		for _, i := range inst.module.declared {
			if f := inst.fn(int(i)); f.inst == inst {
				inst.codes[inst.e.funcKey(f.ref()).code] = int(i)
			}
		}
	}
	return inst.fn(inst.codes[code])
}

// ref returns wazero's reference to the function. It is valid as long as the
// instance.
func (f *Func) ref() uintptr {
	if f.reference == 0 {
		f.reference = f.inst.n.engine.FunctionInstanceReference(uint32(f.index))
	}
	return f.reference
}

func (f *Func) provide() api.Module { return f.inst.n.provide(kindFunc, uint32(f.index)) }

// value returns the function object, the same each time.
func (f *Func) value(rl *js.Realm) (js.Value, error) {
	e := f.inst.e
	key := "func" + index(f.index)
	if v, _ := e.rt.Cached(f.inst, key); v.IsObject() {
		return v, nil
	}
	self, ok := e.rt.Wrapped(f.inst)
	if !ok {
		return js.Undefined, errors.New("wasm: the instance is gone")
	}
	v, err := rl.NewFunctionFor(f, index(f.index), len(f.typ.params), f.call, self)
	if err == nil {
		e.rt.SetCached(f.inst, key, v, nil)
	}
	return v, err
}

// call is a call by a script.
func (f *Func) call(c *js.Call) (js.Value, error) {
	e, rl := f.inst.e, c.Realm
	defer e.enter()()
	if f.typ.has(v128) {
		return js.Undefined, js.TypeErrorf("the function takes or returns a v128")
	}
	var few [8]uint64
	stack := few[:]
	if n := max(len(f.typ.params), len(f.typ.results)); n > len(few) {
		stack = make([]uint64, n)
	}
	for i, t := range f.typ.params {
		x, err := e.give(&f.inst.group, rl, c.Arg(i), t)
		if err != nil {
			return js.Undefined, err
		}
		stack[i] = x
	}
	if err := f.invoke(stack); err != nil {
		return js.Undefined, err
	}
	if len(f.typ.results) == 1 {
		return e.fromWasm(rl, stack[0], f.typ.results[0])
	}
	if len(f.typ.results) == 0 {
		return js.Undefined, nil
	}
	vs := make([]js.Value, len(f.typ.results))
	for i, t := range f.typ.results {
		var err error
		if vs[i], err = e.fromWasm(rl, stack[i], t); err != nil {
			return js.Undefined, err
		}
	}
	return rl.NewArray(vs...)
}

// give converts a value that an object of the group gets and may store.
func (e *Engine) give(g *group, rl *js.Realm, v js.Value, t valType) (uint64, error) {
	x, err := e.toWasm(rl, v, t)
	if t == funcref && err == nil && x != 0 {
		f, _ := e.toFunc(v)
		g.join(&f.inst.group)
	}
	return x, err
}

const (
	maxStacks = 128 << 20 // of all calls inside each other
	idleStack = 64 << 10
)

var errStack = rangeError("Maximum call stack size exceeded")

// invoke calls the function. The stack has the parameters and gets the results.
func (f *Func) invoke(stack []uint64) error {
	e := f.inst.e
	if f.script {
		return f.inst.callImport(f.index, stack)
	}
	if e.rt.Interrupted() {
		return js.ErrInterrupted
	}
	outer, held := e.running, e.stacks
	if outer != nil {
		held += stackSize(outer)
	}
	if e.depth >= e.opt.MaxDepth || held > maxStacks {
		return errStack
	}
	var fn api.Function
	if n := len(f.idle); n > 0 {
		fn, f.idle = f.idle[n-1], f.idle[:n-1]
	} else {
		fn = f.inst.n.engine.NewFunction(uint32(f.index))
	}
	before := e.stacks
	e.running, e.stacks = fn, held
	e.depth++
	err := fn.CallWithStack(context.Background(), stack)
	e.depth--
	e.running, e.stacks = outer, before
	if f.inst.module.grows {
		f.inst.audit()
	}
	runtime.KeepAlive(f)
	if err == nil {
		if stackSize(fn) <= idleStack {
			f.idle = append(f.idle, fn)
		}
		return nil
	}
	if errors.Is(err, errUnwind) {
		err, e.pending = e.pending, nil
		return err
	}
	text, _ := trapText(err)
	if text == "stack overflow" {
		return errStack
	}
	return runtimeError(text)
}

func firstLine(err error) string { text, _ := trapText(err); return text }

// callImport calls a function of a script for the module.
func (inst *Instance) callImport(i int, stack []uint64) error {
	e, rl, t := inst.e, inst.rl, inst.module.funcType(uint32(i))
	if t.has(v128) {
		return js.TypeErrorf("the function takes or returns a v128")
	}
	return e.rt.Contain(func() error {
		return e.rt.Scope(func() error {
			fn, _ := e.rt.Cached(inst, "import"+index(i))
			args := make([]js.Value, len(t.params))
			for i, p := range t.params {
				var err error
				if args[i], err = e.fromWasm(rl, stack[i], p); err != nil {
					return err
				}
			}
			v, err := rl.Call(fn, js.Undefined, args...)
			if err != nil {
				return err
			}
			switch len(t.results) {
			case 0:
			case 1:
				stack[0], err = e.give(&inst.group, rl, v, t.results[0])
			default:
				if !v.IsObject() {
					return js.TypeErrorf("the function did not return a list of %d values", len(t.results))
				}
				if v, err = rl.Call(rl.Cached("wasm.list"), js.Undefined, v); err != nil {
					return err
				}
				n, err := rl.Get(v, "length")
				if err != nil {
					return err
				}
				if n, _ := n.Float(); int(n) != len(t.results) {
					return js.TypeErrorf("the function returned %d values instead of %d", int(n), len(t.results))
				}
				for i, r := range t.results {
					x, err := rl.Get(v, i)
					if err != nil {
						return err
					}
					if stack[i], err = e.give(&inst.group, rl, x, r); err != nil {
						return err
					}
				}
			}
			return err
		})
	})
}

func sortedKeys(m map[uint32]bool) []uint32 {
	keys := make([]uint32, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
