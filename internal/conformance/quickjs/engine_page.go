package main

import (
	"context"
	"errors"
	"sync"

	js "github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/internal/conformance"
)

// engineJS runs the page realm from engine/js for feature-focused Test262
// runs. This keeps the conformance realm on the same Go-installed natives as
// pages and workers.
type engineJS struct{}

func (engineJS) Name() string { return "engine-js" }

func (engineJS) NewRealm(h conformance.JSHost) (conformance.JSRealm, error) {
	r, err := js.New(js.Options{MemoryLimit: 256 << 20})
	if err != nil {
		return nil, err
	}
	var realm *js.Realm
	err = r.Do(context.Background(), func() error {
		var err error
		realm, err = r.NewRealm()
		if err != nil {
			return err
		}
		printFn, err := realm.NewFunction("print", 1, func(c *js.Call) (js.Value, error) {
			if h.Print != nil {
				text, err := c.Realm.ToString(c.Arg(0))
				if err != nil {
					return js.Undefined, err
				}
				h.Print(text)
			}
			return js.Undefined, nil
		})
		if err != nil {
			return err
		}
		if err = realm.Set(realm.Global(), "print", printFn); err != nil {
			return err
		}
		createRealm, err := realm.NewFunction("createRealm", 0, func(c *js.Call) (js.Value, error) {
			other, err := r.NewRealm()
			if err != nil {
				return js.Undefined, err
			}
			result, err := c.Realm.NewObject()
			if err != nil {
				return js.Undefined, err
			}
			if err = c.Realm.Set(result, "global", other.Global()); err != nil {
				return js.Undefined, err
			}
			return result, nil
		})
		if err != nil {
			return err
		}
		shim, err := realm.NewObject()
		if err != nil {
			return err
		}
		if err = realm.Set(shim, "createRealm", createRealm); err != nil {
			return err
		}
		return realm.Set(realm.Global(), "$262", shim)
	})
	if err != nil {
		r.Close()
		return nil, err
	}
	return &engineJSRealm{r: r, realm: realm}, nil
}

type engineJSRealm struct {
	r      *js.Runtime
	realm  *js.Realm
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (e *engineJSRealm) Run(name, source string) error {
	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	e.cancel = cancel
	e.mu.Unlock()
	defer func() {
		cancel()
		e.mu.Lock()
		e.cancel = nil
		e.mu.Unlock()
	}()
	var result error
	err := e.r.Do(ctx, func() error {
		parsed, _, err := e.realm.EvalClassic(name, source)
		if err != nil {
			phase := conformance.PhaseRuntime
			if !parsed {
				phase = conformance.PhaseParse
			}
			var ex *js.Exception
			if errors.As(err, &ex) {
				result = &conformance.JSError{Phase: phase, Type: ex.Name, Message: ex.Message}
			} else {
				result = err
			}
		}
		if err := e.r.Checkpoint(); err != nil && result == nil {
			result = err
		}
		return nil
	})
	if err != nil {
		return err
	}
	return result
}

func (e *engineJSRealm) RunModule(name, source string) error {
	return conformance.ErrUnsupported
}
func (e *engineJSRealm) Interrupt() {
	e.mu.Lock()
	cancel := e.cancel
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
func (e *engineJSRealm) Close() { e.Interrupt(); e.r.Close() }
