package jsrt

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func rss() uint64 {
	data, _ := os.ReadFile("/proc/self/statm")
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0
	}
	pages, _ := strconv.ParseUint(fields[1], 10, 64)
	return pages * uint64(os.Getpagesize())
}

func TestGC(t *testing.T) {
	for name, newVM := range enginesForTest {
		t.Run(name, func(t *testing.T) {
			r := newVM()
			var tr *tree
			switch vm := r.(type) {
			case *Quick:
				tr = vm.tree
			case *Goja:
				tr = vm.tree
			}
			check(t, r, `(()=>{let x=document.createElement();x.expando=17;document.appendChild(x)})()`, "undefined")
			sample := func(label string, expected int64) {
				for i := 0; i < 20; i++ {
					r.Collect()
					if tr.freed.Load() >= expected {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				t.Logf("%s created=%d freed=%d heap=%d rss=%d", label, tr.next, tr.freed.Load(), m.HeapAlloc, rss())
				if tr.freed.Load() != expected {
					t.Errorf("expected %d freed", expected)
				}
				check(t, r, "document.children[0].expando", "17")
			}
			sample("start", 0)
			for i := 1; i <= 10; i++ {
				if _, err := r.Eval("for(let i=0;i<100000;i++) document.createElement(); 0", 0); err != nil {
					t.Fatal(err)
				}
				sample("short", int64(i*100000))
			}
			check(t, r, `for(let i=0;i<10000;i++){let x=document.createElement();x.addEventListener("x",()=>x.name)}`, "undefined")
			sample("cycles", 1010000)
			r.Close()
			for i := 0; i < 20; i++ {
				runtime.GC()
				if tr.freed.Load() == int64(tr.next) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Logf("close freed=%d rss=%d", tr.freed.Load(), rss())
			if tr.freed.Load() != int64(tr.next) {
				t.Error("wrappers retained after close")
			}
		})
	}
}
