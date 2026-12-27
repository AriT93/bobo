package bind

import (
	"fmt"
	"reflect"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// Fn is a script function or callback object in Go. Two for the same object
// and owner are equal, so a host can compare callbacks with ==.
type Fn struct {
	ref *js.Ref
	rl  *js.Realm
}

type callback interface{ function() Fn }

func (f Fn) function() Fn { return f }

// Callback converts a function.
func Callback[T any](wrap func(Fn) T) From[T] {
	return func(c *Ctx, v js.Value) (x T, err error) {
		if !c.rt().IsCallable(v) {
			return x, js.TypeErrorf("value is not a function")
		}
		ref, err := c.ref(v)
		return wrap(Fn{ref, c.Realm}), err
	}
}

// CallbackObject converts an object that implements a callback interface.
func CallbackObject[T any](wrap func(Fn) T) From[T] {
	return func(c *Ctx, v js.Value) (x T, err error) {
		if !v.IsObject() {
			return x, js.TypeErrorf("value is not an object")
		}
		ref, err := c.ref(v)
		return wrap(Fn{ref, c.Realm}), err
	}
}

// LenientCallback is for attributes with a nullable callback type that has
// LegacyTreatNonObjectAsNull. A value that is no object gives nil. Any other object is taken and calling it does nothing.
func LenientCallback[T any](wrap func(Fn) T) From[T] {
	return func(c *Ctx, v js.Value) (x T, err error) {
		if !v.IsObject() {
			return x, nil
		}
		return CallbackObject(wrap)(c, v)
	}
}

// ToCallback gives back the object of a callback.
func ToCallback[T any](_ *Ctx, x T) (js.Value, error) {
	if isNil(x) {
		return js.Null, nil
	}
	cb, ok := any(x).(callback)
	if !ok {
		return js.Value{}, fmt.Errorf("a %T did not come from a script", x)
	}
	return fromRef(cb.function().ref)
}

// Invoke calls the function, or its method of that name if it is an object. It
// converts this with toAny; nil gives undefined. After an outermost call it
// performs a microtask checkpoint. The error of a script is a *js.Exception.
func (f Fn) Invoke(classes Classes, method string, this any, args func(*Ctx) ([]js.Value, error), result func(*Ctx, js.Value) error) error {
	if !f.rl.Alive() {
		return idl.ErrGone
	}
	rt := f.rl.Runtime()
	err := rt.Scope(func() error {
		c := &Ctx{Realm: f.rl}
		fn, err := fromRef(f.ref)
		if err != nil {
			return err
		}
		target := js.Undefined
		if this != nil {
			if target, err = toAny(c, classes, this); err != nil {
				return err
			}
		}
		if !rt.IsCallable(fn) {
			if method == "" {
				return result(c, js.Undefined) // see LenientCallback
			}
			target = fn
			if fn, err = c.Get(fn, method); err != nil {
				return err
			}
			if !rt.IsCallable(fn) {
				return js.TypeErrorf("the callback has no method %s", method)
			}
		}
		vs, err := args(c)
		if err != nil {
			return err
		}
		v, err := c.Realm.Call(fn, target, vs...)
		if err != nil {
			return err
		}
		return result(c, v)
	})
	if cerr := rt.Checkpoint(); err == nil {
		err = cerr
	}
	return err
}

// AddArg converts the argument with index i for a callback. Missing ones before
// it are undefined.
func AddArg[T any](c *Ctx, vs *[]js.Value, i int, to To[T], x T) error {
	for len(*vs) < i {
		*vs = append(*vs, js.Undefined)
	}
	v, err := to(c, x)
	*vs = append(*vs, v)
	return err
}

// AddOpt is AddArg for an optional argument.
func AddOpt[T any](c *Ctx, vs *[]js.Value, i int, to To[T], x idl.Optional[T]) error {
	if !x.Set {
		return nil
	}
	return AddArg(c, vs, i, to, x.Value)
}

// Result converts the result of a callback into dst.
func Result[T any](from From[T], dst *T) func(*Ctx, js.Value) error {
	return func(c *Ctx, v js.Value) (err error) {
		*dst, err = from(c, v)
		return err
	}
}

// Rejected turns an error into a rejected promise, for callbacks that return
// one.
func Rejected[T any](p *idl.Promise[T], err error) (*idl.Promise[T], error) {
	if err == nil {
		return p, nil
	}
	p = &idl.Promise[T]{}
	p.Reject(err)
	return p, nil
}

// NoResult ignores the result of a callback.
func NoResult(*Ctx, js.Value) error { return nil }

// Give makes a callback that came as an argument of a method into one that owner
// has, a wrapped object. The first belongs to the receiver of the method.
func Give[T any](rt *js.Runtime, owner any, x T) (T, error) {
	v, err := ToCallback(nil, x)
	if err != nil || v == js.Null {
		return x, err
	}
	ref, err := rt.NewRef(owner, v)
	if err != nil {
		return x, err
	}
	// The generator makes these types as a struct with nothing but an Fn.
	c := reflect.New(reflect.TypeOf(x)).Elem()
	c.Field(0).Set(reflect.ValueOf(Fn{ref, any(x).(callback).function().rl}))
	return c.Interface().(T), nil
}
