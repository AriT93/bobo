package js

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	q "modernc.org/libquickjs"
)

// attacks are scripts that try to exhaust time, memory or stack. Those that
// loop inside one built-in function are missing, see Gaps in README.md.
var attacks = []string{
	`while(true){}`,
	`JSON.parse("[".repeat(1000000))`,
	`JSON.parse("[".repeat(100000)+"]".repeat(100000)).length`,
	`eval("(".repeat(500000)+"1"+")".repeat(500000))`,
	`eval("[".repeat(200000)+"]".repeat(200000))`,
	`new RegExp("(".repeat(100000)+")".repeat(100000)).test("a")`,
	`/^(a+)+$/.test("a".repeat(40)+"b")`,
	`let a=[];for(let i=0;i<500000;i++)a=[a];a=null;1`,
	`let a=[];for(let i=0;i<100000;i++)a=[a];String(a)`,
	`let a=[];for(let i=0;i<100000;i++)a=[a];JSON.stringify(a)`,
	`let a=[];for(let i=0;i<100000;i++)a=[a];a.flat(Infinity)`,
	`let f=()=>1;for(let i=0;i<100000;i++)f=f.bind();f()`,
	`let p={};for(let i=0;i<100000;i++)p=new Proxy(p,{});p.x`,
	`let p={};for(let i=0;i<100000;i++)p=Object.create(p);p.x`,
	`host(g=>host(g));1`,
	`function r(){return host(r)};r()`,
	`Array.prototype.fill.call({length:2**53-1},1)`,
	`"a".repeat(2**29).length`,
	`let s="a";while(true)s+=s`,
	`2n**(2n**40n)`,
	`let x=3n**2000000n;x*x>1n`,
	`(3n**3000000n).toString().length`,
	`let b=[];while(true)b.push(new ArrayBuffer(1<<20))`,
	`let m=new Map();while(true)m.set({},{})`,
	`let a=Array.from({length:3e6},(_, i)=>i%7);a.sort();a.sort();1`,
	`let s="ab".repeat(1e7);s.replaceAll("a","ccc").length`,
	`let s="";for(let i=0;i<300000;i++)s=s+"x"+i;s.charCodeAt(5)`,
	`Promise.prototype.then=1;Array.prototype[Symbol.iterator]=1;Error.prototype=1;throw new Error("z")`,
	`let e=[];for(;;){try{for(;;)e.push(new Array(1e4).fill(1))}catch(x){e=[]}}`,
	`for(;;){try{(function f(){f()})()}catch(x){}}`,
	`let w=new WeakRef({});new FinalizationRegistry(()=>{for(;;);}).register({},1);1`,
	`new Function("a","b".repeat(10)+";return "+"a?".repeat(50000)+"1"+":1".repeat(50000))(1)`,
	`"x".padEnd(2**28).split("").length`,
	`Atomics.wait(new Int32Array(new SharedArrayBuffer(8)),0,0)`,
	`new Uint8Array(1e8).sort().length`,
	`let o={};for(let i=0;i<2e6;i++)o["k"+i]=i;1`,
}

func TestAttacks(t *testing.T) {
	if raceEnabled {
		t.Skip("one goroutine, and too slow with the race detector")
	}
	for _, src := range attacks {
		t.Run("", func(t *testing.T) {
			p := newPage(t, Options{MemoryLimit: 64 << 20})
			do(t, p.Runtime, func() error {
				return p.global("host", func(c *Call) (Value, error) {
					f, _ := c.Realm.Get(c.Realm.Global(), "host")
					return c.Realm.Call(c.Arg(0), Undefined, f)
				})
			})
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := p.try(ctx, "{"+src+"\n}") // a block, so that let keeps nothing
			var e *Exception
			if err != nil && !errors.Is(err, ErrInterrupted) && !errors.As(err, &e) {
				t.Errorf("%s: %v", src, err)
			}
			if d := time.Since(start); d > 20*time.Second { // slow machines
				t.Errorf("%s: %v", src, d)
			}
			p.want("1 + 1", "2")
			if strings.Contains(src, "n**") {
				p.Close() // the engine leaks a BigInt that grows too large
			}
		})
	}
}

