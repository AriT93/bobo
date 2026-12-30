package js

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// node is a small tree with listeners.
type node struct {
	parent    *node
	children  []*node
	listeners map[string][]*Ref
	twin      *node // kept alive one way
}

func (n *node) root() *node {
	for n.parent != nil {
		n = n.parent
	}
	return n
}

func (n *node) TraceJS(t Trace) {
	t.Group(n.root())
	if n.twin != nil {
		t.Keep(n.twin)
	}
}

func (n *node) remove() {
	if n.parent == nil {
		return
	}
	for i, c := range n.parent.children {
		if c == n {
			n.parent.children = append(n.parent.children[:i:i], n.parent.children[i+1:]...)
			break
		}
	}
	n.parent = nil
}

type list struct{ of *node }

func (l *list) TraceJS(t Trace) { t.Keep(l.of.root()) }

func nodeOf(c *Call) (*node, error) {
	x, err := c.Receiver(targetClass)
	if err != nil {
		return nil, err
	}
	return x.(*node), nil
}

func nodeArg(c *Call, i int) (*node, error) {
	x, class := c.Realm.Runtime().Unwrap(c.Arg(i))
	if x == nil || !class.Is(nodeClass) {
		return nil, TypeErrorf("argument %d is not a Node", i+1)
	}
	return x.(*node), nil
}

func wrapNode(rl *Realm, n *node) (Value, error) {
	if n == nil {
		return Null, nil
	}
	return rl.Wrap(nodeClass, n)
}

var targetClass, nodeClass, listClass *Class

func init() {
	targetClass = &Class{Name: "Target", Members: []*Member{
		{Name: "on", Length: 2, Call: func(c *Call) (Value, error) {
			n, err := nodeOf(c)
			if err != nil {
				return Value{}, err
			}
			name, err := c.Realm.ToString(c.Arg(0))
			if err != nil {
				return Value{}, err
			}
			ref, err := c.Realm.Runtime().NewRef(n, c.Arg(1))
			if err != nil {
				return Value{}, err
			}
			if n.listeners == nil {
				n.listeners = map[string][]*Ref{}
			}
			n.listeners[name] = append(n.listeners[name], ref)
			return Value{}, nil
		}},
		{Name: "fire", Length: 1, Call: func(c *Call) (Value, error) {
			n, err := nodeOf(c)
			if err != nil {
				return Value{}, err
			}
			name, err := c.Realm.ToString(c.Arg(0))
			if err != nil {
				return Value{}, err
			}
			for _, ref := range n.listeners[name] {
				if f, ok := ref.Value(); ok {
					if _, err := c.Realm.Call(f, c.This(), c.Arg(1)); err != nil {
						return Value{}, err
					}
				}
			}
			return Value{}, nil
		}},
		{Name: "off", Call: func(c *Call) (Value, error) {
			n, err := nodeOf(c)
			if err == nil {
				n.listeners = nil
			}
			return Value{}, err
		}},
	}}

	nodeClass = &Class{Name: "Node", Parent: targetClass, New: func(*Call) (any, error) { return &node{}, nil },
		Members: []*Member{
			{Name: "ELEMENT", Value: Int(1)},
			{Name: "secret", Unforgeable: true, Get: func(c *Call) (Value, error) { return Int(42), nil }},
			{Name: "parent", Get: func(c *Call) (Value, error) {
				n, err := nodeOf(c)
				if err != nil {
					return Value{}, err
				}
				return wrapNode(c.Realm, n.parent)
			}},
			{Name: "twin", Set: func(c *Call) (Value, error) {
				n, err := nodeOf(c)
				if err == nil {
					n.twin, err = nodeArg(c, 0)
				}
				return Value{}, err
			}},
			{Name: "children", Get: func(c *Call) (Value, error) {
				n, err := nodeOf(c)
				if err != nil {
					return Value{}, err
				}
				return c.Realm.Wrap(listClass, &list{n})
			}},
			{Name: "append", Length: 1, Call: func(c *Call) (Value, error) {
				n, err := nodeOf(c)
				if err != nil {
					return Value{}, err
				}
				child, err := nodeArg(c, 0)
				if err != nil {
					return Value{}, err
				}
				if child == n.root() {
					return Value{}, TypeErrorf("would make a cycle")
				}
				child.remove()
				child.parent = n
				n.children = append(n.children, child)
				return c.Arg(0), nil
			}},
			{Name: "remove", Call: func(c *Call) (Value, error) {
				n, err := nodeOf(c)
				if err == nil {
					n.remove()
				}
				return Value{}, err
			}},
		}}
	listClass = &Class{Name: "List", Members: []*Member{
		{Name: "length", Get: func(c *Call) (Value, error) {
			l, err := c.Receiver(listClass)
			if err != nil {
				return Value{}, err
			}
			return Int(int32(len(l.(*list).of.children))), nil
		}},
		{Name: "item", Call: func(c *Call) (Value, error) { return Null, nil }},
	}, Exotic: &Exotic{
		Len: func(o any) uint32 { return uint32(len(o.(*list).of.children)) },
		Index: func(rl *Realm, o any, i uint32) (Value, error) {
			return wrapNode(rl, o.(*list).of.children[i])
		},
	}}
}

