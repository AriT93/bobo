package js

import (
	"context"
	"errors"
	"testing"

	"modernc.org/memory"

	q "modernc.org/libquickjs"
)

// mapping is memory outside of Go's heap.
func mapping(t *testing.T, size int) []byte {
	t.Helper()
	var a memory.Allocator
	b, err := a.Calloc(size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return b
}

func TestExternalBuffer(t *testing.T) {
	mem := mapping(t, 1<<16)
	p := newPage(t, Options{})
	var ref *Ref
	do(t, p.Runtime, func() error {
		p.pollGC = true
		p.pollSoon()
		b, err := p.rl.NewExternalBuffer(mem, "keep")
		if err != nil {
			return err
		}
		if ref, err = p.NewRef(nil, b); err != nil {
			return err
		}
		return p.rl.Set(p.rl.Global(), "b", b)
	})
	mem[5] = 7
	p.want(`var u = new Uint8Array(b), d = new DataView(b, 4, 8), w = new Uint32Array(b); u[6] = 9; b.byteLength + " " + d.getUint8(1)`, "65536 7")
	if mem[6] != 9 {
		t.Error("a write of the script is missing")
	}
	const denied = `TypeError: the buffer cannot be detached`
	p.want(`function no(f) { try { f(); return "done" } catch (e) { return String(e) } } no(() => b.transfer())`, denied)
	p.want(`no(() => b.transferToFixedLength(10))`, denied)
	p.want(`let o = new ArrayBuffer(8), m = o.transfer(4); [o.byteLength, m.byteLength, o.detached, ArrayBuffer.prototype.transfer.length, m.transfer.name].join()`, "0,4,true,0,transfer")
	do(t, p.Runtime, func() error {
		other, err := p.NewRealm()
		if err != nil {
			return err
		}
		v, _ := ref.Value()
		other.Set(other.Global(), "b", v)
		if _, err := other.Eval("", `ArrayBuffer.prototype.transfer.call(b)`); err == nil {
			t.Error("another realm detached the buffer")
		}
		if err := p.rl.DetachArrayBuffer(v); err == nil || !p.IsExternalBuffer(v) {
			t.Error("the host detached the buffer")
		}
		return nil
	})
	// Detach while built-in functions are at work on it.
	do(t, p.Runtime, func() error {
		return p.global("detach", func(c *Call) (Value, error) {
			v, _ := ref.Value()
			p.DetachExternalBuffer(v)
			clear(mem)
			return Int(0), nil
		})
	})
	p.want(`let n = 0, s = new Uint32Array(b, 0, 300); s.fill(3); s.sort((x, y) => n++ == 50 ? detach() : x - y); [b.byteLength, u.length, s[0], b.detached].join()`, "0,0,,true")
	p.want(`no(() => d.getInt8(0)).slice(0, 9)`, "TypeError")
	for _, x := range mem {
		if x != 0 {
			t.Fatal("a write after the detachment")
		}
	}
	if len(p.external) != 0 {
		t.Error("the memory is still held")
	}
}

func TestExternalBufferLifetime(t *testing.T) {
	mem := mapping(t, 100)
	p := newPage(t, Options{})
	make := func(b []byte) {
		do(t, p.Runtime, func() error {
			v, err := p.rl.NewExternalBuffer(b, "keep")
			if err != nil {
				return err
			}
			return p.rl.Set(p.rl.Global(), "b", v)
		})
	}
	make(mem)
	p.run(`var view = new Uint8Array(b); b = null; 1`)
	do(t, p.Runtime, func() error { p.Collect(); return nil })
	if len(p.external) != 1 {
		t.Error("the view does not keep the memory")
	}
	p.run(`view = null; 1`)
	do(t, p.Runtime, func() error { p.Collect(); return nil })
	if len(p.external) != 0 {
		t.Error("the collector did not let go of the memory")
	}
	make(nil)
	p.want(`b.byteLength + " " + new Uint8Array(b).length`, "0 0")
	// Close lets go of it too.
	make(mem)
	r, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	do(t, r, func() error {
		rl, err := r.NewRealm()
		if err != nil {
			return err
		}
		_, err = rl.NewExternalBuffer(mem, "keep")
		return err
	})
	r.Close()
	if r.external != nil {
		t.Error("Close holds the memory")
	}
}

func TestFunctionData(t *testing.T) {
	p := newPage(t, Options{})
	do(t, p.Runtime, func() error {
		f, err := p.rl.NewFunctionFor(p, "f", 2, func(*Call) (Value, error) { return Int(1), nil })
		if err != nil {
			return err
		}
		if p.FunctionData(f) != p {
			t.Error("no data")
		}
		p.rl.Set(p.rl.Global(), "f", f)
		for _, src := range []string{`1`, `({})`, `() => 1`, `f.bind()`, `new Proxy(f, {})`, `Object.create(f)`, `Promise.withResolvers().resolve`, `print`} {
			v, err := p.rl.Eval("", "("+src+")")
			if err != nil {
				return err
			}
			if d := p.FunctionData(v); d != nil {
				t.Errorf("%s has data %v", src, d)
			}
		}
		return nil
	})
	p.want(`f.name + f.length + f()`, "f21")
}

// swallow stands for foreign code that recovers every panic.
func swallow(f func()) {
	defer func() { _ = recover() }()
	f()
}

func TestContain(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector ends the process at a bad pointer")
	}
	r, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	after := false
	err = r.Do(context.Background(), func() error {
		rl, err := r.NewRealm()
		if err != nil {
			return err
		}
		f, err := rl.NewFunction("f", 0, func(*Call) (Value, error) {
			var err error
			swallow(func() {
				err = r.Contain(func() error {
					q.XJS_FreeContext(r.tls, 8) // a fault in the engine
					return nil
				})
			})
			return Value{}, err
		})
		if err != nil {
			return err
		}
		rl.Set(rl.Global(), "f", f)
		_, err = rl.Eval("", `try { f() } catch (e) {} f = 1`)
		after = true
		return err
	})
	if !errors.Is(err, ErrBroken) || after {
		t.Errorf("Do gave %v, went on %v", err, after)
	}
}

func TestRealmCache(t *testing.T) {
	p := newPage(t, Options{})
	do(t, p.Runtime, func() error {
		v, err := p.rl.Eval("", `({a: 1})`)
		if err != nil {
			return err
		}
		p.rl.SetCached("x", v)
		p.rl.SetCached("x", v)
		return nil
	})
	do(t, p.Runtime, func() error {
		p.Collect()
		v, err := p.rl.Get(p.rl.Cached("x"), "a")
		if n, _ := v.Float(); err != nil || n != 1 {
			t.Errorf("got %v, %v", n, err)
		}
		if !p.rl.Cached("y").IsUndefined() {
			t.Error("a value for an unknown key")
		}
		return nil
	})
}
