package wasm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/js"
)

// timeLimit is generous, as the CI machine is slow.
const timeLimit = 3 * time.Minute

type page struct {
	t  testing.TB
	rt *js.Runtime
	e  *Engine
	rl *js.Realm
	l  *js.Loop

	runs int
}

func newPage(t testing.TB, opt Options) *page { t.Helper(); return newPageGC(t, opt, false) }

// newPageGC can collect garbage all the time.
func newPageGC(t testing.TB, opt Options, stress bool) *page {
	t.Helper()
	p := makePage(t, opt, stress)
	t.Cleanup(p.rt.Close)
	return p
}

func makePage(t testing.TB, opt Options, stress bool) *page {
	t.Helper()
	rt, err := js.New(js.Options{StressGC: stress, OnPanic: func(v any, stack []byte) { t.Errorf("panic: %v\n%s", v, stack) }})
	if err != nil {
		t.Fatal(err)
	}
	p := &page{t: t, rt: rt, l: js.NewLoop(rt, js.LoopOptions{})}
	opt.Loop = p.l
	if p.e, err = New(rt, opt); err != nil {
		t.Fatal(err)
	}
	p.do(func() error {
		p.rl, err = rt.NewRealm()
		if err != nil {
			return err
		}
		gc := func(*js.Call) (js.Value, error) {
			p.e.allocated(1 << 40)
			return js.Undefined, nil
		}
		f, err := p.rl.NewFunction("gc", 0, gc)
		if err != nil {
			return err
		}
		if err := p.rl.Set(p.rl.Global(), "gc", f); err != nil {
			return err
		}
		return p.e.Install(p.rl)
	})
	return p
}

func (p *page) do(f func() error) {
	p.t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), timeLimit)
	defer stop()
	if err := p.rt.Do(ctx, f); err != nil {
		p.t.Fatal(err)
	}
}

// module makes the bytes of a module a global.
func (p *page) module(name string, b []byte) {
	p.t.Helper()
	p.do(func() error {
		v, err := p.rl.NewArrayBuffer(b)
		if err != nil {
			return err
		}
		return p.rl.Set(p.rl.Global(), name, v)
	})
}

// run gives the completion value of a script as text, or its error.
func (p *page) run(src string) (s string) {
	p.t.Helper()
	p.do(func() error {
		v, err := p.rl.Eval("", src)
		if err != nil {
			s = err.Error()
			return nil
		}
		s, err = p.rl.ToString(v)
		return err
	})
	return s
}

// brief runs a script that may take too long.
func (p *page) brief(src string) {
	ctx, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
	err := p.rt.Do(ctx, func() error { _, err := p.rl.Eval("", src); return err })
	if err != nil && !errors.Is(err, js.ErrInterrupted) && !errors.Is(err, context.DeadlineExceeded) {
		p.t.Error(err)
	}
}

func (p *page) want(src, want string) {
	p.t.Helper()
	if got := p.run(src); got != want {
		p.t.Errorf("%s\n gave %s\n want %s", src, got, want)
	}
}

// settle runs tasks until nothing is left to do.
func (p *page) settle() {
	p.t.Helper()
	p.do(p.rt.Checkpoint)
	ctx, stop := context.WithTimeout(context.Background(), timeLimit)
	defer stop()
	done := make(chan error, 1)
	run, end := context.WithCancel(ctx)
	go func() { done <- p.l.Run(run) }()
	if err := p.l.WaitSettled(ctx, 0, 0); err != nil {
		p.t.Error(err)
	}
	end()
	if err := <-done; !errors.Is(err, context.Canceled) {
		p.t.Error(err)
	}
}

// A builder for modules. Bodies and types are hexadecimal.
type mod struct{ s [13][]string }

func u(n int) string { var w writer; w.u32(uint32(n)); return hex.EncodeToString(w.b) }

func str(s string) string { return u(len(s)) + hex.EncodeToString([]byte(s)) }

func (m *mod) add(sec int, item string) int {
	m.s[sec] = append(m.s[sec], item)
	return len(m.s[sec]) - 1
}

// typ takes value types such as "7f7f".
func (m *mod) typ(params, results string) int {
	return m.add(secType, "60"+u(len(params)/2)+params+u(len(results)/2)+results)
}

func (m *mod) imp(module, name string, k kind, desc string) {
	m.add(secImport, str(module)+str(name)+u(int(k))+desc)
}

// fn adds a function. The body starts with the locals and lacks the end.
func (m *mod) fn(typ int, body string) int {
	m.add(secFunction, u(typ))
	body = strings.ReplaceAll(body, " ", "") + "0b"
	return m.add(secCode, u(len(body)/2)+body)
}

func (m *mod) export(name string, k kind, i int) { m.add(secExport, str(name)+u(int(k))+u(i)) }

func (m *mod) bytes() []byte {
	w := &writer{b: []byte(header)}
	for _, id := range order {
		if len(m.s[id]) == 0 {
			continue
		}
		s := strings.Join(m.s[id], "")
		if id != secStart && id != secDataCount {
			s = u(len(m.s[id])) + s
		}
		b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
		if err != nil {
			panic(fmt.Sprint(id, err, s))
		}
		w.section(id, b)
	}
	return w.b
}