func nodePage(t *testing.T, opt Options) (*page, *node) {
	t.Helper()
	p := newPage(t, opt)
	doc := &node{}
	do(t, p.Runtime, func() error {
		for _, c := range []*Class{targetClass, nodeClass, listClass} {
			if err := p.rl.Install(c); err != nil {
				return err
			}
		}
		v, err := p.rl.Wrap(nodeClass, doc)
		if err != nil {
			return err
		}
		if err := p.Pin(doc); err != nil {
			return err
		}
		p.global("gc", func(*Call) (Value, error) { p.Collect(); return Value{}, nil })
		return p.rl.Set(p.rl.Global(), "doc", v)
	})
	return p, doc
}

func (p *page) wrapped() int {
	n := 0
	do(p.t, p.Runtime, func() error {
		p.Collect()
		n = p.Stats().Wrappers
		return nil
	})
	return n
}

func TestClass(t *testing.T) {
	p, _ := nodePage(t, Options{})
	for src, want := range map[string]string{
		"Object.prototype.toString.call(doc)": "[object Node]",
		"doc instanceof Target && doc.constructor === Node && Object.getPrototypeOf(Node) === Target": "true",
		"Node.name + Node.length + Node.ELEMENT + doc.ELEMENT":                                        "Node011",
		"Object.keys(Node.prototype).join()":                                                          "ELEMENT,parent,twin,children,append,remove",
		"let d = Object.getOwnPropertyDescriptor(doc, 'secret'); [d.configurable, d.get.name, doc.secret, d.get === Object.getOwnPropertyDescriptor(new Node, 'secret').get]": "false,get secret,42,true",
		"try { new Target } catch (e) { e.name + e.message }":                                             "TypeErrorIllegal constructor",
		"try { Node() } catch (e) { e.name }":                                                             "TypeError",
		"try { Node.prototype.parent } catch (e) { e.message }":                                           "Illegal invocation",
		"try { Node.prototype.remove.call({}) } catch (e) { e.message }":                                  "Illegal invocation",
		"try { Target.prototype.on.call(doc.children) } catch (e) { e.message }":                          "Illegal invocation",
		"try { Node.prototype.remove.call(new Proxy(doc, {})) } catch (e) { e.message }":                  "Illegal invocation",
		"class X extends Node { get y() { return 5 } } let x = new X; [x.y, x instanceof Node, x.parent]": "5,true,",
		"(() => { 'use strict'; try { doc.parent = 1 } catch (e) { return e.name } })()":                  "TypeError",
	} {
		p.want("{"+src+"}", want)
	}
}

