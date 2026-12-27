package wasm

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/AriT93/bobo/engine/js"
)

// TestSharing has two instances use the same objects.
func TestSharing(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		p.run(helpers)
		m := &mod{}
		bin := m.typ("7f7f", "7f")
		get := m.typ("", "7f")
		m.imp("e", "f", kindFunc, u(bin))
		m.imp("e", "m", kindMemory, "0101 04")
		m.imp("e", "t", kindTable, "7000 01")
		m.imp("e", "g", kindGlobal, "7d01")
		m.export("f", kindFunc, 0)
		m.export("sum", kindFunc, 1+m.fn(bin, "00 2000 2001 1000"))
		m.export("load", kindFunc, 1+m.fn(get, "00 4100 280200"))
		m.export("grow", kindFunc, 1+m.fn(get, "00 4101 4000"))
		m.export("g", kindGlobal, 0)
		m.export("m", kindMemory, 0)
		m.export("t", kindTable, 0)
		p.module("b", m.bytes())
		own, imp := &mod{}, &mod{}
		own.add(secTable, "7000 00")
		own.export("t", kindTable, 0)
		p.module("tables", own.bytes())
		imp.imp("e", "t", kindTable, "7000 00")
		imp.export("grow", kindFunc, imp.fn(imp.typ("7f", "7f"), "00 d070 2000 fc0f00"))
		p.module("tables2", imp.bytes())
		p.run(`var e = {m: new WebAssembly.Memory({initial: 1, maximum: 4}), t: new WebAssembly.Table({element: "anyfunc", initial: 1}),
			g: new WebAssembly.Global({value: "f32", mutable: true}, 0.1), f: (a, b) => a * b}
			var x = make(b, {e}).exports, y = make(b, {e: x}).exports; 0`)
		p.want(`x.f !== e.f && y.f === x.f && y.m === e.m && y.t === e.t && y.g === e.g && y.sum !== x.sum`, "true")
		p.want(`y.sum(6, 7) + x.f(2, 3)`, "48")
		p.want(`new Uint32Array(e.m.buffer)[0] = 77; let old = e.m.buffer; [x.load(), y.load(), y.grow(), old.byteLength, x.grow(), e.m.grow(1), x.load(), caught(() => e.m.grow(1)), y.grow()].join()`,
			"77,77,1,0,2,3,77,RangeError: the memory cannot grow that much,-1")
		p.want(`e.g.value = 0.1; e.g.value === Math.fround(0.1)`, "true")
		p.want(`caught(() => make(b, {e: {...e, m: new WebAssembly.Memory({initial: 1})}}))`,
			`LinkError: import "e" "m": its maximum is missing or above 4`)
		p.want(`caught(() => make(b, {e: {...e, t: new WebAssembly.Table({element: "externref", initial: 1})}}))`, `LinkError: import "e" "t": the table has other elements`)
		p.want(`caught(() => make(b, {e: {...e, f: x.load}}))`, `LinkError: import "e" "f": the function has another signature`)
		// The limits of tables are not visible as maximums.
		o := &mod{}
		void := o.typ("", "")
		o.imp("e", "t", kindTable, "7001 00 80ade204")
		o.fn(void, "00")
		p.module("o", o.bytes())
		p.want(`caught(() => make(o, {e}))`, `LinkError: import "e" "t": its maximum is missing or above 10000000`)
		p.want(`caught(() => make(o, {e: make(tables).exports}))`, `LinkError: import "e" "t": its maximum is missing or above 10000000`)
		p.want(`caught(() => make(o, {e: {t: new WebAssembly.Table({element: "anyfunc", initial: 0, maximum: 10000000})}}))`, `[object WebAssembly.Instance]`)
		p.want(`let big = new WebAssembly.Table({element: "anyfunc", initial: 1, maximum: 4294967295}); [caught(() => big.grow(4294967290)), make(tables2, {e: {t: big}}).exports.grow(10000000), big.length].join()`,
			"RangeError: the table cannot grow that much,-1,1")
		p.want(`caught(() => make(b, {}))`, `TypeError: import "e" is not an object`)
		p.want(`caught(() => make(b))`, `TypeError: the module needs an import object`)
		p.want(`Object.isFrozen(x) && Object.getPrototypeOf(x) === null && Object.keys(x).join()`, "f,sum,load,grow,g,m,t")
		// Two realms share an engine, but each has its own errors and classes.
		p.do(func() error {
			other, err := p.rt.NewRealm()
			if err != nil {
				return err
			}
			if err := p.e.Install(other); err != nil {
				return err
			}
			return p.rl.Set(p.rl.Global(), "other", other.Global())
		})
		p.want(`let W = other.WebAssembly, z = new W.Instance(new W.Module(b), {e: x}).exports;
			[z.m === e.m, z.sum(2, 5), z.sum instanceof other.Function, caught(() => new W.Module(new ArrayBuffer(3))).slice(0, 12), W.Memory !== WebAssembly.Memory].join()`, "true,10,true,CompileError,true")
		p.want(`(() => { try { new W.Module(new ArrayBuffer(3)) } catch (e) { return e instanceof W.CompileError && !(e instanceof WebAssembly.CompileError) } })()`, "true")
		p.want(`class I extends WebAssembly.Instance {}; new I(new WebAssembly.Module(b), {e}) instanceof I`, "true")
	})
}

