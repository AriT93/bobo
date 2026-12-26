package jsrt

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/dop251/goja"
)

type Goja struct {
	*tree
	vm   *goja.Runtime
	pins map[int]*goja.Object
	dead *sync.Map
}

func NewGoja() *Goja {
	g := &Goja{tree: newTree(), dead: &sync.Map{}, vm: goja.New(), pins: map[int]*goja.Object{}}
	v := g.vm
	v.SetMaxCallStackSize(512)
	v.Set("call", func(op string, id, arg int, name string) (result string) {
		defer func() {
			if p := recover(); p != nil {
				panic(v.NewGoError(fmt.Errorf("%v", p)))
			}
		}()
		return g.call(op, id, arg, name)
	})
	v.Set("create", func(proto *goja.Object) *goja.Object {
		o := v.NewObject()
		id := g.add()
		o.SetPrototype(proto)
		o.DefineDataProperty("id", v.ToValue(id), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
		o.Set("listeners", v.NewArray())
		dead, freed := g.dead, &g.freed
		runtime.AddCleanup(o, func(id int) { dead.Store(id, true); freed.Add(1) }, id)
		if id%1024 == 0 {
			g.sweep()
		}
		return o
	})
	v.Set("state", func(o *goja.Object) goja.Value { return o.Get("listeners") })
	v.Set("pin", func(o *goja.Object) { g.pins[int(o.Get("id").ToInteger())] = o })
	v.Set("collection", func(id int, proto *goja.Object) goja.Value {
		o := v.NewObject()
		o.SetPrototype(proto)
		o.DefineDataProperty("id", v.ToValue(id), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
		return v.ToValue(v.NewProxy(o, &goja.ProxyTrapConfig{
			Get: func(target *goja.Object, key string, receiver goja.Value) goja.Value {
				if child := g.resolve(id, key); child != 0 {
					return g.pins[child]
				}
				if value := target.Get(key); value != nil {
					return value
				}
				return goja.Undefined()
			},
			Has: func(target *goja.Object, key string) bool {
				return g.resolve(id, key) != 0 || target.Get(key) != nil
			},
		}))
	})
	g.Exotic(g.lookup)
	install(g)
	return g
}

func (g *Goja) sweep() {
	g.dead.Range(func(id, _ any) bool { delete(g.nodes, id.(int)); g.dead.Delete(id); return true })
}
func (g *Goja) Collect()                                { runtime.GC(); g.sweep() }
func (g *Goja) Close()                                  { g.vm = nil; g.pins = nil }
func (g *Goja) Interrupt()                              { g.vm.Interrupt("interrupted") }
func (g *Goja) Limit(uint64) error                      { return errors.New("no per-runtime heap cap") }
func (g *Goja) Load(func(string) (string, error)) error { return errors.New("ES modules unsupported") }
func (g *Goja) Module(string, time.Duration) error      { return errors.New("ES modules unsupported") }
func (g *Goja) Buffer(name string, b []byte)            { g.vm.Set(name, g.vm.NewArrayBuffer(b)) }
func (g *Goja) Host(name string, f func(string) string) {
	g.vm.Set(name, func(s string) (result string) {
		defer func() {
			if p := recover(); p != nil {
				panic(g.vm.NewGoError(fmt.Errorf("%v", p)))
			}
		}()
		return f(s)
	})
}
func (g *Goja) Eval(src string, limit time.Duration) (string, error) {
	if limit > 0 {
		done := make(chan struct{})
		timer := time.AfterFunc(limit, func() { g.Interrupt(); close(done) })
		defer func() {
			if !timer.Stop() {
				<-done
			}
			g.vm.ClearInterrupt()
		}()
	}
	value, err := g.vm.RunString(src)
	if err != nil {
		return "", err
	}
	var result string
	if ex := g.vm.Try(func() { result = value.String() }); ex != nil {
		return "", ex
	}
	return result, nil
}

func (g *Goja) Class(name, body string) error {
	_, err := g.Eval("class "+name+" {"+body+"}", 0)
	return err
}

// Goja drains jobs when control returns from RunString.
func (g *Goja) Jobs() error { return nil }