func TestIdentity(t *testing.T) {
	p, doc := nodePage(t, Options{})
	p.run("{ let n = doc.append(new Node); n.tag = 'first'; let m = n.append(new Node); m.tag = 'second'; n = new Node; n.tag = 'lost' }")
	if n := p.wrapped(); n != 3 {
		t.Error("wrappers", n)
	}
	p.want("doc.children[0].tag + doc.children[0].children[0].tag", "firstsecond")
	p.want("doc.children[0] === doc.children[0] && doc.children !== doc.children", "true")
	// A script that holds only the child keeps the parent's properties.
	p.run("var child = doc.children[0].children[0]")
	doc.children[0].remove()
	if n := p.wrapped(); n != 3 {
		t.Error("detached wrappers", n)
	}
	p.want("gc(); child.parent.tag", "first")
	p.run("child = null")
	if n := p.wrapped(); n != 1 {
		t.Error("after drop", n)
	}
	// A one-way edge: doc keeps twin, twin does not keep its keeper.
	p.run("{ let a = new Node; a.tag = 'twin'; doc.twin = a; new Node().twin = doc }")
	if n := p.wrapped(); n != 2 {
		t.Error("one way", n)
	}
	if v := doc.twin; v == nil {
		t.Error("no twin")
	}
	// A live list keeps the tree that it shows.
	p.run("var l; { let r = new Node; r.append(new Node).tag = 'in list'; l = r.children }")
	p.want("gc(); l[0].tag + l.length", "in list1")
	p.run("l = null")
	do(t, p.Runtime, func() error { p.Unpin(doc); return p.rl.Set(p.rl.Global(), "doc", Null) })
	if n := p.wrapped(); n != 0 {
		t.Error("at the end", n)
	}
}

func TestListenerCycles(t *testing.T) {
	p, doc := nodePage(t, Options{})
	p.run(`for (let i = 0; i < 20000; i++) {
		let a = new Node, b = new Node, wm = new WeakMap;
		a.append(b);
		a.on('x', () => [a, b, i]); b.on('x', () => a);
		b.expando = { a, f: () => b };
		wm.set(a, 1);
	}`)
	if n := p.wrapped(); n != 1 {
		t.Error("cycles leaked", n)
	}
	p.run(`{ let a = doc.append(new Node); a.on('hit', x => print('hit', x, a === doc.children[0])) }; gc(); doc.children[0].fire('hit', 5)`)
	p.wantOut("hit 5 true")

	// Dropping listeners in Go releases them, and a function that is
	// registered twice has one Ref.
	p.run("{ let f = () => 1; doc.on('a', f); doc.on('b', f); doc.on('c', () => 1) }")
	if doc.listeners["a"][0] != doc.listeners["b"][0] || doc.listeners["a"][0] == doc.listeners["c"][0] {
		t.Error("identity of refs")
	}
	p.run("doc.off()")
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		runtime.GC()
		time.Sleep(time.Millisecond)
		p.wrapped()
		if len(p.wrappers[doc].slots) == 0 {
			break
		}
	}
	if n := len(p.wrappers[doc].slots); n != 0 {
		t.Error("refs left", n)
	}
	// A Ref whose owner died gives nothing.
	var ref *Ref
	n := &node{}
	do(t, p.Runtime, func() error {
		p.rl.Wrap(nodeClass, n)
		v, _ := p.rl.NewObject()
		ref, _ = p.NewRef(n, v)
		if _, err := p.NewRef(&node{}, v); err == nil {
			t.Error("a ref needs a wrapped owner")
		}
		return nil
	})
	p.wrapped()
	do(t, p.Runtime, func() error {
		if _, ok := ref.Value(); ok {
			t.Error("ref outlived its owner")
		}
		ref.Release()
		return nil
	})
}

func TestTracePanic(t *testing.T) {
	bad := false
	p, _ := nodePage(t, Options{OnPanic: func(any, []byte) { bad = true }})
	n := &badNode{}
	class := &Class{Name: "Bad"}
	do(t, p.Runtime, func() error {
		if _, err := p.rl.Wrap(class, n); err != nil {
			return err
		}
		p.Pin(n)
		p.run2("doc.append(new Node).tag = 'kept'")
		n.panics = true
		p.Collect()
		n.panics = false
		return nil
	})
	if !bad {
		t.Error("panic not reported")
	}
	p.want("gc(); doc.children[0].tag", "kept")
}

type badNode struct{ panics bool }

func (b *badNode) TraceJS(Trace) {
	if b.panics {
		panic("trace")
	}
}

// run2 is run inside Do.
func (p *page) run2(src string) {
	if _, err := p.rl.Eval("", src); err != nil {
		p.t.Error(err)
	}
}

