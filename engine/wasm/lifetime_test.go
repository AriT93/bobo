package wasm

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"
)

// The first runtimes of a process can start together, one in each worker.
func TestConcurrentRuntimes(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { newRuntime(false).Close(context.Background()) })
	}
	wg.Wait()
}

func TestSharedBudget(t *testing.T) {
	budget := NewBudget(pageSize)
	a := newPage(t, Options{Budget: budget})
	b := newPage(t, Options{Budget: budget})
	if got := a.run("globalThis.m=new WebAssembly.Memory({initial:1});m.buffer.byteLength"); got != "65536" {
		t.Fatal(got)
	}
	if got := b.run("try{new WebAssembly.Memory({initial:1});false}catch(e){true}"); got != "true" {
		t.Fatal(got)
	}
	if budget.used.Load() != pageSize {
		t.Fatal("lost charge")
	}
}

// calls is a module that touches everything whose lifetime matters.
func calls() []byte {
	m := &mod{}
	void := m.typ("", "")
	cb := m.typ("706f", "706f")
	get := m.typ("7f", "7f")
	ref := m.typ("7f", "70")
	m.imp("e", "f", kindFunc, u(cb))
	m.imp("e", "t", kindTable, "7000 02")
	m.add(secTable, "6f00 04")
	m.add(secMemory, "01 01 05")
	m.add(secGlobal, "6f01 d06f 0b")
	m.add(secGlobal, "7001 d070 0b")
	load := 1 + m.fn(get, "00 2000 2d0000")
	pass := 1 + m.fn(cb, "00 4101 2001 2601 2001 2400 2000 2401 2000 2001 1000")
	m.export("load", kindFunc, load)
	m.export("pass", kindFunc, pass)
	m.export("grow", kindFunc, 1+m.fn(get, "00 2000 4000"))
	m.export("ref", kindFunc, 1+m.fn(ref, "00 2000 2500"))
	m.export("self", kindFunc, 1+m.fn(ref, fmt.Sprintf("00 d2%s", u(load))))
	m.export("m", kindMemory, 0)
	m.export("x", kindTable, 1)
	m.export("g", kindGlobal, 0)
	m.export("h", kindGlobal, 1)
	m.export("t", kindTable, 0)
	m.add(secElement, "00 4100 0b 01"+u(load))
	m.add(secData, "00 4100 0b 01 2a")
	_ = void
	return m.bytes()
}

// TestLifetimes drops owners while something of theirs is in use, with
// collections in between.
func TestLifetimes(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		for _, stress := range []bool{false, true} {
			handles := 3000
			if stress {
				handles = 1100
				if raceEnabled && opt.Interpreter {
					continue // too slow
				}
			}
			p := newPageGC(t, opt, stress)
			p.run(helpers + `; const table = () => new WebAssembly.Table({element: "anyfunc", initial: 2}), id = (a, b) => [a, b]; 0`)
			p.module("b", calls())
			// A function in a table keeps the instance and what that imports.
			p.want(`var t = table(); make(b, {e: {t, f: id}}); gc(); t.get(0)(0)`, "42")
			p.run(`gc()`)
			p.want(`gc(); t.get(0)(0) + t.get(0)(1)`, "42")
			// The same from inside, through another instance's function.
			p.want(`var y = make(b, {e: {t: table(), f: id}}).exports; t.set(1, y.load); y = null; gc(); t.get(1)(0)`, "42")
			p.run(`gc()`)
			p.want(`t.get(1)(0)`, "42")
			// A funcref global.
			p.want(`var g = new WebAssembly.Global({value: "anyfunc", mutable: true}, make(b, {e: {t: table(), f: id}}).exports.load); gc(); g.value(0)`, "42")
			// Views of a memory outlive everything else, and end when it grows.
			p.want(`var v = new Uint8Array(make(b, {e: {t: table(), f: id}}).exports.m.buffer); gc(); v[0]`, "42")
			p.run(`gc()`)
			p.want(`v[65535] = 7; v[0] + v[65535]`, "49")
			p.want(`var x = make(b, {e: {t: table(), f: id}}).exports, m = x.m; x = null; gc(); v = new Uint8Array(m.buffer); let was = v[0]; m.grow(1); [was, v.length, new Uint8Array(m.buffer)[0]].join()`, "42,0,42")
			// The buffer dies while a built-in function writes to it.
			p.want(`x = make(b, {e: {t: table(), f: id}}).exports; v = new Uint32Array(x.m.buffer, 0, 200); v.fill(5);
				let n = 0; v.sort((a, b) => { if (n++ == 20) { x.grow(1); gc() } return a - b }); [v.length, new Uint8Array(x.m.buffer)[0], x.m.buffer.byteLength].join()`, "0,5,131072")
			// References on their way through a call, while the import collects.
			p.want(`x = make(b, {e: {t: table(), f: (a, o) => { gc(); return [a, o] }}}).exports
				let [f, o] = x.pass(make(b, {e: {t: table(), f: id}}).exports.load, {a: 1}); gc(); [f(0), o.a, x.x.get(1) === o, x.g.value === o, x.h.value === f].join()`, "42,1,true,true,true")
			p.want(`x.h.value = null; x.x.grow(1, {b: 2}); gc(); x.x.get(4).b + x.x.get(1).a`, "3")
			p.want(`f = null; o = null; gc(); gc(); x.g.value.a`, "1")
			// Handles are swept, those in use are not.
			p.want(fmt.Sprintf(`for (let i = 0; i < %d; i++) x.g.value = {i}; [x.g.value.i, x.x.get(1).a, x.x.get(4).b].join()`, handles), fmt.Sprintf("%d,1,2", handles-1))
			// A failed instantiation leaves its functions in the table.
			p.module("late", late())
			p.want(`t = table(); caught(() => make(late, {e: {t}}))`, "RuntimeError: unreachable")
			p.want(`gc(); t.get(1)()`, "9")
			p.want(`[t.get(1) === t.get(1), t.get(0)].join()`, "true,")
			// Values the engine keeps survive the end of all wrappers.
			p.want(`x = m = v = g = t = null; gc(); gc(); 1`, "1")
			for range 20 {
				p.do(func() error { p.e.reclaim(func() bool { return false }); return nil })
				if p.e.memory.used.Load() == 0 {
					break
				}
			}
			if n := p.e.memory.used.Load(); n != 0 {
				t.Errorf("%d bytes are left", n)
			}
		}
	})
}

// late is a module whose start function traps after it filled a table.
func late() []byte {
	m := &mod{}
	void, get := m.typ("", ""), m.typ("", "7f")
	m.imp("e", "t", kindTable, "7000 02")
	nine := m.fn(get, "00 4109")
	m.add(secStart, u(m.fn(void, "00 00")))
	m.add(secElement, "00 4101 0b 01"+u(nine))
	return m.bytes()
}

// TestClose closes the runtime while buffers and instances exist.
func TestClose(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		p.run(helpers)
		p.module("b", endless())
		p.run(`var a = []; for (let i = 0; i < 5; i++) { const x = make(b).exports; a.push(x, new WebAssembly.Memory({initial: 3}).buffer) } WebAssembly.compile(b); 0`)
		used := p.e.memory
		p.rt.Close()
		p.e, p.rl, p.l = nil, nil, nil
		if used.used.Load() == 0 {
			t.Fatal("nothing in use")
		}
		for i := range 100 {
			runtime.GC()
			time.Sleep(time.Duration(i) * time.Millisecond / 10)
			// The host may hold on to p.rt only.
			if used.used.Load() == 0 {
				return
			}
		}
		t.Errorf("%d bytes in use after Close", used.used.Load())
	})
}
