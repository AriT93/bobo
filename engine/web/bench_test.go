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
