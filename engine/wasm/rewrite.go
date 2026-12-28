package wasm

import "strconv"

// The rewritten module differs from the original in these ways:
//
//   - Import number i has the module name i and the name "x", so each import
//     can come from an object of its own.
//   - Custom sections and the start function are gone. The start function runs
//     after the instance has its JavaScript objects.
//   - There is one more table, the hooks. Slot 0 holds a host function without
//     parameters, the tick. Slot 1 holds function 0. It is empty if an element
//     segment before it did not fit, which wazero does not report. The others
//     hold the functions that ref.func names in code.
//   - There is one more global, the fuel. Every function entry and every loop
//     iteration takes some. When it runs out, the code calls the tick, which
//     ends the call if the script has to stop. Instructions that work on many
//     bytes take fuel by the size.
//   - ref.func reads the hooks. In wazero's compiler each execution of ref.func
//     allocates memory that is not freed before the instance is.
const (
	slotTick = iota
	slotMark
	slotRefs
)

// fullTank is the fuel between two ticks. A unit is an iteration of a small
// loop. Ticks are then a few milliseconds apart at most.
const fullTank = 1 << 16

const importName = "x"

func (d *decoder) rewrite() {
	w := &writer{b: []byte(header)}
	var code []byte
	refs := []uint32{0} // from slotMark on
	local := len(d.funcs) - d.imported(kindFunc)
	if len(d.funcs) > 0 {
		d.hooks = len(d.tables)
		code, refs = d.functions(local, refs)
	} else if d.present[secCode] && d.sections[secCode][0] != 0 {
		failf("code without functions")
	}
	extended := func(id int, extra func(w *writer)) {
		if d.hooks < 0 {
			if d.present[id] {
				w.section(id, d.sections[id])
			}
			return
		}
		r := &reader{b: d.sections[id]}
		n := uint32(0)
		if d.present[id] {
			n = r.u32()
		}
		var s writer
		s.u32(n + 1)
		s.raw(r.b[r.pos:]...)
		extra(&s)
		w.section(id, s.b)
	}
	for _, id := range order {
		switch id {
		case secType:
			extended(id, func(w *writer) { w.raw(0x60, 0, 0) })
		case secImport:
			var s writer
			s.u32(uint32(len(d.imports)))
			for i, imp := range d.imports {
				s.str(strconv.Itoa(i))
				s.str(importName)
				s.raw(byte(imp.kind))
				s.external(imp.external)
			}
			w.section(id, s.b)
		case secTable:
			extended(id, func(w *writer) {
				n := uint32(slotMark + len(refs))
				w.external(external{kind: kindTable, val: funcref, limits: limits{n, n, true}})
			})
		case secGlobal:
			extended(id, func(w *writer) {
				w.external(external{kind: kindGlobal, val: i32, mutable: true})
				w.i32Const(fullTank)
				w.raw(0x0b)
			})
		case secElement:
			extended(id, func(w *writer) {
				w.u32(2)
				w.u32(uint32(d.hooks))
				w.i32Const(slotMark)
				w.raw(0x0b, 0)
				w.u32(uint32(len(refs)))
				for _, f := range refs {
					w.u32(f)
				}
			})
		case secCode:
			if code != nil {
				w.section(id, code)
			}
		case secStart:
		default:
			if d.present[id] {
				w.section(id, d.sections[id])
			}
		}
	}
	d.code = w.b
}

// functions rewrites the code section.
func (d *decoder) functions(local int, refs []uint32) ([]byte, []uint32) {
	n := 0
	var w writer
	slots := map[uint32]uint32{}
	d.each(secCode, d.opt.MaxFunctions, "function bodies", func(r *reader, i int) {
		if i == 0 {
			w.u32(uint32(local))
		}
		if n++; n > local {
			failf("more code than functions")
		}
		f := &function{decoder: d, slots: slots, listed: refs, typ: d.funcType(uint32(len(d.funcs) - local + i))}
		f.r.b = r.take(r.u32())
		f.rewrite()
		refs = f.listed
		w.bytes(f.w.b)
	})
	if n != local {
		failf("%d functions with %d bodies", local, n)
	}
	return w.b, refs
}

