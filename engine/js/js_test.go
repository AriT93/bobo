package js

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	q "modernc.org/libquickjs"
)

// closeClean takes the runtime apart object by object, which Close does not
// do, and fails if any reference was miscounted.
func closeClean(t *testing.T, r *Runtime) {
	t.Helper()
	if r.closed || r.broken {
		return
	}
	do(t, r, func() error {
		for s := range r.roots {
			r.dropSlot(s)
		}
		for _, c := range r.cells {
			if c != nil && c.pins > 0 {
				c.pins = 0
				r.free(c.handle)
			}
		}
		for _, rl := range r.realms {
			rl.Release()
		}
		return nil
	})
	for _, x := range r.rejected {
		r.free(x.promise)
		r.free(x.reason)
	}
	r.rejected = nil
	r.heap.failAt, r.heap.limit = 0, 1<<40
	q.XJS_FreeContext(r.tls, r.base)
	// Finalizers free values through the base context, of which the engine
	// then only reads the runtime.
	r.base, _ = r.heap.mem.UintptrCalloc(int(unsafe.Sizeof(q.TJSContext{})))
	at[q.TJSContext](r.base).Frt = r.rt
	q.XJS_FreeRuntime(r.tls, r.rt)
	for _, c := range r.cells {
		if c != nil {
			t.Errorf("leaked cell kind %d obj %T", c.kind, c.obj)
			break
		}
	}
	if n := r.heap.live; n != 0 {
		t.Errorf("%d heap blocks leaked", n)
	}
	runtimes.Delete(r.rt)
	r.dropMu.Lock()
	r.rt = 0
	r.dropMu.Unlock()
	r.Close()
}

func do(t *testing.T, r *Runtime, f func() error) {
	t.Helper()
	if err := r.Do(context.Background(), f); err != nil {
		t.Fatal(err)
	}
}

// page is a runtime with one realm and a print function.
type page struct {
	t *testing.T
	*Runtime
	rl  *Realm
	out []string
	err []error
}

func newPage(t *testing.T, opt Options) *page {
	t.Helper()
	p := &page{t: t}
	if opt.OnError == nil {
		opt.OnError = func(_ *Realm, err error) { p.err = append(p.err, err) }
	}
	r, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	p.Runtime = r
	do(t, r, func() error {
		if p.rl, err = r.NewRealm(); err != nil {
			return err
		}
		return p.global("print", func(c *Call) (Value, error) {
			var parts []string
			for i := range c.Len() {
				s, err := c.Realm.ToString(c.Arg(i))
				if err != nil {
					return Value{}, err
				}
				parts = append(parts, s)
			}
			p.out = append(p.out, strings.Join(parts, " "))
			return Value{}, nil
		})
	})
	t.Cleanup(func() { closeClean(t, r) })
	return p
}

func (p *page) global(name string, f func(*Call) (Value, error)) error {
	fn, err := p.rl.NewFunction(name, 0, f)
	if err != nil {
		return err
	}
	return p.rl.Set(p.rl.Global(), name, fn)
}

// run evaluates a script and its jobs and returns the result as text.
func (p *page) run(src string) string {
	p.t.Helper()
	s, err := p.try(context.Background(), src)
	if err != nil {
		p.t.Fatalf("%s\n%v", src, describe(err))
	}
	return s
}

func describe(err error) string {
	var e *Exception
	if errors.As(err, &e) {
		return e.Error() + "\n" + e.Stack
	}
	return err.Error()
}

func (p *page) try(ctx context.Context, src string) (s string, err error) {
	err = p.Do(ctx, func() error {
		v, err := p.rl.Eval("test.js", src)
		if err != nil {
			return err
		}
		if s, err = p.rl.ToString(v); err != nil {
			return err
		}
		return p.Checkpoint()
	})
	return s, err
}

func (p *page) want(src, want string) {
	p.t.Helper()
	if got := p.run(src); got != want {
		p.t.Errorf("%s\ngot  %q\nwant %q", src, got, want)
	}
}