func TestRealms(t *testing.T) {
	p, doc := nodePage(t, Options{})
	win := &node{}
	winClass := &Class{Name: "Window", Parent: targetClass, Global: true, Members: []*Member{
		{Name: "self", Get: func(c *Call) (Value, error) {
			w, err := c.Receiver(targetClass)
			if err != nil {
				return Value{}, err
			}
			v, _ := c.Realm.Runtime().Wrapped(w)
			return v, nil
		}},
	}}
	var frame *Realm
	do(t, p.Runtime, func() (err error) {
		if frame, err = p.NewRealm(); err != nil {
			return err
		}
		frame.Exposure = "Window"
		if err := frame.SetGlobal(winClass, win); err != nil {
			return err
		}
		if err := frame.Install(&Class{Name: "Hidden", Exposed: []string{"Worker"}}); err != nil {
			return err
		}
		if _, err := frame.Eval("", `
			var tag = 'frame';
			on('x', () => tag);
			function make() { return { self, f: () => tag + (self === globalThis) + typeof Hidden + (globalThis instanceof EventTargetOf) } }
			var EventTargetOf = Object.getPrototypeOf(Object.getPrototypeOf(globalThis)).constructor`); err != nil {
			return err
		}
		g := frame.Global()
		if v, _ := p.Unwrap(g); v != win {
			t.Error("global does not unwrap")
		}
		f, err := frame.Get(g, "make")
		if err != nil {
			return err
		}
		o, err := frame.Call(f, Undefined)
		if err != nil {
			return err
		}
		p.rl.Set(p.rl.Global(), "o", o)
		p.rl.Set(p.rl.Global(), "w", g)
		return nil
	})
	p.want("gc(); [o.f(), o.self === w, w.self === w, w.Array === Array, new w.Array instanceof Array]", "frametrueundefinedtrue,true,true,false,false")
	do(t, p.Runtime, func() error { frame.Release(); return nil })
	p.want("gc(); [o.f(), w.self === w]", "frametrueundefinedtrue,true")
	// A wrapper that is made in a frame keeps its realm usable.
	do(t, p.Runtime, func() error {
		n := &node{}
		if _, err := frame.Wrap(nodeClass, n); err != nil {
			return err
		}
		n.parent = doc
		doc.children = append(doc.children, n)
		return nil
	})
	p.run("o = w = null; gc()")
	if !frame.Alive() {
		t.Error("the frame's node should keep it")
	}
	doc.children[0].remove()
	p.run("gc(); gc()")
	if frame.Alive() {
		t.Error("frame leaked")
	}
	err := p.Do(context.Background(), func() error { _, err := frame.Eval("", "1"); return err })
	if err == nil {
		t.Error("use of a dead realm")
	}
	// Many frames come and go.
	for i := range 200 {
		do(t, p.Runtime, func() error {
			f, err := p.NewRealm()
			if err != nil {
				return err
			}
			if err := f.SetGlobal(winClass, &node{}); err != nil {
				return err
			}
			if _, err := f.Eval("", "var a = { get x() { return a } }; on('x', () => a); class Q { #p = globalThis }; new Q"); err != nil {
				return err
			}
			if i%2 == 0 {
				p.rl.Set(p.rl.Global(), "last", f.Global())
			}
			f.Release()
			return nil
		})
	}
	p.run("last = null; gc()")
	if n := len(p.realms); n != 1 {
		t.Error("realms left", n)
	}
}

type bag struct {
	m     map[string]string
	items []string
}

