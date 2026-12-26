package jsrt

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"time"
)

type Runtime interface {
	// Eval and Module drain promise jobs before returning.
	Eval(string, time.Duration) (string, error)
	Module(string, time.Duration) error
	Load(func(string) (string, error)) error
	Class(string, string) error
	Exotic(func(int, string) int)
	Jobs() error
	Host(string, func(string) string)
	Buffer(string, []byte)
	Limit(uint64) error
	Interrupt()
	Collect()
	Close()
}

type node struct {
	name     string
	children []int
}

type tree struct {
	next    int
	nodes   map[int]*node
	resolve func(int, string) int

	freed atomic.Int64
}

func newTree() *tree {
	return &tree{nodes: map[int]*node{}}
}

func (t *tree) add() int {
	t.next++
	t.nodes[t.next] = &node{}
	return t.next
}

func (t *tree) Exotic(resolve func(int, string) int) { t.resolve = resolve }

func (t *tree) lookup(parent int, key string) int {
	n := t.nodes[parent]
	if n == nil {
		return 0
	}
	children := n.children
	if i, err := strconv.ParseUint(key, 10, 32); err == nil && strconv.FormatUint(i, 10) == key {
		if i < uint64(len(children)) {
			return children[i]
		}
		return 0
	}
	for _, id := range children {
		if key != "" && t.nodes[id].name == key {
			return id
		}
	}
	return 0
}

func (t *tree) call(op string, id, arg int, name string) string {
	n := t.nodes[id]
	if n == nil {
		panic("invalid node")
	}
	switch op {
	case "name":
		return n.name
	case "set":
		n.name = name
	case "append":
		if t.nodes[arg] == nil {
			panic("invalid child")
		}
		n.children = append(n.children, arg)
	case "length":
		return strconv.Itoa(len(n.children))
	case "find":
		return strconv.Itoa(t.lookup(id, name))
	default:
		panic(fmt.Errorf("unknown operation %s", op))
	}
	return ""
}

// Class bodies use the native create, state, pin, call and collection hooks.
func install(r Runtime) {
	for _, class := range []struct{ name, body string }{
		{"EventTarget", eventTarget},
		{"Node extends EventTarget", nodeClass},
		{"Element extends Node", element},
		{"Document extends Node", document},
		{"HTMLCollection", collection},
	} {
		if err := r.Class(class.name, class.body); err != nil {
			panic(err)
		}
	}
	if _, err := r.Eval("globalThis.document=create(Document.prototype)", 0); err != nil {
		panic(err)
	}
}

const eventTarget = `
 addEventListener(type,fn) { state(this).push([type,fn]) }
 removeEventListener(type,fn) {
   const list=state(this), i=list.findIndex(e=>e[0]===type && e[1]===fn)
   if(i>=0) list.splice(i,1)
 }
 dispatchEvent(event) {
   for(const [type,fn] of state(this).slice()) if(type===event.type) fn.call(this,event)
 }
`
const nodeClass = `
 appendChild(child) { call("append",this.id,child.id,""); pin(child); return child }
 get children() { const c=collection(this.id,HTMLCollection.prototype); c.parent=this; return c }
`
const element = `
 get name() { return call("name",this.id,0,"") }
 set name(value) { call("set",this.id,0,String(value)) }
`
const document = `
 createElement() { return create(Element.prototype) }
`
const collection = `
 get length() { return +call("length",this.id,0,"") }
 item(i) { return this[i] ?? null }
 namedItem(name) { return this[name] ?? null }
`
