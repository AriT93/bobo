package main

import (
	"errors"
	"strings"
	"sync"

	"github.com/dop251/goja"

	"github.com/AriT93/bobo/internal/conformance"
)

// maxStack limits JavaScript recursion, so a runaway test throws instead of
// exhausting memory.
const maxStack = 5000

// engine adapts goja. goja has no ES modules, and its values cannot cross
// runtimes, so there is no $262.createRealm or $262.agent.
type engine struct {
	harness sync.Map // name -> *goja.Program, which runtimes can share
}

func (*engine) Name() string { return "goja" }

func (*engine) Skip(name string) string {
	// goja tries to build the 2^36 character string it asks for, which takes
	// over 40 GB.
	if name == "test/staging/sm/String/replace-math.js" {
		return "exhausts memory"
	}
	return ""
}

func (e *engine) NewRealm(print func(string)) (conformance.JSRealm, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(maxStack)
	r := &realm{engine: e, vm: vm}
	host := vm.NewObject()
	err := errors.Join(
		vm.Set("print", func(s string) { print(s) }),
		host.Set("global", vm.GlobalObject()),
		host.Set("evalScript", func(source string) goja.Value {
			v, err := vm.RunString(source)
			if err != nil {
				var ex *goja.Exception
				if errors.As(err, &ex) {
					panic(ex.Value())
				}
				panic(vm.NewGoError(err))
			}
			return v
		}),
		host.Set("detachArrayBuffer", func(v goja.Value) {
			b, ok := v.Export().(goja.ArrayBuffer)
			if !ok {
				panic(vm.NewTypeError("not an ArrayBuffer"))
			}
			b.Detach()
		}),
		vm.Set("$262", host),
	)
	return r, err
}

type realm struct {
	engine *engine
	vm     *goja.Runtime
}

func (r *realm) Interrupt() { r.vm.Interrupt("interrupted") }

func (r *realm) Run(name, source string) error {
	cached := strings.HasPrefix(name, "harness/")
	var program *goja.Program
	if p, ok := r.engine.harness.Load(name); cached && ok {
		program = p.(*goja.Program)
	} else {
		p, err := goja.Compile(name, source, false)
		if err != nil {
			kind := "SyntaxError"
			var ref *goja.CompilerReferenceError
			if errors.As(err, &ref) {
				kind = "ReferenceError"
			}
			return &conformance.JSError{Phase: conformance.PhaseParse, Type: kind, Message: err.Error()}
		}
		program = p
		if cached {
			r.engine.harness.Store(name, p)
		}
	}
	_, err := r.vm.RunProgram(program)
	var ex *goja.Exception
	if !errors.As(err, &ex) {
		return err
	}
	return &conformance.JSError{Phase: conformance.PhaseRuntime, Type: r.errorType(ex.Value()), Message: ex.Error()}
}

// errorType returns the thrown value's constructor name. Reading it can run
// code from the test, which may throw again.
func (r *realm) errorType(v goja.Value) (name string) {
	r.vm.Try(func() {
		if o, ok := v.(*goja.Object); ok {
			if c, ok := o.Get("constructor").(*goja.Object); ok {
				if n := c.Get("name"); n != nil {
					name = n.String()
				}
			}
		}
	})
	return name
}

func (*realm) RunModule(string, string, conformance.ModuleLoader) error {
	return conformance.ErrUnsupported
}