// both runs a test with the compiler and with the interpreter.
func both(t *testing.T, f func(t *testing.T, opt Options)) {
	for _, interpreter := range []bool{false, true} {
		t.Run(map[bool]string{false: "compiler", true: "interpreter"}[interpreter], func(t *testing.T) {
			f(t, Options{Interpreter: interpreter})
		})
	}
}

const helpers = `
	const caught = f => { try { return f() } catch (e) { return e.constructor.name + ": " + e.message } }
	const make = (b, imports) => new WebAssembly.Instance(new WebAssembly.Module(b), imports)
	0`

// TestNative checks what native.go expects of wazero.
func TestNative(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		if p.e.opt.Interpreter != opt.Interpreter && runtime.GOARCH != "arm" {
			t.Skip("no compiler here")
		}
		// Everything a module can import and export, used from both sides.
		m := &mod{}
		void := m.typ("", "")
		get := m.typ("", "7f")
		set := m.typ("7f", "")
		cb := m.typ("7f7e7d7c706f", "7f7e7d7c706f")
		find := m.typ("7f", "70")
		m.imp("e", "f", kindFunc, u(cb))
		m.imp("e", "t", kindTable, "7000 02")
		m.imp("e", "m", kindMemory, "0001")
		m.imp("e", "g", kindGlobal, "7f01")
		m.imp("e", "c", kindGlobal, "7e00")
		m.add(secTable, "6f00 03")
		m.add(secGlobal, "7f01 4107 0b")
		m.add(secGlobal, "7e00 2301 0b") // the imported constant
		load := m.fn(get, "00 4100 2d0000") + 1
		store := m.fn(set, "00 4100 2000 3a0000") + 1
		getG := m.fn(get, "00 2300") + 1
		setG := m.fn(set, "00 2000 2400") + 1
		grow := m.fn(get, "00 4101 4000") + 1
		call := m.fn(cb, "00 2000 2001 2002 2003 2004 2005 1000") + 1
		ref := m.fn(find, "00 2000 2500") + 1
		self := m.fn(find, fmt.Sprintf("00 d2%s", u(load))) + 1
		_ = void
		for name, i := range map[string]int{"load": load, "store": store, "getG": getG, "setG": setG, "grow": grow, "call": call, "ref": ref, "self": self, "f": 0} {
			m.export(name, kindFunc, i)
		}
		m.export("t", kindTable, 0)
		m.export("x", kindTable, 1)
		m.export("m", kindMemory, 0)
		m.export("g", kindGlobal, 0)
		m.export("h", kindGlobal, 2)
		m.export("k", kindGlobal, 3)
		m.add(secElement, "00 4101 0b 01"+u(getG))
		m.add(secData, "00 4101 0b 03 616263")
		p.module("b", m.bytes())
		p.run(helpers)
		p.want(`
			var args, t = new WebAssembly.Table({element: "anyfunc", initial: 2}), m = new WebAssembly.Memory({initial: 1, maximum: 3}),
				g = new WebAssembly.Global({value: "i32", mutable: true}, 5), c = new WebAssembly.Global({value: "i64"}, 2n ** 40n)
			var i = make(b, {e: {t, m, g, c, f: (...a) => (args = a, [a[0] + 1, a[1] + 1n, a[2], a[3], a[4], a[5]])}}), x = i.exports
			;[x.t === t, x.m === m, x.g === g, x.h.value, x.k.value, x.x.length, t.length].join()`,
			"true,true,true,7,1099511627776,3,2")
		p.want(`new Uint8Array(m.buffer)[0] = 42; x.store(x.load() + 1); [new Uint8Array(m.buffer).slice(0, 4), x.load()].join()`, "43,97,98,99,43")
		p.want(`g.value = 9; let r = [x.getG()]; x.setG(11); r.push(g.value); r.join()`, "9,11")
		p.want(`t.get(1) === x.getG && t.get(0) === null && x.ref(1) === x.getG && x.self() === x.load && x.self() === x.self()`, "true")
		p.want(`t.set(0, x.load); x.ref(0) === x.load && t.get(0)()`, "43")
		p.want(`let o = {}, q = x.call(1, 2n, 1.5, NaN, x.f, o); [args.slice(0, 4), args[4] === x.f, args[5] === o, q.slice(0, 4), q[4] === x.f, q[5] === o].join()`,
			"1,2,1.5,NaN,true,true,2,3,1.5,NaN,true,true")
		p.want(`t.set(0, x.f); t.get(0) === x.f && x.ref(0) === x.f`, "true")
		p.want(`let old = m.buffer, v = new Uint8Array(old); [x.grow(), old.byteLength, v.length, m.buffer.byteLength, m.grow(1), m.buffer.byteLength, x.load(), caught(() => m.grow(1)), x.grow(), x.grow()].join()`,
			"1,0,0,131072,2,196608,43,RangeError: the memory cannot grow that much,-1,-1")
		p.want(`let s = {}; x.x.set(1, s); x.x.grow(2, "z"); [x.x.length, x.x.get(1) === s, x.x.get(0), x.x.get(4)].join()`, "5,true,,z")
		p.want(`t.grow(3, x.load); [t.length, x.ref(4)()].join()`, "5,43")
	})
}