// TestFailedAllocation fails one allocation after the other. The engine is not
// always correct after that, but the process must go on.
func TestFailedAllocation(t *testing.T) {
	broken := 0
	for _, src := range []string{
		`eval("(".repeat(200) + "1" + ")".repeat(200))`,
		`eval("class A { #x = 1; static y = 2; get z() { return this.#x } }; function* g() { yield* [1, 2] }; [...g()].map((x) => new A().z + x)")`,
		`new RegExp("(a|b)c[^x]d?".repeat(20)).test("abc".repeat(30)); "abcabc".replace(/b(c)/g, (m, x) => x + m)`,
		`JSON.parse(JSON.stringify({ a: [1, 2, { b: 3 }], c: "x".repeat(50) }))`,
		`let m = new Map; for (let i = 0; i < 50; i++) m.set({}, [i]); [...m].length`,
		`let a = []; for (let i = 0; i < 50; i++) a.push({ i }); a.sort((x, y) => y.i - x.i); a.flat().concat(a).join()`,
		`(3n ** 500n).toString() + 2n ** 99n / 7n`,
		`Promise.all([1, Promise.resolve(2)]).then((x) => { throw x }); (async () => { for await (let x of [1, 2]); })()`,
		`new Uint8Array(100).map((x) => x + 1).toReversed().join(); "é".normalize("NFD") + encodeURIComponent("ü") + new Date(0)`,
		`new FinalizationRegistry(() => 1).register({}, 1); new WeakMap([[{}, 1]]); Array.prototype.fill.call({ length: 99 }, 1)`,
	} {
		for n, more := int64(1), true; more; n++ {
			r, err := New(Options{})
			if err != nil {
				t.Fatal(err)
			}
			var rl *Realm
			do(t, r, func() error { rl, err = r.NewRealm(); return err })
			err = r.Do(t.Context(), func() error {
				r.heap.failAt, r.heap.once = r.heap.allocs+n, true
				defer func() { more = r.heap.allocs >= r.heap.failAt }()
				_, err := rl.Eval("x", "{"+src+"}")
				return err
			})
			var e *Exception
			if errors.Is(err, ErrBroken) {
				broken++
			} else if err != nil && !errors.As(err, &e) {
				t.Errorf("%s: allocation %d: %v", src, n, err)
			}
			r.Close()
		}
	}
	t.Log("broken runtimes:", broken)
}

// overrun runs a script past its time and tells whether a watchdog sees that.
func overrun(t *testing.T, p *page) bool {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	stop, late := make(chan struct{}), make(chan bool, 1)
	go func() { // what a host does before it ends the process
		for {
			select {
			case <-stop:
				late <- false
				return
			case <-time.After(time.Millisecond):
				if p.Overdue() > 50*time.Millisecond {
					late <- true
					return
				}
			}
		}
	}()
	p.try(ctx, "new Array(2 ** 24).indexOf(1)") // does not poll, but ends
	close(stop)
	return <-late
}

func TestOverdue(t *testing.T) {
	p := newPage(t, Options{})
	if d := p.Overdue(); d != 0 {
		t.Error("idle:", d)
	}
	// On a busy machine the time can be up before the script starts, and it
	// then ends at once.
	seen := false
	for range 20 {
		if seen = overrun(t, p); seen {
			break
		}
	}
	if !seen {
		t.Error("the watchdog saw nothing")
	}
	if d := p.Overdue(); d != 0 {
		t.Error("after Do:", d)
	}

	// Close counts too, and a run that is in time is not late.
	err := p.Do(t.Context(), func() error {
		if d := p.Overdue(); d != 0 {
			t.Error("in time:", d)
		}
		p.Close()
		if p.Overdue() == 0 {
			t.Error("Close does not count")
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

// A size with the top bit set is not a negative one.
func TestHugeRealloc(t *testing.T) {
	p := newPage(t, Options{})
	do(t, p.Runtime, func() error {
		b := q.Xjs_malloc_rt(p.tls, p.rt, 64)
		defer func() { q.Xjs_free_rt(p.tls, p.rt, b) }()
		for _, size := range []uint64{1 << 63, 1<<63 + 4096, 1<<64 - 4096} {
			if n := q.Xjs_realloc_rt(p.tls, p.rt, b, q.Tsize_t(size)); n != 0 {
				t.Errorf("%#x: %#x", size, n)
				b = n
			}
		}
		return nil
	})
}