func TestExotic(t *testing.T) {
	str := func(rl *Realm, s string) (Value, error) { return rl.NewString(s) }
	exotic := Exotic{
		Len:   func(o any) uint32 { return uint32(len(o.(*bag).items)) },
		Index: func(rl *Realm, o any, i uint32) (Value, error) { return str(rl, o.(*bag).items[i]) },
		SetIndex: func(rl *Realm, o any, i uint32, v Value) error {
			s, err := rl.ToString(v)
			if b := o.(*bag); err == nil && int(i) < len(b.items) {
				b.items[i] = s
			} else if err == nil {
				b.items = append(b.items, s)
			}
			return err
		},
		Names: func(o any) (names []string) {
			for k := range o.(*bag).m {
				names = append(names, k)
			}
			return names
		},
		HasKey: func(o any, k string) bool { _, ok := o.(*bag).m[k]; return ok },
		Named:  func(rl *Realm, o any, k string) (Value, error) { return str(rl, o.(*bag).m[k]) },
		SetNamed: func(rl *Realm, o any, k string, v Value) error {
			s, err := rl.ToString(v)
			if err == nil {
				o.(*bag).m[k] = s
			}
			return err
		},
		DeleteNamed: func(_ *Realm, o any, k string) (bool, error) { delete(o.(*bag).m, k); return true, nil },
	}
	readOnly := exotic
	readOnly.SetIndex, readOnly.SetNamed, readOnly.DeleteNamed, readOnly.HiddenNames = nil, nil, nil, true
	method := &Member{Name: "method", Call: func(*Call) (Value, error) { return Int(1), nil }}
	p := newPage(t, Options{})
	bags := map[string]*bag{}
	do(t, p.Runtime, func() error {
		for name, class := range map[string]*Class{
			"b": {Name: "Bag", Exotic: &exotic, Members: []*Member{method}},
			"r": {Name: "ReadOnly", Exotic: &readOnly, Members: []*Member{method}},
		} {
			bags[name] = &bag{map[string]string{"k": "v", "method": "hidden"}, []string{"x", "y"}}
			v, err := p.rl.Wrap(class, bags[name])
			if err != nil {
				return err
			}
			if err := p.rl.Set(p.rl.Global(), name, v); err != nil {
				return err
			}
		}
		return nil
	})
	p.want("[b[0], b['1'], b[2], b.k, typeof b.method, '0' in b, 2 in b, 'k' in b, 'z' in b]", "x,y,,v,function,true,false,true,false")
	p.want("Object.keys(b).join() + Object.keys(r) + Object.getOwnPropertyNames(r)", "0,1,k0,10,1,k")
	p.want("b[0] = 'X'; b[5] = 'Z'; b.n = 7; b.constructor === undefined ? '' : [b.length, b[2], b.n]", ",Z,7")
	if bags["b"].m["n"] != "7" {
		t.Error("named setter")
	}
	p.want("[delete b.n, b.n, delete b.zzz, delete b[0], delete b[99]]", "true,,true,false,true")
	p.want("(() => { 'use strict'; let out = []; for (let f of [() => r[0] = 1, () => r.k = 1, () => delete r.k, () => delete r[0], () => Object.defineProperty(b, 'g', { get() {} })]) try { f(); out.push('ok') } catch (e) { out.push(e.name) } return out.join() })()",
		"TypeError,TypeError,TypeError,TypeError,TypeError")
	p.want("r.free = 1; r[7] = 1; r.free + ',' + r[7]", "1,undefined")
	p.want("JSON.stringify([Object.getOwnPropertyDescriptor(b, 'k'), Object.getOwnPropertyDescriptor(r, 'k')])",
		`[{"value":"v","writable":true,"enumerable":true,"configurable":true},{"value":"v","writable":false,"enumerable":false,"configurable":true}]`)
	p.want("Object.setPrototypeOf(b, null); b.method", "hidden")
	p.want("let s = Symbol(); b[s] = 1; b[s] + String(b['4294967295'])", "1undefined")
}

// TestHostile throws, re-enters and frees things from every callback.
func TestHostile(t *testing.T) {
	p, _ := nodePage(t, Options{MemoryLimit: 64 << 20})
	p.run(`
		Object.prototype.get = Object.prototype.value = Object.prototype.type = 1;
		Function.prototype.call = Function.prototype.apply = null;
		Array.prototype[Symbol.iterator] = () => { throw 1 };
		Reflect.apply = Object.defineProperty = null;
		globalThis.Node = null;
	`)
	for _, src := range []string{
		`let n = doc.append(new doc.constructor); n.on('x', () => { n.remove(); n.off(); n = null; gc(); gc() }); n.fire('x'); 'ok'`,
		`let n = new doc.constructor; n.on({ toString() { n = null; gc(); return 'x' } }, () => 1); 'ok'`,
		`let n = new doc.constructor; n.on('x', x => { gc(); throw x }); try { n.fire('x', { a: n }) } catch (e) { e.a = null; gc() } 'ok'`,
		`let depth = 0, n = new doc.constructor; n.on('x', () => { depth++; n.fire('x') }); try { n.fire('x') } catch (e) { n = null; gc() } depth > 10 ? 'ok' : depth`,
		`class E extends doc.constructor { constructor() { super(); gc(); throw 'e' } } for (let i = 0; i < 100; i++) try { new E } catch {} gc(); 'ok'`,
		`let nt = new Proxy(function () {}, { get(t, k) { gc(); if (k === 'prototype') throw 'p'; return t[k] } }); try { Reflect.construct(doc.constructor, [], nt) } catch (e) { e === 'p' ? 'ok' : e }`,
		`let n = new doc.constructor; n.on('x', function f() { this.off(); for (let i = 0; i < 1000; i++) this.on('y' + i, () => this) ; gc() }); n.fire('x'); 'ok'`,
		`let r = new FinalizationRegistry(() => { gc() }); for (let i = 0; i < 1000; i++) { let n = new doc.constructor; r.register(n, n.constructor); n.w = new WeakRef(n) } gc(); 'ok'`,
		`function* g() { let n = new doc.constructor; n.g = this; try { yield n } finally { gc() } } let it = g(); it.next(); it = null; gc(); 'ok'`,
		`(async () => { let n = new doc.constructor; n.p = Promise.resolve(n); await n.p; gc(); await null; n.on('x', () => n) })(); gc(); 'ok'`,
	} {
		p.want("{"+src+"}", "ok")
	}
	if n := p.wrapped(); n > 2 {
		t.Error("wrappers left", n)
	}
}

