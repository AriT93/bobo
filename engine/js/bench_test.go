package js

import (
	"context"
	"testing"
)

func benchPage(b *testing.B) *Runtime {
	r, err := New(Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(r.Close)
	return r
}

func benchScript(b *testing.B, src string, extra func(*Runtime, *Realm) error) {
	r := benchPage(b)
	err := r.Do(context.Background(), func() error {
		rl, err := r.NewRealm()
		if err != nil {
			return err
		}
		if err := rl.Install(nodeClass); err != nil {
			return err
		}
		if extra != nil {
			if err := extra(r, rl); err != nil {
				return err
			}
		}
		f, err := rl.Eval("", "(n => { "+src+" })")
		if err != nil {
			return err
		}
		b.ResetTimer()
		_, err = rl.Call(f, Undefined, Number(float64(b.N)))
		return err
	})
	if err != nil {
		b.Fatal(err)
	}
}

func BenchmarkGetter(b *testing.B) {
	benchScript(b, "let d = new Node; for (let i = 0; i < n; i++) d.parent", nil)
}

func BenchmarkNewWrapper(b *testing.B) {
	benchScript(b, "for (let i = 0; i < n; i++) new Node", nil)
}

func BenchmarkNewListenerCycle(b *testing.B) {
	benchScript(b, "for (let i = 0; i < n; i++) { let a = new Node; a.on('x', () => a) }", nil)
}

// BenchmarkCollect is one collection with 100,000 live wrappers in one tree.
func BenchmarkCollect(b *testing.B) {
	benchScript(b, "for (let i = 0; i < n; i++) gc()", func(r *Runtime, rl *Realm) error {
		gc, err := rl.NewFunction("gc", 0, func(*Call) (Value, error) { r.Collect(); return Value{}, nil })
		if err != nil {
			return err
		}
		if err := rl.Set(rl.Global(), "gc", gc); err != nil {
			return err
		}
		_, err = rl.Eval("", "var top = new Node; for (let i = 0; i < 1e5; i++) top.append(new Node)")
		return err
	})
}

func BenchmarkRuntime(b *testing.B) {
	for b.Loop() {
		r, err := New(Options{})
		if err != nil {
			b.Fatal(err)
		}
		if err := r.Do(context.Background(), func() error { _, err := r.NewRealm(); return err }); err != nil {
			b.Fatal(err)
		}
		r.Close()
	}
}