func (p *page) wantOut(want ...string) {
	p.t.Helper()
	if fmt.Sprint(p.out) != fmt.Sprint(want) {
		p.t.Errorf("printed %q, want %q", p.out, want)
	}
	p.out = nil
}

func TestValues(t *testing.T) {
	p := newPage(t, Options{})
	p.want("1+1", "2")
	do(t, p.Runtime, func() error {
		rl := p.rl
		for _, s := range []string{"", "héllo", "a\x00b", "\U0001f600", "\xed\xa0\x80"} {
			v, err := rl.NewString(s)
			if err != nil {
				return err
			}
			if got, _ := rl.ToString(v); got != s {
				t.Errorf("string %q became %q", s, got)
			}
		}
		if got := USVString("a\xed\xa0\x80b\xff"); got != "a\ufffdb\ufffd" {
			t.Errorf("USVString %q", got)
		}
		o, _ := rl.NewObject()
		if err := rl.Set(o, "x", Int(3)); err != nil {
			return err
		}
		sym, err := rl.NewSymbol("s")
		if err != nil {
			return err
		}
		rl.Set(o, sym, True)
		rl.Define(o, "hidden", Null, 0)
		if v, _ := rl.Get(o, sym); v != True {
			t.Error("symbol key")
		}
		all, _ := rl.OwnKeys(o, true, false)
		vis, _ := rl.OwnKeys(o, false, true)
		if len(all) != 3 || len(vis) != 1 {
			t.Error("keys", len(all), len(vis))
		}
		for _, f := range []float64{0, -1, 1.5, 1e300} {
			if g, ok := Number(f).Float(); !ok || g != f {
				t.Error("number", f, g)
			}
		}
		b, _ := rl.NewBigInt64(-5)
		if n, err := rl.ToBigInt64(b); n != -5 || err != nil || b.Kind() != KindBigInt {
			t.Error("bigint", n, err)
		}
		if !(Value{}).IsUndefined() || !Undefined.IsNullish() || !Null.IsNullish() || False.IsNullish() {
			t.Error("constants")
		}
		return nil
	})
}

func TestStaleValues(t *testing.T) {
	p := newPage(t, Options{})
	var stale Value
	do(t, p.Runtime, func() error { stale, _ = p.rl.NewObject(); return nil })
	err := p.Do(context.Background(), func() error { _, err := p.rl.Get(stale, "x"); return err })
	if err == nil || !strings.Contains(err.Error(), "scope") {
		t.Error("stale value:", err)
	}
	do(t, p.Runtime, func() error {
		return p.global("late", func(c *Call) (Value, error) { return stale, nil })
	})
	p.want("try { late() } catch (e) { String(e) }", "Error: use of a value after its scope ended")
	if err := p.Do(context.Background(), func() error {
		return p.Do(context.Background(), func() error { return nil })
	}); err != ErrBusy {
		t.Error("nested Do:", err)
	}
	do(t, p.Runtime, func() error {
		var out Value
		p.Scope(func() error {
			v, _ := p.rl.NewString("kept")
			out = p.Escape(v)
			return nil
		})
		if s, err := p.rl.ToString(out); s != "kept" {
			t.Error("escape", s, err)
		}
		return nil
	})
}

