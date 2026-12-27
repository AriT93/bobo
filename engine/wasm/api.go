package wasm

import (
	_ "embed"

	"github.com/AriT93/bobo/engine/js"
)

//go:embed prelude.js
var prelude string

type classes struct{ module, instance, memory, table, global, hub *js.Class }

// Install defines the WebAssembly namespace in a realm.
func (e *Engine) Install(rl *js.Realm) error {
	return e.rt.Scope(func() error {
		p, err := rl.Eval("wasm:prelude", prelude)
		if err != nil {
			return err
		}
		ns, err := rl.NewObject()
		if err != nil {
			return err
		}
		const hidden = js.Writable | js.Configurable
		for _, name := range []string{"CompileError", "LinkError", "RuntimeError", "freeze", "list"} {
			v, err := rl.Get(p, name)
			if err != nil {
				return err
			}
			rl.SetCached("wasm."+name, v)
			if name[0] < 'a' {
				if err := rl.Define(ns, name, v, hidden); err != nil {
					return err
				}
			}
		}
		tag := func(o js.Value, s string) error {
			v, err := rl.NewString(s)
			if err != nil {
				return err
			}
			return rl.Define(o, js.SymbolToStringTag, v, js.Configurable)
		}
		if err := tag(ns, "WebAssembly"); err != nil {
			return err
		}
		for _, c := range []*js.Class{e.classes.module, e.classes.instance, e.classes.memory, e.classes.table, e.classes.global} {
			proto, err := rl.Proto(c)
			if err != nil {
				return err
			}
			ctor, err := rl.Get(proto, "constructor")
			if err != nil {
				return err
			}
			if err := tag(proto, "WebAssembly."+c.Name); err != nil {
				return err
			}
			if err := rl.Define(ns, c.Name, ctor, hidden); err != nil {
				return err
			}
		}
		functions := []struct {
			name string
			f    js.HostFunc
		}{{"validate", e.validate}, {"compile", e.compile}, {"instantiate", e.instantiateAsync},
			{"compileStreaming", e.compileStreaming}, {"instantiateStreaming", e.instantiateStreaming}}
		if e.opt.Response == nil {
			functions = functions[:3]
		}
		for _, x := range functions {
			f, err := rl.NewFunction(x.name, 1, x.f)
			if err != nil {
				return err
			}
			if err := rl.Define(ns, x.name, f, js.AllFlags); err != nil {
				return err
			}
		}
		return rl.Define(rl.Global(), "WebAssembly", ns, hidden)
	})
}

// source copies the bytes of a module.
func (e *Engine) source(rl *js.Realm, v js.Value) ([]byte, error) {
	if e.rt.BufferKind(v) == "" {
		return nil, js.TypeErrorf("the argument is neither an ArrayBuffer nor a view of one")
	}
	if shared, resizable := e.rt.BufferMemory(v); shared || resizable {
		return nil, js.TypeErrorf("the buffer is shared or resizable")
	}
	return rl.Bytes(v)
}

