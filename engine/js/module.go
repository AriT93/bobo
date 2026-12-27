package js

import (
	"unsafe"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// Loader finds modules for import statements and import(). The methods run on
// the goroutine that runs scripts and may block. Errors become exceptions.
type Loader interface {
	// Resolve gives the URL of a module. The referrer is the name of the
	// importing script or module.
	Resolve(rl *Realm, specifier, referrer string) (url string, err error)
	// Load returns the source. The kind is "json" for an import with that
	// type attribute and otherwise empty. A realm loads each URL once.
	Load(rl *Realm, url, kind string) (source string, err error)
}

// EvalModule runs a module with its imports. The result is a promise that is
// settled when the evaluation ends. The name identifies the module to the
// loader and url is its import.meta.url.
func (rl *Realm) EvalModule(name, url, source string) (Value, error) {
	m := rl.compile(name, source, q.MJS_EVAL_TYPE_MODULE|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	if m.Ftag == q.EJS_TAG_EXCEPTION {
		return Value{}, rl.exception()
	}
	if err := rl.setMeta(address(m), name, url); err != nil {
		rl.r.free(m)
		return Value{}, err
	}
	return rl.result(q.XJS_EvalFunction(rl.r.tls, rl.ctx, m)) // takes m
}

// Module is a compiled module that has not run. Imports of its name find it.
type Module struct {
	// Imports are the modules it asks for, so that a host can fetch them before
	// Evaluate needs them. The loader gets those that nobody compiled.
	Imports []Import
	rl      *Realm
	m       uintptr // the context keeps it
}

// Import is a request for a module.
type Import struct{ Specifier, Kind string }

// CompileModule compiles a module without its imports. The kind is that of
// Loader.Load.
func (rl *Realm) CompileModule(name, url, kind, source string) (*Module, error) {
	r := rl.r
	if kind == "json" {
		p := r.cstring(name)
		defer r.cfree(p)
		m, err := rl.jsonModule(p, source)
		return &Module{rl: rl, m: m}, err
	}
	// The engine wants every import at once. An empty module stands in for all
	// of them until Evaluate.
	rl.scanning = true
	v := rl.compile(name, source, q.MJS_EVAL_TYPE_MODULE|q.MJS_EVAL_FLAG_COMPILE_ONLY)
	rl.scanning = false
	if v.Ftag == q.EJS_TAG_EXCEPTION {
		return nil, rl.exception()
	}
	r.own(v)
	m := &Module{rl: rl, m: address(v)}
	def := at[q.TJSModuleDef](m.m)
	def.F__ccgo144 &^= 0xff00 // not resolved
	for i := range uintptr(def.Freq_module_entries_count) {
		e := at[q.TJSReqModuleEntry](def.Freq_module_entries + i*unsafe.Sizeof(q.TJSReqModuleEntry{}))
		kind, err := rl.importKind(e.Fattributes)
		if err != nil {
			return nil, err
		}
		m.Imports = append(m.Imports, Import{r.atomText(rl.ctx, e.Fmodule_name), kind})
	}
	return m, rl.setMeta(m.m, name, url)
}

// Evaluate runs the module after those it imports, once. The result is a
// promise that is settled when that ends.
func (m *Module) Evaluate() (Value, error) {
	rl := m.rl
	ctx := rl.use()
	v := raw{Ftag: q.EJS_TAG_MODULE, Fu: q.TJSValueUnion{Fuint641: q.Tuint64_t(m.m)}}
	if q.XJS_ResolveModule(rl.r.tls, ctx, v) < 0 {
		return Value{}, rl.exception()
	}
	return rl.result(q.XJS_EvalFunction(rl.r.tls, ctx, rl.r.dup(v))) // takes v
}

const placeholder = "bobo:not-resolved"

// Import loads a module as import() does and returns a promise for it.
func (rl *Realm) Import(specifier, referrer string) (Value, error) {
	r, ctx := rl.r, rl.use()
	name, base := r.cstring(specifier), r.cstring(referrer)
	defer r.cfree(name)
	defer r.cfree(base)
	return rl.result(q.XJS_LoadModule(r.tls, ctx, base, name))
}

// setMeta fills import.meta. Its resolve is relative to the module's name.
func (rl *Realm) setMeta(m uintptr, name, url string) error {
	r, ctx := rl.r, rl.ctx
	meta, err := rl.result(q.XJS_GetImportMeta(r.tls, ctx, m))
	if err != nil {
		return err
	}
	u, err := rl.NewString(url)
	if err != nil {
		return err
	}
	if err := rl.Define(meta, "url", u, AllFlags); err != nil || r.opt.Loader == nil {
		return err
	}
	f, err := rl.NewFunction("resolve", 1, func(c *Call) (Value, error) {
		s, err := c.Realm.ToString(c.Arg(0))
		if err != nil {
			return Undefined, err
		}
		if s, err = r.opt.Loader.Resolve(c.Realm, s, name); err != nil {
			return Undefined, err
		}
		return c.Realm.NewString(s)
	})
	if err != nil {
		return err
	}
	return rl.Define(meta, "resolve", f, AllFlags)
}

// hook runs f for the engine. It returns false with an exception pending if f
// fails.
func (rl *Realm) hook(f func() error) bool {
	res := rl.invoke(func(*Call) (Value, error) { return Value{}, f() }, nil)
	return res.Ftag != q.EJS_TAG_EXCEPTION
}

func resolveModule(t *libc.TLS, ctx, base, name, _ uintptr) (res uintptr) {
	r, rl := byContext(ctx)
	rl.hook(func() error {
		if rl.scanning {
			p := r.cstring(placeholder)
			defer r.cfree(p)
			res = q.Xjs_strdup(t, ctx, p)
			return nil
		}
		if r.opt.Loader == nil {
			return TypeErrorf("no module loader")
		}
		url, err := r.opt.Loader.Resolve(rl, libc.GoString(name), libc.GoString(base))
		if err != nil {
			return err
		}
		p := r.cstring(url)
		defer r.cfree(p)
		if res = q.Xjs_strdup(t, ctx, p); res == 0 {
			return rl.exception()
		}
		return nil
	})
	return res
}

func (rl *Realm) importKind(attributes raw) (string, error) {
	if attributes.Ftag != q.EJS_TAG_OBJECT {
		return "", nil
	}
	v, err := rl.Get(rl.r.own(rl.r.dup(attributes)), "type")
	if err != nil || v.IsUndefined() {
		return "", err
	}
	kind, err := rl.ToString(v)
	if err == nil && kind != "json" {
		err = TypeErrorf("unsupported module type %q", kind)
	}
	return kind, err
}

func checkAttributes(t *libc.TLS, ctx, _ uintptr, attributes raw) int32 {
	_, rl := byContext(ctx)
	if !rl.hook(func() error {
		_, err := rl.importKind(attributes)
		return err
	}) {
		return -1
	}
	return 0
}

func loadModule(t *libc.TLS, ctx, name, _ uintptr, attributes raw) (m uintptr) {
	r, rl := byContext(ctx)
	url := libc.GoString(name)
	if rl.scanning {
		return q.XJS_NewCModule(t, ctx, name, callback(initNothing))
	}
	rl.hook(func() error {
		kind, err := rl.importKind(attributes)
		if err != nil {
			return err
		}
		source, err := r.opt.Loader.Load(rl, url, kind)
		if err != nil {
			return err
		}
		if kind == "json" {
			m, err = rl.jsonModule(name, source)
			return err
		}
		v := rl.compile(url, source, q.MJS_EVAL_TYPE_MODULE|q.MJS_EVAL_FLAG_COMPILE_ONLY)
		if v.Ftag == q.EJS_TAG_EXCEPTION {
			return rl.exception()
		}
		r.own(v) // the context keeps the module too
		if err := rl.setMeta(address(v), url, url); err != nil {
			return err
		}
		m = address(v)
		return nil
	})
	return m
}

// jsonModule makes a module whose default export is the parsed source.
func (rl *Realm) jsonModule(name uintptr, source string) (uintptr, error) {
	r, ctx := rl.r, rl.ctx
	v, err := rl.ParseJSON(source)
	if err != nil {
		return 0, err
	}
	m := q.XJS_NewCModule(r.tls, ctx, name, callback(initJSON))
	if m == 0 {
		return 0, rl.exception()
	}
	export := r.cstring("default")
	defer r.cfree(export)
	if q.XJS_AddModuleExport(r.tls, ctx, m, export) < 0 ||
		q.XJS_SetModulePrivateValue(r.tls, ctx, m, r.dup(r.raw(v))) < 0 {
		return 0, rl.exception()
	}
	return m, nil
}

func initJSON(t *libc.TLS, ctx, m uintptr) int32 {
	r, _ := byContext(ctx)
	export := r.cstring("default")
	defer r.cfree(export)
	return q.XJS_SetModuleExport(t, ctx, m, export, q.XJS_GetModulePrivateValue(t, ctx, m))
}

func initNothing(*libc.TLS, uintptr, uintptr) int32 { return 0 }
