package jsrt

import (
	"runtime"
	"testing"
	"time"
)

func TestFeatures(t *testing.T) {
	for name, newVM := range enginesForTest {
		r := newVM()
		for feature, src := range map[string]string{
			"async generator": "(async function*(){yield 1})().next().then(v=>globalThis.a=v.value);0",
			"fields":          "new (class { #x=1; y=this.#x })().y",
			"lookbehind":      "/(?<=a)b/.test('ab')",
			"named groups":    " /(?<n>a)/.exec('a').groups.n",
			"WeakRef":         "typeof WeakRef",
			"Proxy":           "new Proxy({x:1},{}).x",
			"BigInt":          "2n**64n",
			"Intl":            "typeof Intl",
			"Temporal":        "typeof Temporal",
		} {
			result, err := r.Eval(src, time.Second)
			if feature == "async generator" && err == nil {
				result, err = r.Eval("a", time.Second)
			}
			t.Log(name, feature, result, err)
		}
		r.Close()
	}
}

func TestFootprint(t *testing.T) {
	for name, newVM := range enginesForTest {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := rss()
		vms := make([]Runtime, 100)
		for i := range vms {
			vms[i] = newVM()
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		t.Logf("%s heap=%d rss=%d per VM", name, (int64(after.HeapAlloc)-int64(before.HeapAlloc))/100, (int64(rss())-int64(start))/100)
		for _, vm := range vms {
			vm.Close()
		}
	}
}

func BenchmarkVM(b *testing.B) {
	scripts := workloads()
	for name, newVM := range enginesForTest {
		b.Run(name+"/startup", func(b *testing.B) {
			for range b.N {
				newVM().Close()
			}
		})
		for label, src := range scripts {
			b.Run(name+"/"+label, func(b *testing.B) {
				for range b.N {
					b.StopTimer()
					vm := newVM()
					b.StartTimer()
					_, err := vm.Eval(src, 0)
					b.StopTimer()
					vm.Close()
					if err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
			})
		}
	}
}