func TestAsync(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		bodies := map[string]*Response{}
		opt.Response = func(rl *js.Realm, v js.Value) (*Response, error) {
			name, err := rl.ToString(v)
			if r := bodies[name]; r != nil && err == nil {
				return r, nil
			}
			return nil, js.TypeErrorf("not a response")
		}
		p := newPage(t, opt)
		p.run(helpers)
		p.module("b", calls())
		p.run(`var log = [], e = {t: new WebAssembly.Table({element: "anyfunc", initial: 2}), f: 1}; const put = n => v => log.push(n + ":" + v)
			WebAssembly.compile(b).then(put("a")); WebAssembly.compile(new ArrayBuffer(2)).catch(put("b")); WebAssembly.compile(3).catch(put("c"))
			WebAssembly.instantiate(b, {e}).then(r => put("d")(r.instance.exports.load(0) + Object.keys(r))); e.f = () => {}
			WebAssembly.instantiate(new WebAssembly.Module(b), {e}).then(put("e")); WebAssembly.instantiate(new WebAssembly.Module(b), {}).catch(put("f"))
			WebAssembly.instantiate(b, 5).catch(put("g")); 0`)
		p.want(`log.join()`, "")
		p.settle()
		p.want(`log.sort().join("\n")`, `a:[object WebAssembly.Module]
b:CompileError: no WebAssembly module of version 1
c:TypeError: the argument is neither an ArrayBuffer nor a view of one
d:42module,instance
e:[object WebAssembly.Instance]
f:TypeError: import "e" is not an object
g:TypeError: the import object is not an object`)

		body := func() io.Reader { return strings.NewReader(string(calls())) }
		const good = "application/wasm"
		bodies["ok"] = &Response{good, true, iotest.OneByteReader(body())}
		bodies["ok2"] = &Response{" Application/WASM\t", true, body()}
		bodies["type"] = &Response{good + ";charset=x", true, body()}
		bodies["status"] = &Response{good, false, body()}
		bodies["broken"] = &Response{good, true, iotest.ErrReader(errors.New("cut off"))}
		bodies["bad"] = &Response{good, true, strings.NewReader("x")}
		p.run(`log = []; WebAssembly.compileStreaming("ok").then(put("ok")); WebAssembly.instantiateStreaming(Promise.resolve("ok2"), {e}).then(r => put("ok2")(r.instance.exports.load(0)))
			for (const s of ["type", "status", "broken", "bad", "none"]) WebAssembly.compileStreaming(s).catch(put(s))
			var why = {}; WebAssembly.instantiateStreaming(Promise.reject(why)).catch(v => put("same")(v === why)); 0`)
		p.settle()
		p.want(`log.sort().join("\n")`, `bad:CompileError: no WebAssembly module of version 1
broken:TypeError: reading the response failed: cut off
none:TypeError: not a response
ok2:42
ok:[object WebAssembly.Module]
same:true
status:TypeError: the response has an error status
type:TypeError: the response has the type "application/wasm;charset=x" and not application/wasm`)
	})
}

// TestWithoutLoop checks that promises settle without an event loop.
func TestWithoutLoop(t *testing.T) {
	p := newPage(t, Options{})
	p.e.opt.Loop = nil
	p.module("b", late())
	p.run(`var r = []; WebAssembly.compile(b).then(m => WebAssembly.instantiate(m, {e: {t: new WebAssembly.Table({element: "anyfunc", initial: 2})}})).catch(e => r.push(e)); 0`)
	p.do(p.rt.Checkpoint)
	p.want(`r.join()`, "RuntimeError: unreachable")
}

// TestElementsBeyondTable covers what wazero ignores: see the marker in rewrite.go.
func TestElementsBeyondTable(t *testing.T) {
	both(t, func(t *testing.T, opt Options) {
		p := newPage(t, opt)
		p.run(helpers)
		m := &mod{}
		m.fn(m.typ("", ""), "00")
		m.add(secTable, "7000 02")
		m.add(secElement, "00 4102 0b 01 00")
		p.module("b", m.bytes())
		p.want(`caught(() => make(b))`, "RuntimeError: out of bounds table access")
	})
}

func FuzzModule(f *testing.F) {
	for _, b := range [][]byte{calls(), late(), endless(), []byte(header)} {
		f.Add(b, false)
		f.Add(b, true)
	}
	pages := map[bool]*page{}
	f.Fuzz(func(t *testing.T, b []byte, interpreter bool) {
		p := pages[interpreter]
		if p == nil || p.runs > 2000 {
			if p != nil {
				p.rt.Close()
			}
			p = makePage(t, Options{Interpreter: interpreter, MaxMemory: 64 << 20, MaxComplexity: 1e6}, false)
			p.run(helpers + `
				const any = () => new Proxy(() => 1, {get: (o, k) => k === Symbol.toPrimitive ? () => 1 : any()})
				const values = {function: () => 1, table: new WebAssembly.Table({element: "anyfunc", initial: 10}),
					memory: new WebAssembly.Memory({initial: 1, maximum: 5}), global: 1}
				function use(b) {
					const ok = WebAssembly.validate(b)
					let m
					try { m = new WebAssembly.Module(b) } catch (e) { return !(e instanceof WebAssembly.CompileError) ? "error " + e : "" }
					if (!ok) return "compiled, but is not valid"
					const imports = {}
					for (const {module, name, kind} of WebAssembly.Module.imports(m)) (imports[module] ??= {})[name] = values[kind]
					try {
						const x = new WebAssembly.Instance(m, imports).exports
						for (const k in x) { try { x[k](1, {}, 2) } catch {} try { x[k].grow(1); x[k].get(0) } catch {} }
					} catch {}
					return ""
				} 0`)
			pages[interpreter] = p
		}
		p.runs++
		p.t = t
		p.module("b", b)
		p.brief(`globalThis.r = "stopped"; r = use(b)`)
		if s := p.run(`r`); s != "" && s != "stopped" {
			t.Error(s)
		}
	})
}