func TestErrors(t *testing.T) {
	p := newPage(t, Options{})
	sentinel := errors.New("boom")
	do(t, p.Runtime, func() error {
		p.global("type", func(*Call) (Value, error) { return Value{}, TypeErrorf("bad %s", strings.Repeat("é", 300)) })
		p.global("plain", func(*Call) (Value, error) { return Value{}, sentinel })
		p.global("range", func(*Call) (Value, error) { return Value{}, &Error{RangeError, "r"} })
		p.global("panics", func(*Call) (Value, error) { panic("secret") })
		p.global("back", func(c *Call) (Value, error) { return c.Realm.Call(c.Arg(0), Undefined) })
		return nil
	})
	// The page replaces everything that host code might look up.
	p.run(`const TE = TypeError, E = Error;
		globalThis.TypeError = globalThis.Error = globalThis.RangeError = globalThis.Symbol = globalThis.Promise = null;
		Object.prototype.message = 'tampered'`)
	p.want("try { type() } catch (e) { [e instanceof TE, e.message.length, typeof e.stack, e.stack.includes('test.js')] }", "true,304,string,true")
	p.want("try { plain() } catch (e) { [e instanceof E, e instanceof TE, e.message] }", "true,false,boom")
	p.want("try { range() } catch (e) { e.name + e.message }", "RangeErrorr")
	p.want("try { panics() } catch (e) { e.message }", "internal error")
	p.want("let o = {}; try { back(() => { throw o }) } catch (e) { e === o }", "true")

	_, err := p.try(context.Background(), "function thrower() { throw new TE('msg') }\nthrower()")
	var e *Exception
	if !errors.As(err, &e) || e.Name != "TypeError" || e.Message != "msg" || !strings.Contains(e.Stack, "thrower (test.js:1") {
		t.Errorf("exception %#v", e)
	}
	// Describing an exception must not run code.
	_, err = p.try(context.Background(), `throw { get message() { print('getter') }, get stack() { print('getter') } }`)
	if err == nil {
		t.Error("no error")
	}
	_, err = p.try(context.Background(), `throw new Proxy({}, { get() { print('trap') }, getOwnPropertyDescriptor() { print('trap') }, getPrototypeOf() { print('trap') } })`)
	if err == nil {
		t.Error("no error")
	}
	for _, src := range []string{"throw undefined", "throw 1", "throw 'x'", "throw Object(1n)", "throw 1n", "throw (()=>{}).x", "syntax error"} {
		if _, err := p.try(context.Background(), src); err == nil {
			t.Error("no error for", src)
		}
	}
	p.wantOut()
}