type function struct {
	*decoder
	r      reader
	w      writer
	from   int // what is copied up to
	typ    funcType
	slots  map[uint32]uint32
	listed []uint32

	size    uint32 // the added local
	nlocals uint32
	charge  uint32
	blocks  int64
}

// insert starts an insertion before the byte at pos.
func (f *function) insert(pos int) {
	f.w.raw(f.r.b[f.from:pos]...)
	f.from = pos
}

func (f *function) rewrite() {
	r := &f.r
	groups := r.count(maxLocals, "groups of locals")
	start := r.pos
	n := uint64(len(f.typ.params))
	for range groups {
		c := r.u32()
		r.valType()
		if n += uint64(c); n > maxLocals {
			failf("a function has more than %d locals", maxLocals)
		}
	}
	if f.locals += int(n); f.locals > maxModuleLocals {
		failf("the functions have more than %d locals", maxModuleLocals)
	}
	f.nlocals, f.size = uint32(n), uint32(n)
	f.w.u32(uint32(groups + 1))
	f.from = start
	f.insert(r.pos)
	f.w.raw(1, byte(i32))
	// Going by the size of the function overstates small loops in large
	// functions. A tick costs less than 100 ns, so that does not matter.
	f.charge = min(1+uint32(r.left()>>8), fullTank)
	f.burn(f.charge)
	for r.left() > 0 {
		if f.opt.Context != nil && f.opt.Context.Err() != nil {
			failf("compilation interrupted")
		}
		f.instruction()
	}
	f.insert(len(r.b))
	if !f.opt.Interpreter {
		f.budget()
	}
}

// budget bounds the time and memory that wazero's compiler needs. Both grow with
// the square of the number of blocks and with their product with the number of
// locals. A unit is about 30 ns on a fast machine in the worst case.
func (f *function) budget() {
	const free = 4e6 // functions of normal size, which stay far below the worst case
	cost := f.blocks*f.blocks + 64*f.blocks*int64(f.nlocals)
	if cost > f.opt.MaxComplexity {
		failf("a function is too complex: %d blocks, %d locals", f.blocks, f.nlocals)
	}
	if f.cost += max(cost-free, 0); f.cost > 3*f.opt.MaxComplexity {
		failf("the functions are too complex")
	}
}

// burn writes code that takes n units of fuel and calls the tick when none is
// left. It leaves the operand stack alone.
func (f *function) burn(n uint32) {
	w := &f.w
	f.fuel(0x23)
	w.i32Const(int32(n))
	w.raw(0x6b)
	f.check()
}

func (f *function) fuel(op byte) { f.w.raw(op); f.w.u32(uint32(len(f.global))) }

// check stores the number on the operand stack as the fuel that is left.
func (f *function) check() {
	w := &f.w
	f.blocks++
	w.raw(0x22)
	w.u32(f.size)
	f.fuel(0x24)
	w.raw(0x20)
	w.u32(f.size)
	w.raw(0x41, 0, 0x48, 0x04, 0x40, 0x41, slotTick) // if it is < 0
	w.raw(0x11)
	w.u32(uint32(len(f.types)))
	w.u32(uint32(f.hooks))
	w.i32Const(fullTank)
	f.fuel(0x24)
	w.raw(0x0b)
}

// burnSize takes fuel for the number on top of the operand stack.
func (f *function) burnSize(shift int32) {
	w := &f.w
	w.raw(0x22)
	w.u32(f.size)
	f.fuel(0x23)
	w.raw(0x20)
	w.u32(f.size)
	w.i32Const(shift)
	w.raw(0x76, 0x6b)
	f.check()
}

