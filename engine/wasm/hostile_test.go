package wasm

import (
	"context"
	"errors"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/js"
)

// TestInvalid has modules that must not compile, first of all those that try to
// reach what the rewriting adds.
func TestInvalid(t *testing.T) {
	void := func(f func(m *mod, void int)) []byte {
		m := &mod{}
		v := m.typ("", "")
		f(m, v)
		return m.bytes()
	}
	body := func(code string) []byte { return void(func(m *mod, v int) { m.fn(v, code) }) }
	big := &mod{}
	big.fn(big.typ("", ""), "00"+strings.Repeat("024003400b0b", 6000)+strings.Repeat("0240", 21000)+strings.Repeat("0b", 21000))
	cases := []struct {
		name, want string
		b          []byte
	}{
		{"empty", "version", nil},
		{"header", "version", []byte("\x00asm\x02\x00\x00\x00")},
		{"the fuel is written", "unknown global 0", body("00 4101 2400")},
		{"the fuel is read", "unknown global 0", body("00 2300 1a")},
		{"the hooks are read", "unknown table 0", body("00 4100 2500 1a")},
		{"the hooks are called", "unknown table 0", body("00 4100 110000")},
		{"the hooks are copied", "unknown table 0", body("00 4100 4100 4100 fc0e0000")},
		{"the hooks grow", "unknown table 0", body("00 d070 4101 fc0f00 1a")},
		{"the hooks are filled", "unknown table 0", body("00 4100 d070 4101 fc1100")},
		{"the hooks' segment is dropped", "unknown element segment 0", body("00 fc0d00")},
		{"the hooks' segment is read", "unknown element segment 0", void(func(m *mod, v int) { m.add(secTable, "7000 01"); m.fn(v, "00 4100 4100 4100 fc0c0000") })},
		{"the hooks' type", "unknown type 1", body("00 4100 110100")},
		{"the added type", "unknown type 1", body("00 0201 0b")},
		{"the added type of a function", "unknown type 1", void(func(m *mod, v int) { m.fn(1, "00") })},
		{"the added local", "unknown local 0", body("00 2000 1a")},
		{"the added local of a function with others", "unknown local 2", body("01027f 2002 1a")},
		{"the fuel is exported", "unknown global", void(func(m *mod, v int) { m.fn(v, "00"); m.export("x", kindGlobal, 0) })},
		{"the hooks are exported", "unknown table", void(func(m *mod, v int) { m.fn(v, "00"); m.export("x", kindTable, 0) })},
		{"a segment fills the hooks", "unknown table 0", void(func(m *mod, v int) { m.fn(v, "00"); m.add(secElement, "02 00 4100 0b 00 01 00") })},
		{"a global starts with the fuel", "unknown global 0", void(func(m *mod, v int) { m.fn(v, "00"); m.add(secGlobal, "7f00 2300 0b") })},
		{"undeclared reference", "undeclared reference", body("00 d200 1a")},
		{"unknown function", "unknown function 1", body("00 1001")},
		{"stack", "", body("00 1a")},
		{"types", "", body("00 4200 0440 0b")},
		{"many locals", "locals", body("01 d186037f")},
		{"very many locals", "locals", body("02 ffffffff0f7f ffffffff0f7f")},
		{"count beyond the end", "unexpected end", []byte(header + "\x01\x05\xff\xff\x0f\x60\x00")},
		{"huge count", "limit", []byte(header + "\x01\x05\xff\xff\xff\xff\x0f")},
		{"huge table", "limit", void(func(m *mod, v int) { m.add(secTable, "7000 81ade204") })},
		{"huge tables", "limit", void(func(m *mod, v int) { m.add(secTable, "7000 80ade204"); m.add(secTable, "7000 01") })},
		{"huge memory", "limit", void(func(m *mod, v int) { m.add(secMemory, "00 818004") })},
		{"two memories", "memories", void(func(m *mod, v int) { m.add(secMemory, "00 01"); m.add(secMemory, "00 01") })},
		{"shared memory", "unsupported", void(func(m *mod, v int) { m.add(secMemory, "03 01 01") })},
		{"threads", "unsupported", body("00 fe0300")},
		{"tail call", "unsupported", body("00 1200")},
		{"exceptions", "unsupported", body("00 0a")},
		{"order", "out of order", []byte(header + "\x03\x01\x00\x01\x01\x00")},
		{"repeated export", "repeated", void(func(m *mod, v int) { m.fn(v, "00"); m.export("x", kindFunc, 0); m.export("x", kindFunc, 0) })},
		{"start with parameters", "start", void(func(m *mod, v int) { m.fn(m.typ("7f", ""), "00"); m.add(secStart, "00") })},
		{"too complex", "too complex", big.bytes()},
	}
	p := newPage(t, Options{})
	if p.e.opt.Interpreter {
		cases = cases[:len(cases)-1]
	}
	p.run(helpers)
	for _, c := range cases {
		p.module("b", c.b)
		got := p.run(`caught(() => new WebAssembly.Module(b))`)
		if !strings.HasPrefix(got, "CompileError: ") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %s", c.name, got)
		}
		if c.name != "too complex" {
			p.want(`WebAssembly.validate(b)`, "false")
		}
	}
	p.module("b", make([]byte, 100))
	small := newPage(t, Options{MaxModule: 99, MaxFunctions: 1})
	small.run(helpers)
	small.module("b", make([]byte, 100))
	small.want(`caught(() => new WebAssembly.Module(b))`, "CompileError: the module has 100 bytes, more than the limit of 99")
	small.module("b", void(func(m *mod, v int) { m.fn(v, "00"); m.fn(v, "00") }))
	small.want(`caught(() => new WebAssembly.Module(b))`, "CompileError: 2 functions, more than the limit of 1")
}