func TestInterrupt(t *testing.T) {
	for _, src := range []string{
		"for(;;);",
		"for(;;) try { for(;;); } catch {} finally {}",
		"/(a*)*b/.test('a'.repeat(100))",
		"function f() { return Promise.resolve().then(f) } f()",
		"Array.from({length: 1e9}, () => 1)",
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		start := time.Now()
		p := newPage(t, Options{})
		_, err := p.try(ctx, src)
		cancel()
		if !errors.Is(err, ErrInterrupted) {
			t.Errorf("%s: %v", src, err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s took %v", src, d)
		}
	}
	p := newPage(t, Options{})
	// A host function between two scripts passes the interrupt on, even if it
	// drops the error.
	do(t, p.Runtime, func() error {
		return p.global("swallow", func(c *Call) (Value, error) {
			c.Realm.Call(c.Arg(0), Undefined)
			return Value{}, nil
		})
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := p.try(ctx, "for(;;) try { swallow(() => { for(;;); }) } catch {}"); !errors.Is(err, ErrInterrupted) {
		t.Error("nested:", err)
	}
	p.want("'alive'", "alive")
}

func TestInterruptClearsPendingException(t *testing.T) {
	p := newPage(t, Options{})
	do(t, p.Runtime, func() error {
		if err := p.global("nested", func(c *Call) (Value, error) {
			v, err := c.Realm.Call(c.Arg(0), Undefined)
			return v, err
		}); err != nil {
			return err
		}
		return p.global("panicAfter", func(c *Call) (Value, error) {
			_, _ = c.Realm.Call(c.Arg(0), Undefined)
			panic("host callback panic")
		})
	})

	checkAfterInterrupt := func(src string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		_, err := p.try(ctx, src)
		cancel()
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("%s: %v", src, err)
		}
		if got := p.run("1 + 1"); got != "2" {
			t.Fatalf("runtime after interrupt: got %q, want 2", got)
		}
		_, err = p.try(context.Background(), `throw new Error("after interrupt")`)
		var x *Exception
		if !errors.As(err, &x) || x.Message != "after interrupt" || x.Stack == "" || !strings.Contains(x.Stack, "test.js") {
			t.Fatalf("normal exception after interrupt has no own stack: %#v, %v", x, err)
		}
	}

	checkAfterInterrupt(`nested(() => { for (;;) {} })`)
	checkAfterInterrupt(`panicAfter(() => { for (;;) {} })`)
}

func TestLimits(t *testing.T) {
	p := newPage(t, Options{MemoryLimit: 16 << 20})
	for _, src := range []string{
		"new ArrayBuffer(64 << 20)",
		"let a = []; for(;;) a.push({})",
		"let s = 'x'; for(;;) s += s",
		"'x'.repeat(2**29)",
		"let m = new Map; for(let i = 0;; i++) m.set(i, [i])",
	} {
		if _, err := p.try(context.Background(), "{"+src+"}"); err == nil {
			t.Error("no limit:", src)
		}
		p.want("1+1", "2")
	}
	do(t, p.Runtime, func() error {
		return p.global("again", func(c *Call) (Value, error) { return c.Realm.Call(c.Arg(0), Undefined) })
	})
	for _, src := range []string{
		"function f() { return f() + 1 } f()",
		"function g() { return again(g) } g()",
		"let o = { get x() { return this.x } }; o.x",
		"let q = { toString() { return '' + this } }; '' + q",
		"let j = []; for (let i = 0; i < 1e5; i++) j = [j]; JSON.stringify(j)",
		"let x = new Proxy({}, { get(t, k, r) { return r[k] } }); x.y",
	} {
		if _, err := p.try(context.Background(), "{"+src+"}"); err == nil {
			t.Error("no stack limit:", src)
		}
	}
	// Garbage in cycles with large buffers must not reach the limit.
	p.want("for (let i = 0; i < 1000; i++) { let a = { b: new ArrayBuffer(1 << 19) }; a.self = a } 'ok'", "ok")
}

func TestPromises(t *testing.T) {
	var got []string
	p := newPage(t, Options{OnRejection: func(rl *Realm, x Rejection) {
		s, _ := rl.ToString(x.Reason)
		got = append(got, fmt.Sprint(s, x.Handled))
	}})
	p.run("Promise.resolve(1).then(print); print(0)")
	p.wantOut("0", "1")
	p.run("var late = Promise.reject('late'); Promise.reject('no').catch(() => {}); Promise.reject('lost')")
	p.run("late.catch(() => {})")
	if fmt.Sprint(got) != "[latefalse lostfalse latetrue]" {
		t.Error("rejections", got)
	}

	var pr *Promise
	do(t, p.Runtime, func() (err error) {
		if pr, err = p.rl.NewPromise(); err != nil {
			return err
		}
		return p.rl.Set(p.rl.Global(), "pr", pr.Value())
	})
	p.run("Promise.prototype.then = null; (async () => print('got', await pr))()")
	do(t, p.Runtime, func() error {
		if err := pr.Resolve(Int(7)); err != nil {
			return err
		}
		pr.Resolve(Int(8))
		err := p.rl.Then(pr.Value(), func(c *Call) (Value, error) {
			p.out = append(p.out, fmt.Sprintln("go", c.Arg(0).IsNullish(), c.Kept(0) == True, c.Kept(1).IsUndefined()))
			return Value{}, errors.New("in then")
		}, nil, True)
		if err != nil {
			return err
		}
		p.rl.Microtask(func() error { p.out = append(p.out, "micro"); return nil })
		p.rl.Microtask(func() error { return errors.New("micro failed") })
		return p.Checkpoint()
	})
	p.wantOut("got 7", "go false true true\n", "micro")
	if len(p.err) != 1 || !strings.Contains(p.err[0].Error(), "micro failed") {
		t.Error("errors", p.err)
	}
}

type mapLoader map[string]string

func (m mapLoader) Resolve(_ *Realm, specifier, referrer string) (string, error) {
	if strings.HasPrefix(specifier, "bad:") {
		return "", TypeErrorf("bad specifier")
	}
	return strings.TrimPrefix(specifier, "./"), nil
}

func (m mapLoader) Load(_ *Realm, url, kind string) (string, error) {
	if s, ok := m[url]; ok {
		return s, nil
	}
	return "", TypeErrorf("no module %s", url)
}

func TestModules(t *testing.T) {
	p := newPage(t, Options{Loader: mapLoader{
		"a.js":    "import { b } from './b.js'; export const a = b + 1; print(import.meta.url)",
		"b.js":    "import { a } from './a.js'; export const b = await 1; export const f = () => a",
		"d.json":  `{"x": 5}`,
		"bad.js":  "syntax error",
		"miss.js": "import './none.js'",
	}})
	module := func(src string) (state PromiseState, text string) {
		do(t, p.Runtime, func() error {
			v, err := p.rl.EvalModule("main", "https://x/", src)
			if err != nil {
				state, text = Rejected, err.Error()
				return nil
			}
			if err := p.Checkpoint(); err != nil {
				return err
			}
			var res Value
			state, res = p.PromiseResult(v)
			text, _ = p.rl.ToString(res)
			return nil
		})
		return state, text
	}
	if s, text := module(`import { a } from './a.js'; import d from './d.json' with { type: 'json' };
		print(a, d.x, import.meta.url, (await import('./b.js')).f())`); s != Fulfilled {
		t.Error(s, text)
	}
	p.wantOut("a.js", "2 5 https://x/ 2")
	for _, src := range []string{"import './bad.js'", "import './miss.js'", "import 'bad:x'", "throw 1", "syntax error",
		"import './a.js' with { type: 'css' }", "import { nope } from './b.js'"} {
		if s, _ := module(src); s != Rejected {
			t.Error("state", s, "for", src)
		}
	}
	p.run("import('./none.js').catch(e => print(e.message)); import('./a.js').then(m => print(m.a))")
	p.wantOut("no module none.js", "2")
}

func TestBuffers(t *testing.T) {
	p := newPage(t, Options{})
	do(t, p.Runtime, func() error {
		b, err := p.rl.NewArrayBuffer([]byte("hello"))
		if err != nil {
			return err
		}
		return p.rl.Set(p.rl.Global(), "b", b)
	})
	eval := func(src string) (kind string, data []byte, err error) {
		do(t, p.Runtime, func() error {
			v, err1 := p.rl.Eval("", src)
			if err1 != nil {
				return err1
			}
			kind = p.BufferKind(v)
			data, err = p.rl.Bytes(v)
			return nil
		})
		return kind, data, err
	}
	p.run("Object.defineProperty(DataView.prototype, 'byteLength', { get() { return 1e6 } })")
	for src, want := range map[string]string{
		"b": "ArrayBuffer hello", "new Uint8Array(b, 1, 3)": "Uint8Array ell", "new DataView(b, 2, 2)": "DataView ll",
		"new Uint16Array(b, 2, 1)": "Uint16Array ll", "new ArrayBuffer(0)": "ArrayBuffer ",
		"Uint8ClampedArray.of(65)": "Uint8ClampedArray A", "new Float64Array(0)": "Float64Array ",
	} {
		kind, data, err := eval(src)
		if got := kind + " " + string(data); got != want || err != nil {
			t.Error(src, got, err)
		}
	}
	if _, _, err := eval("({})"); err == nil {
		t.Error("object is no buffer")
	}
	for _, src := range []string{
		"var r = new ArrayBuffer(8, { maxByteLength: 16 }); var u = new Uint8Array(r, 4, 4); r.resize(2); u",
		"r.resize(8); var d = new DataView(r, 4, 4); r.resize(2); d",
		"var x = new Uint8Array(4); x.buffer.transfer(); x",
		"var y = new ArrayBuffer(4); y.transfer(); y",
	} {
		if _, data, err := eval(src); len(data) > 0 {
			t.Error("detached or shrunk:", src, data, err)
		}
	}
	do(t, p.Runtime, func() error {
		v, _ := p.rl.Eval("", "u8 = new Uint8Array(3)")
		if n, err := p.rl.WriteBytes(v, []byte("abcdef")); n != 3 || err != nil {
			t.Error("write", n, err)
		}
		return nil
	})
	p.want("String(u8)", "97,98,99")
}

func TestCompileModule(t *testing.T) {
	src := map[string]string{
		"a": `import {b} from "./b"; import d from "./d.json" with {type: "json"}; globalThis.out = b + d.x`,
		"b": `import * as a from "./a"; export let b = "b" + typeof a`,
	}
	r, err := New(Options{Loader: emptyLoader{}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	err = r.Do(t.Context(), func() error {
		rl, err := r.NewRealm()
		if err != nil {
			return err
		}
		a, err := rl.CompileModule("a", "a", "", src["a"])
		if err != nil {
			return err
		}
		if want := []Import{{"./b", ""}, {"./d.json", "json"}}; !slices.Equal(a.Imports, want) {
			t.Errorf("imports %v", a.Imports)
		}
		if _, err := rl.CompileModule("b", "b", "", src["b"]); err != nil {
			return err
		}
		if _, err := rl.CompileModule("d.json", "", "json", `{"x": 1}`); err != nil {
			return err
		}
		if _, err := a.Evaluate(); err != nil {
			return err
		}
		if err := r.Checkpoint(); err != nil {
			return err
		}
		r.Collect()
		v, err := rl.Eval("t", "out")
		if err != nil {
			return err
		}
		s, _ := rl.ToString(v)
		if s != "bobject1" {
			t.Errorf("got %q", s)
		}
		if _, err := rl.CompileModule("e", "", "", "import"); err == nil {
			t.Error("no syntax error")
		}
		m, err := rl.CompileModule("f", "", "", `import "./gone"`)
		if err != nil {
			return err
		}
		if _, err := m.Evaluate(); err == nil {
			t.Error("a missing module was found")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type emptyLoader struct{}

func (emptyLoader) Resolve(_ *Realm, s, _ string) (string, error) {
	return strings.TrimPrefix(s, "./"), nil
}
func (emptyLoader) Load(_ *Realm, url, _ string) (string, error) {
	return "", TypeErrorf("%s was not compiled", url)
}

func TestForbidEval(t *testing.T) {
	r, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	err = r.Do(t.Context(), func() error {
		rl, err := r.NewRealm()
		if err != nil {
			return err
		}
		rl.ForbidEval()
		for _, src := range []string{"eval('1')", "(0, eval)('1')", "new Function('1')", "(function*(){}).constructor('1')", "(async()=>{}).constructor('1')"} {
			if _, err := rl.Eval("t", src); err == nil {
				t.Errorf("%s worked", src)
			}
		}
		v, err := rl.Eval("t", "var x = 1; x + 1")
		if n, _ := rl.ToNumber(v); err != nil || n != 2 {
			t.Errorf("Eval gave %v, %v", n, err)
		}
		_, err = rl.EvalModule("m", "m", "export let a = x")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEagerResourceManagement(t *testing.T) {
	p := newPage(t, Options{})
	p.want(`typeof DisposableStack + '|' + typeof AsyncDisposableStack + '|' + typeof SuppressedError + '|' + typeof Symbol.dispose + '|' + typeof Array.fromAsync`, `function|function|function|symbol|function`)
	p.want(`Function.prototype.toString.call(DisposableStack.prototype.dispose).includes('[native code]') && Function.prototype.toString.call(Array.fromAsync).includes('[native code]')`, `true`)
	p.want(`Object.getOwnPropertyDescriptor(DisposableStack.prototype, 'disposed').get.name`, `get disposed`)
	p.want(`(() => { const log = [], s = new DisposableStack(); s.defer(() => log.push('a')); s.adopt(1, x => log.push(x)); s.dispose(); return log.join(',') + '|' + s.disposed })()`, `1,a|true`)
	p.want(`(() => { class S extends DisposableStack {} const s = new S(); return (s instanceof S) + '|' + (s instanceof DisposableStack) })()`, `true|true`)
	p.want(`(() => { const d = Object.getOwnPropertyDescriptor(globalThis, 'DisposableStack'); return d.writable + '|' + d.configurable + '|' + Object.getOwnPropertyDescriptor(Array, 'fromAsync').writable })()`, `true|true|true`)
	p.run(`(async () => { const s = new AsyncDisposableStack(), log = []; s.defer(() => log.push('done')); await s.disposeAsync(); globalThis.asyncER = log.join(',') + '|' + s.disposed; try { globalThis.fromAsyncER = (await Array.fromAsync([Promise.resolve(4)], x => x + 1)).join(','); } catch (e) { globalThis.fromAsyncErr = String(e); } })()`)
	do(t, p.rl.Runtime(), func() error {
		for i := 0; i < 8; i++ {
			if err := p.Checkpoint(); err != nil {
				return err
			}
		}
		return nil
	})
	p.want(`asyncER + '|' + (globalThis.fromAsyncER || globalThis.fromAsyncErr)`, `done|true|5`)
	p.want(`(() => { const s = new DisposableStack(); s.defer(() => { throw undefined }); try { s.dispose() } catch (e) { return e === undefined } return false })()`, `true`)
	p.want(`(() => { const e = SuppressedError(1, 2, 'm'); return e instanceof SuppressedError && e.error === 1 && e.suppressed === 2 && e.message === 'm' })()`, `true`)
	p.want(`(() => { const i = [1][Symbol.iterator](); let called = false; i.return = () => { called = true; return {}; }; i[Symbol.dispose](); return called })()`, `true`)
	p.want(`(() => { const i = (async function*(){})(); return typeof i[Symbol.asyncDispose] })()`, `function`)
	p.want(`(() => { const s = new AsyncDisposableStack(); const a = s.disposeAsync(), b = s.disposeAsync(); return s.disposed + '|' + (a !== b) })()`, `true|true`)
	p.run(`(async () => { const s = new AsyncDisposableStack(); s.use(null); try { await s.disposeAsync(); globalThis.nullAsyncDisposal = 'ok'; } catch (e) { globalThis.nullAsyncDisposal = String(e) + '|' + e.stack; } })()`)
	do(t, p.Runtime, func() error { return p.Checkpoint() })
	p.want(`nullAsyncDisposal`, `ok`)
	p.run(`(async () => { const s = new AsyncDisposableStack(); s.use({ [Symbol.dispose]() { return Promise.reject('ignored'); } }); try { await s.disposeAsync(); globalThis.syncFallbackAsyncDispose = 'ok'; } catch (e) { globalThis.syncFallbackAsyncDispose = String(e); } })()`)
	do(t, p.Runtime, func() error { return p.Checkpoint() })
	p.want(`syncFallbackAsyncDispose`, `ok`)
	p.run(`(async () => { const log = [], s = new AsyncDisposableStack(); s.defer(() => log.push('later')); s.use({ [Symbol.dispose]() { log.push('sync'); Promise.resolve().then(() => log.push('microtask')); } }); await s.disposeAsync(); globalThis.syncFallbackAwaitOrder = log.join(','); })()`)
	do(t, p.Runtime, func() error {
		for i := 0; i < 8; i++ {
			if err := p.Checkpoint(); err != nil {
				return err
			}
		}
		return nil
	})
	p.want(`syncFallbackAwaitOrder`, `sync,microtask,later`)
	p.run(`(async () => { const s = new AsyncDisposableStack(); s.defer(() => { throw 'first'; }); s.defer(() => { throw 'last'; }); const originalPromise = Promise, originalResolve = Promise.resolve, originalSuppressed = SuppressedError; Promise = {}; Promise.resolve = undefined; SuppressedError = function(){ throw 1; }; try { await s.disposeAsync(); globalThis.cachedDisposal = 'resolved'; } catch (e) { globalThis.cachedDisposal = String(e) + '|' + String(e.error) + '|' + String(e.suppressed) + '|' + (e instanceof originalSuppressed); } Promise = originalPromise; Promise.resolve = originalResolve; SuppressedError = originalSuppressed; })()`)
	do(t, p.Runtime, func() error { return p.Checkpoint() })
	p.want(`cachedDisposal`, `SuppressedError: An error was suppressed during disposal|first|last|true`)
	p.want(`(() => { const originalSymbol = Symbol, originalCtor = DisposableStack; const s = new DisposableStack(); s.defer(() => {}); const r = { [originalSymbol.dispose]() {} }; globalThis.Symbol = {}; globalThis.DisposableStack = function(){ throw 1; }; s.use(r); const moved = s.move(); moved.dispose(); globalThis.Symbol = originalSymbol; globalThis.DisposableStack = originalCtor; return s.disposed + '|' + moved.disposed })()`, `true|true`)
	p.run(`(async () => { let closed = 0; const it = { [Symbol.asyncIterator]() { return this; }, next() { throw new Error('next'); }, return() { closed++; return {}; } }; try { await Array.fromAsync(it); } catch (_) { globalThis.fromAsyncNoClose = closed === 0; } })()`)
	do(t, p.Runtime, func() error { return p.Checkpoint() })
	p.want(`fromAsyncNoClose`, `true`)
	p.run(`(async () => { let closed = 0; const boom = {}; const it = { [Symbol.asyncIterator]() { return this; }, next() { return { done: false, get value() { throw boom; } }; }, return() { closed++; return {}; } }; try { await Array.fromAsync(it); } catch (e) { globalThis.fromAsyncValueError = e === boom && closed === 0; } })()`)
	do(t, p.Runtime, func() error { return p.Checkpoint() })
	p.want(`fromAsyncValueError`, `true`)
	p.run(`(async () => { const boom = {}; class C extends Array { constructor() { throw boom; } } try { await Array.fromAsync.call(C, []); } catch (e) { globalThis.fromAsyncCtorError = e === boom; } })()`)
	do(t, p.Runtime, func() error { return p.Checkpoint() })
	p.want(`fromAsyncCtorError`, `true`)
	p.run(`(function(){ 'use strict'; globalThis.DisposableStack = function Polyfill(){}; Array.fromAsync = function polyfill(){}; })()`)
	p.want(`DisposableStack.name + '|' + Array.fromAsync.name`, `Polyfill|polyfill`)
	var second *Realm
	do(t, p.Runtime, func() error {
		var err error
		second, err = p.Runtime.NewRealm()
		if err != nil {
			return err
		}
		if err = second.Set(second.Global(), "otherDispose", erSymbol(p.rl, "dispose")); err != nil {
			return err
		}
		if err = second.Set(second.Global(), "otherAsyncDispose", erSymbol(p.rl, "asyncDispose")); err != nil {
			return err
		}
		v, err := second.Eval("eager natives in second realm", `typeof DisposableStack + '|' + typeof Array.fromAsync + '|' + (Symbol.keyFor(Symbol.dispose) === undefined)`)
		if err == nil {
			got, e := second.ToString(v)
			if e != nil {
				return e
			}
			if got != "function|function|true" {
				t.Errorf("second realm native setup: got %q", got)
			}
		}
		v, err = second.Eval("shared well-known symbols", `Symbol.dispose === otherDispose && Symbol.asyncDispose === otherAsyncDispose`)
		if err == nil {
			got := p.Runtime.ToBool(v)
			if !got {
				t.Error("disposal symbols differ across realms in one runtime")
			}
		}
		return err
	})
}

func TestAsyncERMillionThrowingRecords(t *testing.T) {
	p := newPage(t, Options{MemoryLimit: 1 << 30})
	p.run(`(() => { const s = new AsyncDisposableStack(); const fail = () => { throw 1; }; for (let i = 0; i < 1000000; i++) s.defer(fail); s.disposeAsync().then(() => { globalThis.millionDone = true; }, () => { globalThis.millionDone = true; }); })()`)
	p.want(`millionDone`, `true`)
}

func TestFactory(t *testing.T) {
	r, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	type picture struct{ _ int }
	class := &Class{Name: "HTMLPicture"}
	factory := &Class{Name: "Picture", Factory: class, New: func(*Call) (any, error) { return &picture{}, nil }}
	err = r.Do(t.Context(), func() error {
		rl, err := r.NewRealm()
		if err != nil {
			return err
		}
		for _, c := range []*Class{class, factory} {
			if err := rl.Install(c); err != nil {
				return err
			}
		}
		v, err := rl.Eval("t", "let p = new Picture; p instanceof HTMLPicture && p instanceof Picture && p.constructor === HTMLPicture")
		if v != True {
			t.Error("wrong prototype")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