const stress = `
	let live = [];
	for (let i = 0; i < 300; i++) {
		let a = new Node, b = new Node, s = 'str' + i;
		a.append(b); b.on('x', () => [a, s]); a.o = { b, list: a.children };
		live.push(new WeakRef(a), [b], new Map([[a, s]]));
		if (i % 3 == 0) doc.append(a);
		if (i % 7 == 0) { live.length = 0; b.fire('x') }
		if (i % 11 == 0 && doc.children[0]) doc.children[0].remove();
		try { a.fire({ toString() { throw a } }) } catch (e) { e.err = [e] }
		Promise.reject(a).catch(e => e.append(new Node));
	}
	live.length`

// TestGCEverywhere collects garbage at every call and loop of the script.
func TestGCEverywhere(t *testing.T) {
	p, _ := nodePage(t, Options{})
	p.pollGC = true
	do(t, p.Runtime, func() error { p.pollSoon(); return nil })
	if testing.Short() || raceEnabled {
		p.run("{" + strings.Replace(stress, "300", "20", 1) + "}")
		return
	}
	p.run("{" + stress + "}")
	p.run(`{ let s = [3, 1, 2].sort((a, b) => a - b).map(x => new Node).concat([...new Set([1, 2])]);
		for (let [k, v] of Object.entries({ a: s, b: s })) 'abc'.replace(/b/g, () => new Node);
		JSON.parse('[{"a":[1]}]', function (k, v) { return v });
		(async function* () { yield new Node; yield* [new Node] })().next().then(x => x.value.append(new Node));
		class A { static #x = new Node; static get x() { return A.#x } } A.x;
		Reflect.construct(Array, [], class extends Array {}); 1 }`)
}

func TestWeakMap(t *testing.T) {
	p, _ := nodePage(t, Options{})
	p.run("var wm = new WeakMap; for (let i = 0; i < 100; i++) { let n = new Node; wm.set(n, {}); n.on('x', () => n) }")
	if n := p.wrapped(); n != 1 {
		t.Error("weak keys kept", n)
	}
	p.run("wm.set({}, 1); { let n = new Node; wm.set(n, { n }) }")
	if n := p.wrapped(); n != 2 {
		t.Error("QuickJS now collects values that refer to their key; update README.md", n)
	}
}

// TestLateCall uses what a host function got after it returned.
func TestLateCall(t *testing.T) {
	p, _ := nodePage(t, Options{})
	other, _ := nodePage(t, Options{})
	var call *Call
	var v Value
	do(t, p.Runtime, func() error {
		p.global("leak", func(c *Call) (Value, error) { call = c; return Value{}, nil })
		p.run2("leak({}, {})")
		if call.Len() != 0 || !call.Arg(0).IsUndefined() || !call.This().IsUndefined() {
			t.Error("call outlived its frame")
		}
		v = p.rl.Global()
		err := other.Do(context.Background(), func() error { _, err := other.rl.ToString(v); return err })
		if err == nil {
			t.Error("value of another runtime accepted")
		}
		return nil
	})
}

