package wasm

import (
	"encoding/binary"
	"fmt"
	"slices"
	"unicode/utf8"
)

// valType is a value type in its binary form.
type valType byte

const (
	i32       valType = 0x7f
	i64       valType = 0x7e
	f32       valType = 0x7d
	f64       valType = 0x7c
	v128      valType = 0x7b
	funcref   valType = 0x70
	externref valType = 0x6f
)

func (v valType) isRef() bool { return v == funcref || v == externref }

func (v valType) String() string {
	return map[valType]string{i32: "i32", i64: "i64", f32: "f32", f64: "f64", v128: "v128", funcref: "funcref", externref: "externref"}[v]
}

type funcType struct{ params, results []valType }

func (f funcType) equal(g funcType) bool {
	return slices.Equal(f.params, g.params) && slices.Equal(f.results, g.results)
}

func (f funcType) has(v valType) bool {
	return slices.Contains(f.params, v) || slices.Contains(f.results, v)
}

// kind is the kind of an import or export in its binary form.
type kind byte

const (
	kindFunc kind = iota
	kindTable
	kindMemory
	kindGlobal
)

func (k kind) String() string { return [...]string{"function", "table", "memory", "global"}[k] }

type limits struct {
	min, max uint32
	hasMax   bool
}

// external is the type of an import or of an entry of an index space.
type external struct {
	kind    kind
	typ     uint32  // of a function
	val     valType // of a global or of the elements of a table
	mutable bool
	limits  limits
}

type importDesc struct {
	module, name string
	external
}

type exportDesc struct {
	name  string
	kind  kind
	index uint32
}

type customSection struct {
	name string
	data []byte
}

// binModule is a decoded module and the version of it that wazero gets.
type binModule struct {
	types                    []funcType
	imports                  []importDesc
	exports                  []exportDesc
	funcs                    []uint32 // types, imports first; so are the others
	tables, memories, global []external
	start                    int // -1 if there is none
	custom                   []customSection
	declared                 []uint32 // functions that references may exist of
	externs                  bool     // may hold externref values
	grows                    bool     // has a table.grow

	code []byte // the rewritten module
	// hooks is the index of the added table, or -1. Its slots are listed at
	// rewrite.
	hooks int
}

func (m *binModule) funcType(i uint32) funcType { return m.types[m.funcs[i]] }

// imported counts the imports of a kind.
func (m *binModule) imported(k kind) int {
	n := 0
	for _, i := range m.imports {
		if i.kind == k {
			n++
		}
	}
	return n
}

// The limits of the major browsers, except for those that Options has and
// where noted.
const (
	maxTypes        = 1_000_000
	maxImports      = 100_000
	maxExports      = 100_000
	maxGlobals      = 1_000_000
	maxSegments     = 100_000
	maxElements     = 2_000_000 // in all segments; browsers have 10,000,000
	maxTables       = 100
	maxTableSize    = 10_000_000 // also for all tables of a module together
	maxParams       = 1000
	maxLocals       = 50_000
	maxModuleLocals = 5_000_000 // browsers have no such limit
	maxPages        = 65536
)

// invalid is thrown inside the decoder and caught by decode.
type invalid struct{ message string }

func (e *invalid) Error() string { return e.message }

func failf(format string, args ...any) { panic(&invalid{fmt.Sprintf(format, args...)}) }

// reader reads one section, or a part of it.
type reader struct {
	b   []byte
	pos int
}

func (r *reader) left() int { return len(r.b) - r.pos }

func (r *reader) byte() byte {
	if r.pos >= len(r.b) {
		failf("unexpected end")
	}
	r.pos++
	return r.b[r.pos-1]
}

func (r *reader) take(n uint32) []byte {
	if uint64(n) > uint64(r.left()) {
		failf("unexpected end")
	}
	r.pos += int(n)
	return r.b[r.pos-int(n) : r.pos]
}

func (r *reader) u32() uint32 {
	var x uint32
	for shift := 0; ; shift += 7 {
		c := r.byte()
		if shift == 28 && c > 0x0f {
			failf("integer too large")
		}
		x |= uint32(c&0x7f) << shift
		if c < 0x80 {
			return x
		}
	}
}

