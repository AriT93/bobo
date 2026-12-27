package js

import (
	"runtime/debug"
	"strconv"
	"testing"
	"unsafe"
)

//go:noinline
func grow(n int) byte {
	var b [4096]byte
	if n > 0 {
		b[n%4096] = grow(n - 1)
	}
	return b[(n+1)%4096]
}

// recursion has scripts that make a Go function call itself through the engine
// with no script frame, or few, in between.
var recursion = map[string]string{
	"argument":    `host(g => host(g)); host(host)`,
	"self":        `self()`,
	"bound":       `self.bind()()`,
	"getter":      `Object.defineProperty(o, 'x', { get: getX }).x`,
	"setter":      `Object.defineProperty(o, 'x', { set: setX }).x = 1`,
	"exotic get":  `named.x`,
	"exotic set":  `named.y = 1`,
	"exotic has":  `'z' in named`,
	"exotic keys": `Object.keys(named)`,
	"exotic del":  `delete named.x`,
	"callback":    `[1].forEach(self)`,
	"map":         `each = () => 0; Array.from([1], self)`,
	"sort":        `[1, 2].sort(self)`,
	"replace":     `'a'.replace(/a/, self)`,
	"constructor": `new Rec`,
	"toString":    `o.toString = str; String(o)`,
	"toPrimitive": `o[Symbol.toPrimitive] = str; o + 1`,
	"valueOf":     `o.valueOf = num; +o`,
	"toJSON":      `o.toJSON = json; JSON.stringify(o)`,
	"proxy":       `new Proxy({}, { get: self }).x`,
	"apply":       `Reflect.apply(self, null, [])`,
	"iterator":    `o[Symbol.iterator] = iter; [...o]`,
	"instanceof":  `Object.defineProperty(o, Symbol.hasInstance, { value: inst }); 1 instanceof o`,
	"eval":        `evals()`,
	"generator":   `function* g() { yield* g2 } let g2 = { [Symbol.iterator]: iter2 }; [...g()]`,
}

func recursivePage(t *testing.T) (*page, *int, *uintptr) {
	p := newPage(t, Options{MemoryLimit: 256 << 20})
	deepest, low := new(int), new(uintptr)
	note := func() {
		var x byte
		if a := uintptr(unsafe.Pointer(&x)); *low == 0 || a < *low {
			*low = a
		}
		*deepest = max(*deepest, p.depth)
	}
	add := func(name string, f func(c *Call) (Value, error)) {
		if err := p.global(name, func(c *Call) (Value, error) { note(); return f(c) }); err != nil {
			t.Fatal(err)
		}
	}
	named := &Class{Name: "Named"}
	rec := &Class{Name: "Rec"}
	type thing struct{ _ int }
	named.Exotic = &Exotic{
		Names: func(any) []string { note(); return []string{"x"} },
		HasKey: func(o any, n string) bool {
			note()
			if n == "z" {
				v, _ := p.Wrapped(o)
				p.rl.Has(v, n)
			}
			return len(n) == 1
		},
		Named: func(rl *Realm, o any, n string) (Value, error) { note(); v, _ := rl.r.Wrapped(o); return rl.Get(v, n) },
		SetNamed: func(rl *Realm, o any, n string, x Value) error {
			note()
			v, _ := rl.r.Wrapped(o)
			return rl.Set(v, n, x)
		},
		DeleteNamed: func(rl *Realm, o any, n string) (bool, error) {
			note()
			v, _ := rl.r.Wrapped(o)
			return rl.Delete(v, n)
		},
	}
	rec.New = func(c *Call) (any, error) {
		note()
		if _, err := c.Realm.Construct(c.NewTarget()); err != nil {
			return nil, err
		}
		return &thing{}, nil
	}
	do(t, p.Runtime, func() error {
		self := func(name string) Value { v, _ := p.rl.Get(p.rl.Global(), name); return v }
		add("host", func(c *Call) (Value, error) { return c.Realm.Call(c.Arg(0), Undefined, self("host")) })
		add("self", func(c *Call) (Value, error) { return c.Realm.Call(self("self"), Undefined) })
		add("getX", func(c *Call) (Value, error) { return c.Realm.Get(c.This(), "x") })
		add("setX", func(c *Call) (Value, error) { return Undefined, c.Realm.Set(c.This(), "x", Int(1)) })
		add("str", func(c *Call) (Value, error) { s, err := c.Realm.ToString(c.This()); _ = s; return Int(1), err })
		add("num", func(c *Call) (Value, error) { _, err := c.Realm.ToNumber(c.This()); return Int(1), err })
		add("evals", func(c *Call) (Value, error) { return c.Realm.Eval("e", "evals()") })
		for name, src := range map[string]string{"json": "(o => JSON.stringify(o))", "iter": "(o => [...o])", "iter2": "(o => [...o])", "inst": "(o => 1 instanceof o)"} {
			add(name, func(c *Call) (Value, error) {
				f, err := c.Realm.Eval("h", src)
				if err != nil {
					return Value{}, err
				}
				return c.Realm.Call(f, Undefined, c.This())
			})
		}
		v, err := p.rl.Wrap(named, &thing{})
		if err != nil {
			return err
		}
		if err := p.rl.Install(rec); err != nil {
			return err
		}
		if err := p.rl.Set(p.rl.Global(), "named", v); err != nil {
			return err
		}
		_, err = p.rl.Eval("o", "var o = {}, each")
		return err
	})
	return p, deepest, low
}