// endless are functions that run for a very long time.
func endless() []byte {
	m := &mod{}
	void := m.typ("", "")
	one := m.typ("7f", "7f")
	m.add(secTable, "7000 02")
	m.add(secMemory, "00 8002") // 16 MiB
	fn := func(name, body string, typ int) { m.export(name, kindFunc, m.fn(typ, body)) }
	fn("loop", "00 0340 0c00 0b", void)
	fn("count", "01017f 0340 2000 4101 6a 2200 0d00 0b 0c00", void) // counts through 2^32, then again
	fn("fib", "00 2000 4102 48 047f 2000 05 2000 4101 6b 1002 2000 4102 6b 1002 6a 0b", one)
	fn("fill", "00 0340 4100 4101 4180808008 fc0b00 0c00 0b", void)
	fn("copy", "00 0340 4100 4101 41ffffff07 fc0a0000 0c00 0b", void)
	fn("grow", "00 0340 4101 4000 1a 0c00 0b", void)
	fn("growTable", "00 0340 d070 41e807 fc0f00 1a 0c00 0b", void)
	fn("pages", "00 0340 41ffff03 4000 1a 0c00 0b", void)
	fn("trap", "00 00", void)
	fn("ok", "00 2000", one)
	return m.bytes()
}

func TestDeadline(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		opt.MaxMemory = 64 << 20
		p := newPage(t, opt)
		p.run(helpers)
		p.module("b", endless())
		p.run(`var x = make(b).exports; 0`)
		for _, name := range []string{"loop", "count", "fib", "fill", "copy", "grow", "growTable", "pages"} {
			const limit = 50 * time.Millisecond
			ctx, stop := context.WithTimeout(context.Background(), limit)
			start := time.Now()
			err := p.rt.Do(ctx, func() error {
				_, err := p.rl.Eval("", `try { x.`+name+`(100) } catch {} finally { 1 }`)
				return err
			})
			took := time.Since(start)
			stop()
			if !errors.Is(err, js.ErrInterrupted) {
				t.Errorf("%s: %v", name, err)
			}
			if took > 5*time.Second*raceFactor {
				t.Errorf("%s stopped after %v", name, took)
			}
			t.Logf("%s: %v", name, took-limit)
			p.want(`x.ok(5)`, "5") // still usable
		}
	})
}

var raceFactor = map[bool]time.Duration{false: 1, true: 5}[raceEnabled]

func TestTrap(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		p.run(helpers)
		m := &mod{}
		void, div := m.typ("", ""), m.typ("7f7f", "7f")
		m.imp("e", "f", kindFunc, u(void))
		m.add(secTable, "7000 02")
		m.add(secMemory, "00 01")
		for name, body := range map[string]string{"unreachable": "00 00", "load": "00 417f 2d0000 1a", "call": "00 4101 110000", "table": "00 4105 2500 1a", "host": "00 1000"} {
			m.export(name, kindFunc, 1+m.fn(void, body))
		}
		m.export("div", kindFunc, 1+m.fn(div, "00 2000 2001 6d"))
		p.module("b", m.bytes())
		p.run(`var thrown = {}, x = make(b, {e: {f() { throw thrown }}}).exports; 0`)
		for name, want := range map[string]string{"unreachable": "unreachable", "load": "out of bounds memory access", "call": "invalid table access",
			"table": "invalid table access", "div": "integer divide by zero"} {
			p.want(`caught(() => x.`+name+`(1, 0)) + x.div(6, 3)`, "RuntimeError: "+want+"2")
		}
		p.want(`try { x.host() } catch (e) { e === thrown && x.div(6, 3) }`, "2")
	})
}