// instruction steps over one instruction. The indexes that the added items make
// valid must be refused here: a module that could write to the fuel would never
// stop.
func (f *function) instruction() {
	r := &f.r
	pos := r.pos
	switch op := r.byte(); {
	case op == 0x02 || op == 0x03 || op == 0x04: // block, loop, if
		f.blockType()
		f.blocks++
		if op == 0x03 {
			f.insert(r.pos)
			f.burn(f.charge)
		}
	case op == 0x05: // else
		f.blocks++
	case op == 0x0c, op == 0x0d: // br, br_if
		r.u32()
		f.blocks++
	case op == 0x0e: // br_table
		for range r.count(len(r.b), "branch targets") + 1 {
			r.u32()
		}
		f.blocks++
	case op == 0x10:
		f.funcIndex(r)
	case op == 0x11: // call_indirect
		f.typeIndex(r)
		f.table(r)
	case op == 0x1c: // select
		for range r.count(maxParams, "types") {
			r.valType()
		}
	case op >= 0x20 && op <= 0x22:
		if i := r.u32(); i >= f.nlocals {
			failf("unknown local %d", i)
		}
	case op == 0x23 || op == 0x24:
		if i := r.u32(); int(i) >= len(f.global) {
			failf("unknown global %d", i)
		}
	case op == 0x25 || op == 0x26:
		f.table(r)
	case op >= 0x28 && op <= 0x3e: // loads and stores
		r.u32()
		r.u32()
	case op == 0x3f || op == 0x40: // memory.size, memory.grow
		r.byte()
	case op == 0x41:
		r.skipInt(5)
	case op == 0x42:
		r.skipInt(10)
	case op == 0x43:
		r.take(4)
	case op == 0x44:
		r.take(8)
	case op == 0xd0:
		r.refType()
	case op == 0xd2:
		f.refFunc(pos)
	case op == 0xfc:
		f.bulk(pos)
	case op == 0xfd:
		f.vector()
	case op <= 0x01, op == 0x0b, op == 0x0f, op == 0x1a, op == 0x1b, op >= 0x45 && op <= 0xc4, op == 0xd1:
	default:
		failf("invalid or unsupported instruction %#x", op)
	}
}

func (f *function) blockType() {
	switch c := f.r.b[min(f.r.pos, len(f.r.b)-1)]; {
	case c == 0x40:
		f.r.byte()
	case c&0xc0 == 0x40: // a negative number of one byte
		f.r.valType()
	default:
		f.typeIndex(&f.r)
	}
}

func (f *function) table(r *reader) {
	if i := r.u32(); int(i) >= len(f.tables) {
		failf("unknown table %d", i)
	}
}

func (f *function) segment(r *reader) {
	if i := r.u32(); int(i) >= f.segments {
		failf("unknown element segment %d", i)
	}
}

func (f *function) refFunc(pos int) {
	i := f.funcIndex(&f.r)
	if !f.decoder.refs[i] {
		failf("undeclared reference to function %d", i)
	}
	slot, ok := f.slots[i]
	if !ok {
		slot = uint32(slotMark + len(f.listed))
		f.slots[i] = slot
		f.listed = append(f.listed, i)
	}
	f.insert(pos)
	f.from = f.r.pos
	f.w.i32Const(int32(slot))
	f.w.raw(0x25)
	f.w.u32(uint32(f.hooks))
}

func (f *function) bulk(pos int) {
	r := &f.r
	switch op := r.u32(); op {
	case 0, 1, 2, 3, 4, 5, 6, 7: // saturating conversions
	case 8, 10, 11: // memory.init, copy, fill
		r.u32()
		if op != 11 {
			r.u32()
		}
		f.insert(pos)
		f.burnSize(8)
	case 12, 14, 15, 17: // table.init, copy, grow, fill
		if op == 12 {
			f.segment(r)
		} else if op == 14 {
			f.table(r)
		}
		f.table(r)
		f.grows = f.grows || op == 15
		f.insert(pos)
		f.burnSize(5)
	case 9: // data.drop
		r.u32()
	case 13: // elem.drop
		f.segment(r)
	case 16:
		f.table(r)
	default:
		failf("invalid or unsupported instruction 0xfc %d", op)
	}
}

func (f *function) vector() {
	r := &f.r
	switch op := r.u32(); {
	case op <= 11, op == 92, op == 93: // loads and stores
		r.u32()
		r.u32()
	case op == 12, op == 13: // a constant, shuffle
		r.take(16)
	case op >= 21 && op <= 34: // lanes
		r.byte()
	case op >= 84 && op <= 91: // loads and stores of lanes
		r.u32()
		r.u32()
		r.byte()
	case op > 255:
		failf("invalid or unsupported instruction 0xfd %d", op)
	}
}
