package js

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestIteratorBatchSafety(t *testing.T) {
	p := newPage(t, Options{MemoryLimit: 32 << 20})
	p.want(`[1].values().chunks(4294967295).next().value.join(',')`, `1`)
	p.want(`(() => { const helper = Object.getPrototypeOf([].values().map(x => x)); const batch = [1].values().chunks(1); return (Object.getPrototypeOf(batch) === helper) + '|' + Object.prototype.toString.call(batch); })()`, `true|[object Iterator Helper]`)
	p.want(`["\ud800"].values().join().charCodeAt(0).toString(16)`, `d800`)

	limited := newPage(t, Options{MemoryLimit: 16 << 20})
	limited.want(`(() => { try { return ["x".repeat(4_000_000)].values().join(); } catch (e) { return e.name; } })()`, `RangeError`)
	limited.want(`(function*(){ for (let i = 0; i < 5_000_000; i++) yield {}; })().includes(null)`, `false`)
}

func TestIteratorMethodsInterrupt(t *testing.T) {
	p := newPage(t, Options{})
	for _, src := range []string{
		`(function*(){ while (true) yield null; })().includes(1)`,
		`(function*(){ while (true) yield null; })().join()`,
		`(function*(){ while (true) yield 1; })().chunks(4294967295).next()`,
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		_, err := p.try(ctx, src)
		cancel()
		if !errors.Is(err, ErrInterrupted) {
			t.Errorf("%s: got %v, want ErrInterrupted", src, err)
		}
	}
}