func TestRecursion(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		p.run(helpers)
		m := &mod{}
		void := m.typ("", "")
		m.imp("e", "f", kindFunc, u(void))
		m.export("self", kindFunc, 1+m.fn(void, "00 1001"))
		m.export("host", kindFunc, 1+m.fn(void, "00 1000"))
		m.export("deep", kindFunc, 1+m.fn(m.typ("7f", ""), "00 2000 0440 2000 4101 6b 1003 05 1000 0b"))
		p.module("b", m.bytes())
		const full = "RangeError: Maximum call stack size exceeded"
		p.run(`var n = 0, f = () => {}, x = make(b, {e: {f: () => f()}}).exports; 0`)
		p.want(`caught(() => x.self())`, full)
		p.want(`f = () => { n++; x.host() }; caught(() => x.host())`, full)
		p.want(`n > 50 && n <= 1000`, "true")
		// Each level has a large stack of its own.
		p.want(`n = 0; f = () => { n++; x.deep(1000) }; caught(() => x.deep(1000))`, full)
		p.want(`n > 10`, "true")
		p.want(`n = 0; f = () => { n++; try { x.deep(1000) } finally { if (n < 200) x.deep(1000) } }; caught(() => x.deep(1000))`, full)
		// The stack of scripts comes on top.
		p.want(`n = 0; const r = () => r(); let last; f = () => { n++; try { x.deep(1900) } catch (e) { last = caught(r) } }; x.deep(1900); last`, "InternalError: stack overflow")
		p.want(`f = () => {}; x.host()`, "undefined")
	})
}

// TestInterrupts stops a page at random points, also inside of the API.
func TestInterrupts(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		p.run(helpers)
		p.module("b", endless())
		p.run(`var x = make(b).exports; function work() {
			for (;;) {
				const t = new WebAssembly.Table({element: "externref", initial: 5}, {}), m = new WebAssembly.Memory({initial: 1})
				const y = make(b).exports
				y.fib(12); m.grow(1); new Uint8Array(m.buffer).fill(1); t.set(1, y.fib); y.ok({valueOf: () => x.fib(5)})
				WebAssembly.instantiate(b); WebAssembly.compile(b)
			}
		} 0`)
		n := 60
		if raceEnabled {
			n = 10
		}
		r := rand.New(rand.NewPCG(1, 2))
		for range n {
			ctx, stop := context.WithTimeout(context.Background(), time.Duration(r.IntN(20_000))*time.Microsecond)
			err := p.rt.Do(ctx, func() error { _, err := p.rl.Eval("", `work()`); return err })
			stop()
			if !errors.Is(err, js.ErrInterrupted) && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			if p.e.busy != 0 || p.e.depth != 0 || p.e.running != nil || p.e.pending != nil {
				t.Fatal("the engine is not idle")
			}
		}
		p.want(`x.fib(10)`, "55")
		p.settle()
	})
}

// TestLeaks makes many instances and expects their memory back.
func TestLeaks(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		opt.MaxMemory = 256 << 20 // of about 1.2 GiB
		p := newPage(t, opt)
		p.run(helpers)
		p.module("b", endless())
		n := "80"
		if raceEnabled {
			n = "30"
		}
		p.want(`var keep; for (let i = 0; i < `+n+`; i++) {
			const t = new WebAssembly.Table({element: "anyfunc", initial: 1000}), e = new WebAssembly.Table({element: "externref", initial: 1}, {})
			const x = make(b).exports, m = new WebAssembly.Memory({initial: 10})
			t.set(0, x.ok); e.set(0, {x, t, m}); m.buffer.x = t; keep = m.buffer
			if (t.get(0)(3) !== 3) throw 1
		} "done"`, "done")
		p.run(`keep = 0`)
		p.do(func() error {
			if !p.e.reclaim(func() bool { return p.e.memory.used.Load() < 40<<20 }) {
				t.Errorf("%d MiB are left", p.e.memory.used.Load()>>20)
			}
			// All but the last few have gone, except where a cycle goes through
			// an externref table.
			t.Logf("%d wrappers, %d MiB", p.rt.Stats().Wrappers, p.e.memory.used.Load()>>20)
			return nil
		})
		// Handles are used again.
		p.want(`var e = new WebAssembly.Table({element: "externref", initial: 1}); for (let i = 0; i < 10000; i++) e.set(0, {i}); e.get(0).i`, "9999")
		if n := len(p.e.externs); n > 5000 {
			t.Errorf("%d handles", n)
		}
		before := runtime.NumGoroutine()
		p.run(`for (let i = 0; i < 20; i++) WebAssembly.compile(b); 0`)
		p.settle()
		time.Sleep(20 * time.Millisecond)
		if n := runtime.NumGoroutine(); n > before+2 {
			t.Errorf("%d goroutines more", n-before)
		}
	})
}
