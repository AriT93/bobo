package wasm

import (
	"weak"

	"github.com/AriT93/bobo/engine/js"
)

// Memory is the Go side of a WebAssembly.Memory. It is the memory of the
// instance n: one of a module, or one made for this object alone.
type Memory struct {
	e     *Engine
	n     *native
	block *block
	max   *uint32 // nil if it has none
	owner *Instance
}

// TraceJS implements js.Tracer.
func (m *Memory) TraceJS(t js.Trace) { t.Keep(m.owner) }

func (e *Engine) newMemory(l limits) (*Memory, error) {
	c, err := e.template(external{kind: kindMemory})
	if err != nil {
		return nil, err
	}
	b := e.memoryBlock(l)
	if b == nil {
		return nil, rangeError("could not allocate memory")
	}
	size := b.size
	b.size = 0 // the template starts empty
	n, err := e.instantiate(c, nil, b)
	b.size = size
	if err != nil {
		return nil, err
	}
	e.watch(n)
	m := &Memory{e: e, n: n, block: b}
	max := uint32(maxPages)
	if l.hasMax {
		m.max, max = &l.max, l.max
	}
	setMemoryMax(n, max)
	if _, ok := n.Memory().Grow(l.min); !ok {
		return nil, rangeError("could not allocate memory")
	}
	b.owner = weak.Make(m)
	e.allocated(int64(size))
	return m, nil
}

// buffer returns the ArrayBuffer over the memory, the same until it grows.
func (m *Memory) buffer(rl *js.Realm) (js.Value, error) {
	if v, _ := m.e.rt.Cached(m, "buffer"); v.IsObject() {
		return v, nil
	}
	v, err := rl.NewExternalBuffer(m.block.b[:m.block.size], m.block)
	if err == nil {
		m.e.rt.SetCached(m, "buffer", v, nil)
	}
	return v, err
}

// detach ends the use of the old buffer after the memory has grown.
func (m *Memory) detach() {
	if v, _ := m.e.rt.Cached(m, "buffer"); v.IsObject() {
		m.e.rt.DetachExternalBuffer(v)
		m.e.rt.SetCached(m, "buffer", js.Undefined, nil)
	}
}

func (m *Memory) grow(pages uint32) (uint32, error) {
	old, ok := m.n.Memory().Grow(pages)
	if !ok {
		return 0, rangeError("the memory cannot grow that much")
	}
	m.detach() // also when it grows by nothing
	return old, nil
}

// Table is the Go side of a WebAssembly.Table.
type Table struct {
	e     *Engine
	n     *native
	index uint32
	typ   valType
	max   *uint32 // nil if it has none; wazero's own is never above maxTableSize
	group group
	owner *Instance
}

// TraceJS implements js.Tracer.
func (t *Table) TraceJS(tr js.Trace) {
	tr.Group(t.group.find())
	tr.Keep(t.owner)
	if t.typ == externref {
		tr.Keep(t.e.hub)
	}
}

func (t *Table) native() nativeTable { return t.n.table(int(t.index)) }

func (e *Engine) newTable(rl *js.Realm, typ valType, l limits, init js.Value) (*Table, error) {
	c, err := e.template(external{kind: kindTable, val: typ})
	if err != nil {
		return nil, err
	}
	n, err := e.instantiate(c, nil, nil)
	if err != nil {
		return nil, err
	}
	e.watch(n)
	if typ == externref {
		e.natives = append(e.natives, weak.Make(n))
	}
	t := &Table{e: e, n: n, typ: typ}
	limit := uint32(maxTableSize)
	if l.hasMax {
		t.max, limit = &l.max, min(l.max, limit)
	}
	*tableMax(t.native()) = &limit
	if _, err := t.grow(rl, l.min, init); err != nil {
		return nil, err
	}
	e.allocated(8 * int64(l.min))
	return t, nil
}

func (t *Table) grow(rl *js.Realm, by uint32, init js.Value) (uint32, error) {
	x, err := t.e.give(&t.group, rl, init, t.typ)
	if err != nil {
		return 0, err
	}
	table := t.native()
	old := len(*elements(table))
	fail := rangeError("the table cannot grow that much")
	if int64(old)+int64(by) > maxTableSize {
		return 0, fail
	}
	if t.owner == nil && !t.n.charge(t.e, 8*int64(old+int(by))) {
		return 0, fail
	}
	if table.Grow(by, uintptr(x)) == ^uint32(0) {
		return 0, fail
	}
	return uint32(old), nil
}

// Global is the Go side of a WebAssembly.Global.
type Global struct {
	e       *Engine
	n       *native
	index   uint32
	typ     valType
	mutable bool
	group   group
	owner   *Instance
}

// TraceJS implements js.Tracer.
func (g *Global) TraceJS(t js.Trace) {
	t.Group(g.group.find())
	t.Keep(g.owner)
	if g.typ == externref {
		t.Keep(g.e.hub)
	}
}

func (e *Engine) newGlobal(rl *js.Realm, x external, v js.Value) (*Global, error) {
	c, err := e.template(external{kind: kindGlobal, val: x.val, mutable: x.mutable})
	if err != nil {
		return nil, err
	}
	g := &Global{e: e, typ: x.val, mutable: x.mutable}
	bits, err := e.give(&g.group, rl, v, x.val)
	if err != nil {
		return nil, err
	}
	if g.n, err = e.instantiate(c, nil, nil); err != nil {
		return nil, err
	}
	e.watch(g.n)
	if x.val == externref {
		e.natives = append(e.natives, weak.Make(g.n))
	}
	setConstant(g.n.global(0), bits, 0)
	return g, nil
}

func (g *Global) value(rl *js.Realm) (js.Value, error) {
	lo, _ := g.n.global(int(g.index)).Value()
	return g.e.fromWasm(rl, lo, g.typ)
}
