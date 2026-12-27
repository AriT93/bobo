package wasm

import (
	"io"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/js"
)

// taskSource is the task source of the API.
const taskSource js.Source = "wasm"

// jobs are the compilations and validations that run now.
type jobs struct {
	mu      sync.Mutex
	started map[int]time.Time
	next    int
}

func (j *jobs) begin() (end func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.started == nil {
		j.started = map[int]time.Time{}
	}
	id := j.next
	j.next++
	j.started[id] = time.Now()
	return func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		delete(j.started, id)
	}
}

// Compiling tells how long the oldest compilation or validation has been
// running, or 0. It may be called from any goroutine. Nothing can stop such
// work, so if it takes too long, end the process.
func (e *Engine) Compiling() (d time.Duration) {
	e.jobs.mu.Lock()
	defer e.jobs.mu.Unlock()
	for _, at := range e.jobs.started {
		d = max(d, time.Since(at), 1)
	}
	return d
}

func (e *Engine) compileNow(b []byte) (*Module, error) {
	m, err := wait(e, func() (*Module, error) { return e.build(b) })
	if err == nil {
		e.allocated(int64(len(b)) * 8) // a guess of the machine code
	}
	return m, err
}

func (e *Engine) validate(c *js.Call) (js.Value, error) {
	if err := need(c, 1); err != nil {
		return js.Undefined, err
	}
	b, err := e.source(c.Realm, c.Arg(0))
	if err != nil {
		return js.Undefined, err
	}
	if e.checker == nil {
		e.checker = newRuntime(true)
	}
	ok, err := wait(e, func() (bool, error) {
		defer e.jobs.begin()()
		return e.valid(b), nil
	})
	return js.Bool(ok), err
}

// promise makes a promise and calls f, whose error rejects it.
func (e *Engine) promise(rl *js.Realm, f func(p *js.Promise) error) (js.Value, error) {
	p, err := rl.NewPromise()
	if err != nil {
		return js.Undefined, err
	}
	if err := f(p); err != nil {
		if err := p.Reject(err); err != nil {
			return js.Undefined, err
		}
	}
	return p.Value(), nil
}

// background gets the bytes of a module and compiles them away from the script.
// Then it calls done as a task.
func (e *Engine) background(p *js.Promise, get func() ([]byte, error), done func(m *Module) error) error {
	work := func() (*Module, error) {
		b, err := get()
		if err != nil {
			return nil, err
		}
		return e.build(b)
	}
	finish := func(m *Module, err error) error {
		if err == nil {
			e.allocated(1 << 20)
			err = done(m)
		}
		if err != nil {
			return p.Reject(err)
		}
		return nil
	}
	if e.opt.Loop == nil {
		return finish(wait(e, work))
	}
	end := e.opt.Loop.Begin()
	go func() {
		defer end()
		m, err := work()
		e.opt.Loop.Post(taskSource, func() error { return finish(m, err) })
	}()
	return nil
}

func (e *Engine) resolveModule(rl *js.Realm, p *js.Promise) func(m *Module) error {
	return func(m *Module) error {
		v, err := rl.Wrap(e.classes.module, m)
		if err != nil {
			return err
		}
		return p.Resolve(v)
	}
}

// resolveInstance instantiates a module that was compiled for it. The import
// object may be missing.
func (e *Engine) resolveInstance(rl *js.Realm, p *js.Promise, imports *js.Ref) func(m *Module) error {
	return func(m *Module) error {
		v := js.Undefined
		if imports != nil {
			v, _ = imports.Value()
			defer imports.Release()
		}
		inst, err := e.prepare(rl, m, v)
		if err != nil {
			return err
		}
		if err := inst.start(); err != nil {
			return err
		}
		o, err := rl.NewObject()
		if err != nil {
			return err
		}
		mv, err := rl.Wrap(e.classes.module, m)
		if err != nil {
			return err
		}
		iv, err := rl.Wrap(e.classes.instance, inst)
		if err != nil {
			return err
		}
		if err := rl.Define(o, "module", mv, js.AllFlags); err != nil {
			return err
		}
		if err := rl.Define(o, "instance", iv, js.AllFlags); err != nil {
			return err
		}
		return p.Resolve(o)
	}
}

