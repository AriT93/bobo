package web

import (
	"context"
	"testing"
)

func BenchmarkPage(b *testing.B) {
	for b.Loop() {
		h := &host{}
		p, err := New(Options{Host: h})
		if err != nil {
			b.Fatal(err)
		}
		p.RT.Do(context.Background(), func() error { b.ReportMetric(float64(p.RT.Stats().Heap)/1e6, "MB-js"); return nil })
		p.RT.Close()
	}
}

// BenchmarkSort sorts strings and formats values, as tables of pages do.
func BenchmarkSort(b *testing.B) {
	p := open(b, nil, "<p>", options_{})
	p.eval(`const rnd = (seed => () => (seed = seed * 16807 % 2147483647) / 2147483647)(1)
		globalThis.data = {}
		for (const n of [10000, 50000, 300000]) data[n] = Array.from({length: n}, () => "k" + rnd().toFixed(4))
		globalThis.collator = new Intl.Collator()`)
	for _, c := range []struct{ name, src string }{
		{"less10k", `data[10000].slice().sort((a, b) => a < b ? -1 : a > b ? 1 : 0)`},
		{"localeCompare10k", `data[10000].slice().sort((a, b) => a.localeCompare(b))`},
		{"collator10k", `data[10000].slice().sort(collator.compare)`},
		{"collator50k", `data[50000].slice().sort(collator.compare)`},
		{"localeCompare300k", `data[300000].slice().sort((a, b) => a.localeCompare(b))`},
		{"collator300k", `data[300000].slice().sort(collator.compare)`},
		{"number10k", `for (let i = 0; i < 10000; i++) (i * 1234.5).toLocaleString()`},
		{"date10k", `for (let i = 0; i < 10000; i++) new Date(i * 1e7).toLocaleString()`},
		{"day10k", `for (let i = 0; i < 10000; i++) new Date(i * 1e7).toLocaleDateString()`},
	} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if got := p.eval(c.src + "; 1"); got != "1" {
					b.Fatal(got)
				}
			}
		})
	}
}