func (e *Engine) newClasses() classes {
	c := classes{hub: &js.Class{Name: "References"}}
	getter := func(name string, get js.HostFunc) *js.Member { return &js.Member{Name: name, Get: get} }

	c.module = &js.Class{Name: "Module", Length: 1,
		New: func(c *js.Call) (any, error) {
			if err := need(c, 1); err != nil {
				return nil, err
			}
			b, err := e.source(c.Realm, c.Arg(0))
			if err != nil {
				return nil, err
			}
			return e.compileNow(b)
		},
		Members: []*js.Member{
			{Name: "exports", Static: true, Length: 1, Call: e.moduleExports},
			{Name: "imports", Static: true, Length: 1, Call: e.moduleImports},
			{Name: "customSections", Static: true, Length: 2, Call: e.customSections},
		}}

	c.instance = &js.Class{Name: "Instance", Length: 1,
		New: func(c *js.Call) (any, error) {
			m, err := e.moduleArg(c)
			if err != nil {
				return nil, err
			}
			if v := c.Arg(1); !v.IsUndefined() && !v.IsObject() {
				return nil, js.TypeErrorf("the import object is not an object")
			}
			inst, err := e.prepare(c.Realm, m, c.Arg(1))
			if err != nil {
				return nil, err
			}
			return inst, inst.start()
		},
		Members: []*js.Member{getter("exports", func(c *js.Call) (js.Value, error) {
			inst, err := receiver[*Instance](c, e.classes.instance)
			if err != nil {
				return js.Undefined, err
			}
			v, _ := e.rt.Cached(inst, "exports")
			return v, nil
		})}}

	c.memory = &js.Class{Name: "Memory", Length: 1,
		New: func(c *js.Call) (any, error) {
			defer e.enter()()
			if err := need(c, 1); err != nil {
				return nil, err
			}
			_, l, err := e.descriptor(c.Realm, c.Arg(0), false)
			if err != nil {
				return nil, err
			}
			if l.min > maxPages || l.max > maxPages {
				return nil, rangeError("a memory has at most 65536 pages")
			}
			return e.newMemory(l)
		},
		Members: []*js.Member{
			{Name: "grow", Length: 1, Call: func(c *js.Call) (js.Value, error) {
				m, err := receiver[*Memory](c, e.classes.memory)
				if err != nil {
					return js.Undefined, err
				}
				if err := need(c, 1); err != nil {
					return js.Undefined, err
				}
				n, err := toUint32(c.Realm, c.Arg(0), "number of pages")
				if err != nil {
					return js.Undefined, err
				}
				old, err := m.grow(n)
				return js.Number(float64(old)), err
			}},
			getter("buffer", func(c *js.Call) (js.Value, error) {
				m, err := receiver[*Memory](c, e.classes.memory)
				if err != nil {
					return js.Undefined, err
				}
				return m.buffer(c.Realm)
			}),
		}}

	// element reads the arguments of a method of a table.
	element := func(c *js.Call, args int) (t *Table, i uint32, err error) {
		if t, err = receiver[*Table](c, e.classes.table); err != nil {
			return
		}
		if err = need(c, args); err == nil && args > 0 {
			i, err = toUint32(c.Realm, c.Arg(0), "index")
		}
		return
	}
	c.table = &js.Class{Name: "Table", Length: 1,
		New: func(c *js.Call) (any, error) {
			defer e.enter()()
			if err := need(c, 1); err != nil {
				return nil, err
			}
			typ, l, err := e.descriptor(c.Realm, c.Arg(0), true)
			if err != nil {
				return nil, err
			}
			return e.newTable(c.Realm, typ, l, elementOf(c.Arg(1), typ))
		},
		Members: []*js.Member{
			{Name: "grow", Length: 1, Call: func(c *js.Call) (js.Value, error) {
				defer e.enter()()
				t, n, err := element(c, 1)
				if err != nil {
					return js.Undefined, err
				}
				old, err := t.grow(c.Realm, n, initial(c, t.typ))
				return js.Number(float64(old)), err
			}},
			{Name: "set", Length: 1, Call: func(c *js.Call) (js.Value, error) {
				defer e.enter()()
				t, i, err := element(c, 1)
				if err != nil {
					return js.Undefined, err
				}
				x, err := e.give(&t.group, c.Realm, initial(c, t.typ), t.typ)
				if err != nil {
					return js.Undefined, err
				}
				list := *elements(t.native())
				if int64(i) >= int64(len(list)) {
					return js.Undefined, rangeError("the index is outside of the table")
				}
				list[i] = uintptr(x)
				return js.Undefined, nil
			}},
			{Name: "get", Length: 1, Call: func(c *js.Call) (js.Value, error) {
				t, i, err := element(c, 1)
				if err != nil {
					return js.Undefined, err
				}
				list := *elements(t.native())
				if int64(i) >= int64(len(list)) {
					return js.Undefined, rangeError("the index is outside of the table")
				}
				return e.fromWasm(c.Realm, uint64(list[i]), t.typ)
			}},
			getter("length", func(c *js.Call) (js.Value, error) {
				t, _, err := element(c, 0)
				if err != nil {
					return js.Undefined, err
				}
				return js.Int(int32(len(*elements(t.native())))), nil
			}),
		}}

	value := func(c *js.Call) (js.Value, error) {
		g, err := receiver[*Global](c, e.classes.global)
		if err != nil {
			return js.Undefined, err
		}
		return g.value(c.Realm)
	}
	c.global = &js.Class{Name: "Global", Length: 1,
		New: func(c *js.Call) (any, error) {
			defer e.enter()()
			if err := need(c, 1); err != nil {
				return nil, err
			}
			rl, d := c.Realm, c.Arg(0)
			if !d.IsObject() {
				return nil, js.TypeErrorf("the descriptor is not an object")
			}
			m, err := rl.Get(d, "mutable")
			if err != nil {
				return nil, err
			}
			v, err := rl.Get(d, "value")
			if err != nil {
				return nil, err
			}
			typ, err := toValType(rl, v)
			if err != nil {
				return nil, err
			}
			if typ == v128 {
				return nil, js.TypeErrorf("scripts cannot make a v128")
			}
			init := c.Arg(1)
			if init.IsUndefined() {
				switch typ {
				case i64:
					if init, err = rl.NewBigInt64(0); err != nil {
						return nil, err
					}
				case i32, f32, f64:
					init = js.Int(0)
				default:
					init = elementOf(init, typ)
				}
			}
			return e.newGlobal(rl, external{val: typ, mutable: e.rt.ToBool(m)}, init)
		},
		Members: []*js.Member{
			{Name: "valueOf", Call: value},
			{Name: "value", Get: value, Set: func(c *js.Call) (js.Value, error) {
				defer e.enter()()
				g, err := receiver[*Global](c, e.classes.global)
				if err != nil {
					return js.Undefined, err
				}
				if !g.mutable {
					return js.Undefined, js.TypeErrorf("the global is not mutable")
				}
				x, err := e.give(&g.group, c.Realm, c.Arg(0), g.typ)
				if err == nil {
					g.n.global(int(g.index)).SetValue(x, 0)
				}
				return js.Undefined, err
			}},
		}}
	return c
}