// TestCloseInside closes the runtime from a host function.
func TestCloseInside(t *testing.T) {
	p, _ := nodePage(t, Options{})
	do(t, p.Runtime, func() error {
		return p.global("closeAll", func(c *Call) (Value, error) { p.Close(); p.Close(); return c.Realm.NewString("x") })
	})
	if _, err := p.try(context.Background(), "try { closeAll() } finally { print('no') } for(;;);"); !errors.Is(err, ErrInterrupted) {
		t.Error(err)
	}
	p.wantOut()
	if !p.closed || p.Do(context.Background(), func() error { return nil }) != ErrClosed {
		t.Error("not closed")
	}
}

// TestFailingAllocations makes the nth allocation and all later ones fail, at
// many points. Nothing may leak or be freed twice; closeClean checks that.
func TestFailingAllocations(t *testing.T) {
	rounds := 150
	if testing.Short() {
		rounds = 20
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range rounds {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			p, _ := nodePage(t, Options{})
			p.heap.failAt = p.heap.allocs + 1 + rnd.Int64N(120)
			p.try(context.Background(), "{"+stress+"}")
			do(t, p.Runtime, func() error {
				// A few host operations with no memory left.
				if o, err := p.rl.NewObject(); err == nil {
					p.rl.Set(o, "long name for a property", o)
				}
				p.rl.NewArrayBuffer(make([]byte, 100_000))
				p.rl.NewPromise()
				p.rl.NewFunction("f", 0, nil)
				return nil
			})
			p.heap.failAt = 0
			p.want("1", "1")
			p.wrapped()
		})
	}
}

// interruptible is stress with calls of gc between the statements of its body.
var interruptible = strings.ReplaceAll(stress, ";\n\t\t", "; gc();\n")

// TestRandomInterrupts stops a script at many points.
func TestRandomInterrupts(t *testing.T) {
	rounds := 150
	if testing.Short() {
		rounds = 20
	}
	for i := range rounds {
		p, _ := nodePage(t, Options{})
		ctx, cancel := context.WithCancel(context.Background())
		n := 0
		do(t, p.Runtime, func() error {
			return p.global("gc", func(*Call) (Value, error) {
				if n++; n == i {
					cancel()
				}
				if n%5 == 0 {
					p.Collect()
				}
				return Value{}, nil
			})
		})
		if _, err := p.try(ctx, "{"+interruptible+"}"); i > 0 && err != ErrInterrupted {
			t.Fatal("not interrupted: ", err)
		}
		cancel()
		p.want("1", "1")
		closeClean(t, p.Runtime)
	}
}

// TestCreateDestroy measures memory over many runtimes, half of them closed
// in the middle of things.
func TestCreateDestroy(t *testing.T) {
	rounds := 400
	if testing.Short() || raceEnabled {
		rounds = 40
	}
	var first, last int64
	start := time.Now()
	for i := range rounds {
		p, _ := nodePage(t, Options{MemoryLimit: 16 << 20})
		switch i % 4 {
		case 0:
			p.run("{" + stress + "}")
		case 1:
			p.try(context.Background(), "let a = []; for(;;) a.push(new Node, 'x'.repeat(1000))")
		case 2:
			ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
			p.try(ctx, "for(;;) { let n = new Node; n.on('x', () => n) }")
			cancel()
		case 3:
			p.run("globalThis.x = {}; doc.append(new Node).on('x', () => x)")
		}
		p.Close()
		if i == rounds/4 {
			first = rss(t)
		}
	}
	last = rss(t)
	t.Logf("%d runtimes, %v each, rss %d KiB after a quarter, %d KiB at the end", rounds, time.Since(start)/time.Duration(rounds), first, last)
	if first > 0 && last > first+64<<10 {
		t.Error("memory grows")
	}
	left := 0
	heaps.Range(func(any, any) bool { left++; return true })
	runtimes.Range(func(any, any) bool { left++; return true })
	if left != 0 {
		t.Error("registered runtimes", left)
	}
}

// rss returns the resident memory of the process in KiB, or 0 if unknown.
func rss(t *testing.T) int64 {
	runtime.GC()
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Log("no ps:", err)
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	return n
}

func TestParallelRuntimes(t *testing.T) {
	for i := range 8 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			p, _ := nodePage(t, Options{})
			p.run("{" + stress + "}")
			p.wrapped()
		})
	}
}
