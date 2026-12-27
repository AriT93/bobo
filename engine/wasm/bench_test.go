package wasm

import (
	"context"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
)

func benchModule() []byte {
	m := &mod{}
	one := m.typ("7f", "7f")
	m.add(secMemory, "00 01")
	m.export("count", kindFunc, m.fn(one, "00 0340 2000 4101 6b 2200 0d00 0b 2000"))
	// A loop with some work in it: a sum over 64 KiB.
	m.export("sum", kindFunc, m.fn(one, "02017f017f 0340 2001 2002 280200 6a 2101 2002 4104 6a 41ffff03 71 2102 2000 4101 6b 2200 0d00 0b 2001"))
	m.export("fib", kindFunc, m.fn(one, "00 2000 4102 48 047f 2000 05 2000 4101 6b 1002 2000 4102 6b 1002 6a 0b"))
	m.export("id", kindFunc, m.fn(one, "00 2000"))
	return m.bytes()
}

// BenchmarkRun compares modules as this package runs them with plain wazero.
func BenchmarkRun(b *testing.B) {
	for _, x := range []struct {
		name string
		arg  uint64
	}{{"count", 3_000_000}, {"sum", 3_000_000}, {"fib", 27}} {
		b.Run(x.name+"/fuel", func(b *testing.B) {
			p := newPage(b, Options{})
			p.run(helpers)
			p.module("b", benchModule())
			p.run(`var i = make(b); 0`)
			p.do(func() error {
				v, err := p.rl.Get(p.rl.Global(), "i")
				if err != nil {
					return err
				}
				o, _ := p.rt.Unwrap(v)
				inst := o.(*Instance)
				f := inst.fn(map[string]int{"count": 0, "sum": 1, "fib": 2}[x.name])
				for b.Loop() {
					if err := f.invoke([]uint64{x.arg}); err != nil {
						return err
					}
				}
				return nil
			})
		})
		b.Run(x.name+"/plain", func(b *testing.B) {
			ctx := context.Background()
			r := wazero.NewRuntime(ctx)
			defer r.Close(ctx)
			m, err := r.Instantiate(ctx, benchModule())
			if err != nil {
				b.Fatal(err)
			}
			f := m.ExportedFunction(x.name)
			for b.Loop() {
				if _, err := f.Call(ctx, x.arg); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("call", func(b *testing.B) {
		p := newPage(b, Options{})
		p.run(helpers)
		p.module("b", benchModule())
		p.run(`var id = make(b).exports.id; function f() { for (let i = 0; i < 1000; i++) id(i) } 0`)
		for b.Loop() {
			p.run(`f()`)
		}
	})
}

// BenchmarkComplex compiles about the worst module that the limits allow.
func BenchmarkComplex(b *testing.B) {
	m := &mod{}
	const n = 19_000
	m.fn(m.typ("", ""), "00"+strings.Repeat("0240", n)+strings.Repeat("0b", n))
	src := m.bytes()
	p := newPage(b, Options{})
	for b.Loop() {
		if _, err := p.e.build(src); err != nil {
			b.Fatal(err)
		}
	}
}