// TestDepth checks that each kind of recursion ends with an error that scripts
// can catch, far below the 1 GB where Go ends the process.
func TestDepth(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1)) // a collection may move the stack
	done := make(chan struct{})
	go func() {
		defer close(done)
		grow(50000) // about 200 MB, so that the stack does not grow and move below
		var x byte
		base := uintptr(unsafe.Pointer(&x))
		worst, where := uintptr(0), ""
		for name, src := range recursion {
			p, deepest, low := recursivePage(t)
			for range 2 {
				got := p.run("try { " + src + "; 'no error' } catch (e) { e.name + ': ' + e.message }")
				if name != "exotic has" && got != "InternalError: stack overflow" && got != "SyntaxError: stack overflow" {
					t.Errorf("%s: %s", name, got)
				}
			}
			if *deepest < 500 || *deepest > maxDepth {
				t.Errorf("%s: depth %d", name, *deepest)
			}
			if used := base - *low; used > worst {
				worst, where = used, name
			}
			p.want("1 + 1", "2")
			p.Close()
		}
		t.Logf("most stack: %s, %d KB", where, worst>>10)
		if worst > 150<<20 {
			t.Error("too much Go stack")
		}
	}()
	<-done
}

func TestDepthOfJobs(t *testing.T) {
	var rejected []string
	p := newPage(t, Options{OnRejection: func(_ *Realm, r Rejection) { rejected = append(rejected, "x") }})
	do(t, p.Runtime, func() error {
		return p.global("self", func(c *Call) (Value, error) {
			f, _ := c.Realm.Get(c.Realm.Global(), "self")
			return c.Realm.Call(f, Undefined)
		})
	})
	p.run("Promise.resolve().then(self); Promise.resolve({ then: self }); 1")
	if len(rejected) != 2 {
		t.Error("rejections:", rejected)
	}
}

// chain is a loader whose modules import each other without end.
type chain struct{ dynamic bool }

func (chain) Resolve(_ *Realm, s, _ string) (string, error) { return s, nil }

func (l chain) Load(rl *Realm, url, _ string) (string, error) {
	n, err := strconv.Atoi(url)
	if err != nil {
		return "", err
	}
	next := strconv.Itoa(n + 1)
	if l.dynamic {
		_, err := rl.Import(next, "")
		return "", err
	}
	if n > 30000 {
		return "", nil
	}
	return "import '" + next + "'", nil
}

func TestDepthOfModules(t *testing.T) {
	for _, dynamic := range []bool{true, false} {
		p := newPage(t, Options{Loader: chain{dynamic}})
		p.run("var end; import('1').then(() => { end = 'loaded' }, e => { end = e.message })")
		if got := p.run("end"); dynamic && got == "undefined" || !dynamic && got != "stack overflow" {
			t.Error(dynamic, got)
		}
	}
}