func receiver[T any](c *js.Call, class *js.Class) (T, error) {
	o, err := c.Receiver(class)
	t, _ := o.(T)
	return t, err
}

// initial is the second argument, which a table gets as an element. A missing
// one means null for functions, but an undefined one is an error.
func initial(c *js.Call, typ valType) js.Value {
	if c.Len() > 1 {
		return c.Arg(1)
	}
	return elementOf(js.Undefined, typ)
}

// elementOf replaces undefined by the default value of a reference type.
func elementOf(v js.Value, typ valType) js.Value {
	if v.IsUndefined() && typ == funcref {
		return js.Null
	}
	return v
}

// descriptor reads the descriptor of a memory or a table.
func (e *Engine) descriptor(rl *js.Realm, d js.Value, table bool) (typ valType, l limits, err error) {
	if !d.IsObject() {
		return 0, l, js.TypeErrorf("the descriptor is not an object")
	}
	get := func(name string, use func(v js.Value) error) {
		if err != nil {
			return
		}
		var v js.Value
		if v, err = rl.Get(d, name); err == nil && !v.IsUndefined() {
			err = use(v)
		}
	}
	get("address", func(v js.Value) error {
		s, err := rl.ToString(v)
		if err == nil && s != "i32" {
			err = js.TypeErrorf("the address type %q is not supported", s)
		}
		return err
	})
	if table {
		get("element", func(v js.Value) (err error) {
			if typ, err = toValType(rl, v); err == nil && !typ.isRef() {
				err = js.TypeErrorf("%v is not a type for elements", typ)
			}
			return err
		})
		if err == nil && typ == 0 {
			err = js.TypeErrorf("the descriptor has no element")
		}
	}
	has := false
	get("initial", func(v js.Value) (err error) { has = true; l.min, err = toUint32(rl, v, "initial size"); return })
	if err == nil && !has {
		err = js.TypeErrorf("the descriptor has no initial size")
	}
	get("maximum", func(v js.Value) (err error) { l.hasMax = true; l.max, err = toUint32(rl, v, "maximum size"); return })
	if !table {
		get("shared", func(v js.Value) error {
			if e.rt.ToBool(v) {
				return js.TypeErrorf("shared memory is not supported")
			}
			return nil
		})
	}
	if err == nil && l.hasMax && l.max < l.min {
		err = rangeError("the maximum size is below the initial size")
	}
	return typ, l, err
}

func (e *Engine) moduleArg(c *js.Call) (*Module, error) {
	if err := need(c, 1); err != nil {
		return nil, err
	}
	if o, _ := e.rt.Unwrap(c.Arg(0)); o != nil {
		if m, ok := o.(*Module); ok {
			return m, nil
		}
	}
	return nil, js.TypeErrorf("the argument is not a WebAssembly.Module")
}

// describe makes the objects of Module.imports and Module.exports.
func describe(rl *js.Realm, n int, item func(i int) (module *string, name string, k kind)) (js.Value, error) {
	list, err := rl.NewArray()
	if err != nil {
		return js.Undefined, err
	}
	for i := range n {
		err := rl.Runtime().Scope(func() error {
			o, err := rl.NewObject()
			if err != nil {
				return err
			}
			module, name, k := item(i)
			set := func(key, s string) {
				if err == nil {
					var v js.Value
					if v, err = rl.NewString(s); err == nil {
						err = rl.Define(o, key, v, js.AllFlags)
					}
				}
			}
			if module != nil {
				set("module", *module)
			}
			set("name", name)
			set("kind", k.String())
			if err != nil {
				return err
			}
			return rl.Define(list, i, o, js.AllFlags)
		})
		if err != nil {
			return js.Undefined, err
		}
	}
	return list, nil
}

func (e *Engine) moduleExports(c *js.Call) (js.Value, error) {
	m, err := e.moduleArg(c)
	if err != nil {
		return js.Undefined, err
	}
	return describe(c.Realm, len(m.exports), func(i int) (*string, string, kind) {
		return nil, m.exports[i].name, m.exports[i].kind
	})
}

func (e *Engine) moduleImports(c *js.Call) (js.Value, error) {
	m, err := e.moduleArg(c)
	if err != nil {
		return js.Undefined, err
	}
	return describe(c.Realm, len(m.imports), func(i int) (*string, string, kind) {
		return &m.imports[i].module, m.imports[i].name, m.imports[i].kind
	})
}

func (e *Engine) customSections(c *js.Call) (js.Value, error) {
	m, err := e.moduleArg(c)
	if err != nil {
		return js.Undefined, err
	}
	if c.Len() < 2 || c.Arg(1).IsUndefined() {
		return js.Undefined, js.TypeErrorf("the name of the section is missing")
	}
	name, err := c.Realm.ToString(c.Arg(1))
	if err != nil {
		return js.Undefined, err
	}
	var vs []js.Value
	for _, s := range m.custom {
		if s.name == name {
			v, err := c.Realm.NewArrayBuffer(s.data)
			if err != nil {
				return js.Undefined, err
			}
			vs = append(vs, v)
		}
	}
	return c.Realm.NewArray(vs...)
}