// skipInt skips a signed integer. wazero checks its bits.
func (r *reader) skipInt(bytes int) {
	for range bytes {
		if r.byte() < 0x80 {
			return
		}
	}
	failf("integer too long")
}

// count reads the length of a list whose items take at least one byte each. No
// list can then make a decoder allocate much more than the module's own size.
func (r *reader) count(limit int, what string) int {
	n := r.u32()
	if n > uint32(limit) {
		failf("%d %s, more than the limit of %d", n, what, limit)
	}
	if int(n) > r.left() {
		failf("unexpected end")
	}
	return int(n)
}

func (r *reader) name() string {
	s := r.take(r.u32())
	if !utf8.Valid(s) {
		failf("a name is not UTF-8")
	}
	return string(s)
}

func (r *reader) valType() valType {
	v := valType(r.byte())
	if v < v128 && !v.isRef() || v > i32 {
		failf("invalid or unsupported value type %#x", byte(v))
	}
	return v
}

func (r *reader) refType() valType {
	v := r.valType()
	if !v.isRef() {
		failf("%v is not a reference type", v)
	}
	return v
}

func (r *reader) valTypes() []valType {
	vs := make([]valType, r.count(maxParams, "values in a function type"))
	for i := range vs {
		vs[i] = r.valType()
	}
	return vs
}

func (r *reader) limits(max uint32, what string) (l limits) {
	switch flag := r.byte(); flag {
	case 0, 1:
		l.min = r.u32()
		if l.hasMax = flag == 1; l.hasMax {
			l.max = r.u32()
		}
	default:
		failf("invalid or unsupported limits %#x", flag)
	}
	if l.min > max {
		failf("initial %s size %d, more than the limit of %d", what, l.min, max)
	}
	if l.hasMax && l.max < l.min {
		failf("maximum %s size below the initial size", what)
	}
	return l
}

func (r *reader) table() external {
	return external{kind: kindTable, val: r.refType(), limits: r.limits(maxTableSize, "table")}
}

func (r *reader) memory() external {
	e := external{kind: kindMemory, limits: r.limits(maxPages, "memory")}
	if e.limits.max > maxPages {
		failf("maximum memory size above %d pages", maxPages)
	}
	return e
}

func (r *reader) global() external {
	e := external{kind: kindGlobal, val: r.valType()}
	switch m := r.byte(); m {
	case 0, 1:
		e.mutable = m == 1
	default:
		failf("invalid mutability %#x", m)
	}
	return e
}

// decoder holds what the sections need from each other.
type decoder struct {
	*binModule
	opt      *Options
	sections [14][]byte
	present  [14]bool

	refs     map[uint32]bool // functions that ref.func may name
	segments int             // of elements
	locals   int
	elems    int
	cost     int64 // of compiling, beyond that of small functions
}

// decode checks the structure and the limits of a module and rewrites it.
// wazero checks everything else, when it compiles the result.
func decode(b []byte, opt *Options) (m *binModule, err error) {
	defer func() {
		if p := recover(); p != nil {
			e, ok := p.(*invalid)
			if !ok {
				panic(p)
			}
			m, err = nil, e
		}
	}()
	if len(b) > opt.MaxModule {
		failf("the module has %d bytes, more than the limit of %d", len(b), opt.MaxModule)
	}
	d := &decoder{binModule: &binModule{start: -1, hooks: -1}, opt: opt, refs: map[uint32]bool{}}
	d.split(b)
	d.read()
	d.rewrite()
	d.declared = sortedKeys(d.refs)
	for _, t := range d.types {
		d.externs = d.externs || t.has(externref)
	}
	for _, x := range slices.Concat(d.tables, d.global) {
		d.externs = d.externs || x.val == externref
	}
	return d.binModule, nil
}

const header = "\x00asm\x01\x00\x00\x00"

// The sections by number.
const (
	secCustom = iota
	secType
	secImport
	secFunction
	secTable
	secMemory
	secGlobal
	secExport
	secStart
	secElement
	secCode
	secData
	secDataCount
)