func (e *Engine) compile(c *js.Call) (js.Value, error) {
	return e.promise(c.Realm, func(p *js.Promise) error {
		if err := need(c, 1); err != nil {
			return err
		}
		b, err := e.source(c.Realm, c.Arg(0))
		if err != nil {
			return err
		}
		return e.background(p, bytes(b), e.resolveModule(c.Realm, p))
	})
}

func bytes(b []byte) func() ([]byte, error) { return func() ([]byte, error) { return b, nil } }

// importArg reads the import object and keeps it until the instance is made.
func (e *Engine) importArg(c *js.Call) (*js.Ref, error) {
	v := c.Arg(1)
	if v.IsUndefined() {
		return nil, nil
	}
	if !v.IsObject() {
		return nil, js.TypeErrorf("the import object is not an object")
	}
	return e.rt.NewRef(nil, v)
}

func (e *Engine) instantiateAsync(c *js.Call) (js.Value, error) {
	return e.promise(c.Realm, func(p *js.Promise) error {
		if err := need(c, 1); err != nil {
			return err
		}
		rl := c.Realm
		o, _ := e.rt.Unwrap(c.Arg(0))
		m, ok := o.(*Module)
		if !ok {
			b, err := e.source(rl, c.Arg(0))
			if err != nil {
				return err
			}
			imports, err := e.importArg(c)
			if err != nil {
				return err
			}
			return e.background(p, bytes(b), e.resolveInstance(rl, p, imports))
		}
		if v := c.Arg(1); !v.IsUndefined() && !v.IsObject() {
			return js.TypeErrorf("the import object is not an object")
		}
		inst, err := e.prepare(rl, m, c.Arg(1))
		if err != nil {
			return err
		}
		finish := func() error {
			defer e.rt.Unpin(inst)
			if err := inst.start(); err != nil {
				return p.Reject(err)
			}
			v, err := rl.Wrap(e.classes.instance, inst)
			if err != nil {
				return p.Reject(err)
			}
			return p.Resolve(v)
		}
		if err := e.rt.Pin(inst); err != nil {
			return err
		}
		if e.opt.Loop == nil {
			return finish()
		}
		e.opt.Loop.Post(taskSource, finish)
		return nil
	})
}

// stream compiles the body of a response, or of a promise for one.
func (e *Engine) stream(c *js.Call, p *js.Promise, done func(m *Module) error) error {
	rl := c.Realm
	source, err := rl.NewPromise()
	if err != nil {
		return err
	}
	if err := source.Resolve(c.Arg(0)); err != nil {
		return err
	}
	return rl.Then(source.Value(), func(c *js.Call) (js.Value, error) {
		err := e.readResponse(rl, p, c.Arg(0), done)
		if err != nil {
			err = p.Reject(err)
		}
		return js.Undefined, err
	}, func(c *js.Call) (js.Value, error) {
		return js.Undefined, p.Reject(reason{c.Arg(0)})
	})
}

// reason rejects a promise with a value.
type reason struct{ v js.Value }

func (reason) Error() string                         { return "rejected" }
func (r reason) ThrowJS(*js.Realm) (js.Value, error) { return r.v, nil }

func (e *Engine) readResponse(rl *js.Realm, p *js.Promise, v js.Value, done func(m *Module) error) error {
	r, err := e.opt.Response(rl, v)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.Trim(r.ContentType, " \t\r\n"), "application/wasm") {
		return js.TypeErrorf("the response has the type %q and not application/wasm", r.ContentType)
	}
	if !r.OK {
		return js.TypeErrorf("the response has an error status")
	}
	return e.background(p, func() ([]byte, error) {
		b, err := io.ReadAll(io.LimitReader(r.Body, int64(e.opt.MaxModule)+1))
		if err != nil {
			return nil, js.TypeErrorf("reading the response failed: %v", err)
		}
		return b, nil
	}, done)
}

func (e *Engine) compileStreaming(c *js.Call) (js.Value, error) {
	return e.promise(c.Realm, func(p *js.Promise) error {
		if err := need(c, 1); err != nil {
			return err
		}
		return e.stream(c, p, e.resolveModule(c.Realm, p))
	})
}

func (e *Engine) instantiateStreaming(c *js.Call) (js.Value, error) {
	return e.promise(c.Realm, func(p *js.Promise) error {
		if err := need(c, 1); err != nil {
			return err
		}
		imports, err := e.importArg(c)
		if err != nil {
			return err
		}
		return e.stream(c, p, e.resolveInstance(c.Realm, p, imports))
	})
}