// order is the order of the sections in a module.
var order = [...]int{secType, secImport, secFunction, secTable, secMemory, secGlobal, secExport, secStart, secElement, secDataCount, secCode, secData}

func (d *decoder) split(b []byte) {
	r := &reader{b: b}
	if string(b[:min(8, len(b))]) != header {
		failf("no WebAssembly module of version 1")
	}
	r.pos = 8
	next := 0
	for r.left() > 0 {
		id := int(r.byte())
		body := r.take(r.u32())
		if id == secCustom {
			c := &reader{b: body}
			d.custom = append(d.custom, customSection{c.name(), body[c.pos:]})
			continue
		}
		i := slices.Index(order[:], id)
		if i < 0 {
			failf("invalid or unsupported section %d", id)
		}
		if i < next {
			failf("section %d is repeated or out of order", id)
		}
		next = i + 1
		d.sections[id], d.present[id] = body, true
	}
}

// each calls f for every item of the list in a section.
func (d *decoder) each(id, limit int, what string, f func(r *reader, i int)) {
	if !d.present[id] {
		return
	}
	r := &reader{b: d.sections[id]}
	for i := range r.count(limit, what) {
		f(r, i)
	}
	if r.left() > 0 {
		failf("section %d is longer than its contents", id)
	}
}

func (d *decoder) read() {
	d.each(secType, maxTypes, "types", func(r *reader, _ int) {
		if b := r.byte(); b != 0x60 {
			failf("invalid or unsupported type %#x", b)
		}
		d.types = append(d.types, funcType{r.valTypes(), r.valTypes()})
	})
	d.each(secImport, maxImports, "imports", func(r *reader, _ int) {
		i := importDesc{module: r.name(), name: r.name()}
		switch k := kind(r.byte()); k {
		case kindFunc:
			i.typ = d.typeIndex(r)
			d.funcs = append(d.funcs, i.typ)
		case kindTable:
			i.external = r.table()
			d.tables = append(d.tables, i.external)
		case kindMemory:
			i.external = r.memory()
			d.memories = append(d.memories, i.external)
		case kindGlobal:
			i.external = r.global()
			d.global = append(d.global, i.external)
		default:
			failf("invalid or unsupported import %#x", byte(k))
		}
		d.imports = append(d.imports, i)
	})
	d.each(secFunction, d.opt.MaxFunctions, "functions", func(r *reader, _ int) {
		d.funcs = append(d.funcs, d.typeIndex(r))
	})
	total := uint64(0)
	d.each(secTable, maxTables, "tables", func(r *reader, _ int) {
		t := r.table()
		if total += uint64(t.limits.min); total > maxTableSize {
			failf("the tables are larger than the limit of %d", maxTableSize)
		}
		d.tables = append(d.tables, t)
	})
	d.each(secMemory, 1, "memories", func(r *reader, _ int) { d.memories = append(d.memories, r.memory()) })
	if len(d.memories) > 1 {
		failf("more than one memory")
	}
	d.each(secGlobal, maxGlobals, "globals", func(r *reader, _ int) {
		g := r.global()
		d.constant(r) // may use the globals before this one
		d.global = append(d.global, g)
	})
	names := map[string]bool{}
	d.each(secExport, maxExports, "exports", func(r *reader, _ int) {
		e := exportDesc{r.name(), kind(r.byte()), r.u32()}
		if names[e.name] {
			failf("the export %q is repeated", e.name)
		}
		names[e.name] = true
		if e.kind > kindGlobal {
			failf("invalid or unsupported export %#x", byte(e.kind))
		}
		if int(e.index) >= [...]int{len(d.funcs), len(d.tables), len(d.memories), len(d.global)}[e.kind] {
			failf("the export %q names an unknown %v", e.name, e.kind)
		}
		if e.kind == kindFunc {
			d.refs[e.index] = true
		}
		d.exports = append(d.exports, e)
	})
	if d.present[secStart] {
		r := &reader{b: d.sections[secStart]}
		i := d.funcIndex(r)
		if r.left() > 0 {
			failf("section %d is longer than its contents", secStart)
		}
		if t := d.funcType(i); len(t.params)+len(t.results) > 0 {
			failf("the start function has parameters or results")
		}
		d.start = int(i)
	}
	d.each(secElement, maxSegments, "element segments", d.element)
	d.each(secData, maxSegments, "data segments", func(r *reader, _ int) {
		switch flag := r.u32(); flag {
		case 2:
			r.u32()
			fallthrough
		case 0:
			d.constant(r)
		case 1:
		default:
			failf("invalid data segment %d", flag)
		}
		r.take(r.u32())
	})
}

func (d *decoder) typeIndex(r *reader) uint32 {
	i := r.u32()
	if int(i) >= len(d.types) {
		failf("unknown type %d", i)
	}
	return i
}

func (d *decoder) funcIndex(r *reader) uint32 {
	i := r.u32()
	if int(i) >= len(d.funcs) {
		failf("unknown function %d", i)
	}
	return i
}

func (d *decoder) element(r *reader, _ int) {
	d.segments++
	flag := r.u32()
	if flag > 7 {
		failf("invalid element segment %d", flag)
	}
	passive, explicit, exprs := flag&1 != 0, flag&2 != 0, flag&4 != 0
	if !passive {
		if explicit {
			if i := r.u32(); int(i) >= len(d.tables) {
				failf("unknown table %d", i)
			}
		}
		d.constant(r)
	}
	if passive || explicit {
		if exprs {
			r.refType()
		} else if r.byte() != 0 {
			failf("invalid element kind")
		}
	}
	n := r.count(maxElements, "elements")
	if d.elems += n; d.elems > maxElements {
		failf("more than %d elements", maxElements)
	}
	for range n {
		if exprs {
			d.constant(r)
		} else {
			d.refs[d.funcIndex(r)] = true
		}
	}
}

// constant skips a constant expression.
func (d *decoder) constant(r *reader) {
	for {
		switch op := r.byte(); op {
		case 0x0b:
			return
		case 0x41:
			r.skipInt(5)
		case 0x42:
			r.skipInt(10)
		case 0x43:
			r.take(4)
		case 0x44:
			r.take(8)
		case 0x23:
			if i := r.u32(); int(i) >= len(d.global) {
				failf("unknown global %d", i)
			}
		case 0xd0:
			r.refType()
		case 0xd2:
			d.refs[d.funcIndex(r)] = true
		case 0xfd:
			if r.u32() != 12 {
				failf("a constant expression has another instruction")
			}
			r.take(16)
		case 0x6a, 0x6b, 0x6c, 0x7c, 0x7d, 0x7e:
		default:
			failf("a constant expression has the instruction %#x", op)
		}
	}
}

// writer builds a module.
type writer struct{ b []byte }

func (w *writer) raw(b ...byte)  { w.b = append(w.b, b...) }
func (w *writer) u32(n uint32)   { w.b = binary.AppendUvarint(w.b, uint64(n)) }
func (w *writer) str(s string)   { w.u32(uint32(len(s))); w.b = append(w.b, s...) }
func (w *writer) bytes(b []byte) { w.u32(uint32(len(b))); w.b = append(w.b, b...) }

func (w *writer) i32Const(n int32) {
	w.raw(0x41)
	for {
		c := byte(n & 0x7f)
		if n >>= 7; n == 0 && c&0x40 == 0 || n == -1 && c&0x40 != 0 {
			w.raw(c)
			return
		}
		w.raw(c | 0x80)
	}
}

func (w *writer) limits(l limits) {
	if !l.hasMax {
		w.raw(0)
		w.u32(l.min)
		return
	}
	w.raw(1)
	w.u32(l.min)
	w.u32(l.max)
}

func (w *writer) external(e external) {
	switch e.kind {
	case kindFunc:
		w.u32(e.typ)
	case kindTable:
		w.raw(byte(e.val))
		w.limits(e.limits)
	case kindMemory:
		w.limits(e.limits)
	case kindGlobal:
		w.raw(byte(e.val), map[bool]byte{true: 1}[e.mutable])
	}
}

func (w *writer) section(id int, body []byte) {
	w.raw(byte(id))
	w.bytes(body)
}
