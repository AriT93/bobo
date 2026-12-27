// Package bind is the part of the bindings that generated code shares: the
// conversions of the Web IDL Standard, receivers, overloads and callbacks.
package bind

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// Ctx is the context of a conversion.
type Ctx struct {
	*js.Realm
	Call *js.Call // nil outside a call from a script
	// Owner is the host object that holds values which outlive the call. Nil
	// makes them roots.
	Owner any
	refs  *[]*js.Ref // refs made in a constructor, before the owner exists

	early []early // arguments that Pick has converted
	iter  *method // the iterator method that choose has read
}

// early is a converted argument, if done.
type early struct {
	x    any
	done bool
}

type method struct{ of, f js.Value }

// Runtime is a shorthand.
func (c *Ctx) rt() *js.Runtime { return c.Realm.Runtime() }

func (c *Ctx) ref(v js.Value) (*js.Ref, error) {
	ref, err := c.rt().NewRef(c.Owner, v)
	if err == nil && c.refs != nil {
		*c.refs = append(*c.refs, ref)
	}
	return ref, err
}

// Host is what the bindings of one realm need. A host stores it in Realm.Data.
type Host struct {
	// Statics has, by interface name, the Go object with the constructor and
	// the static operations. Without it they throw.
	Statics map[string]any
	// Reactions is called around operations marked CEReactions.
	Reactions Reactions
	// Construct implements [HTMLConstructor] for the interface of that name. The
	// result may already have a wrapper.
	Construct func(call *js.Call, name string) (any, error)
}

// Reactions is the custom element reactions stack.
type Reactions interface {
	Push()
	// Pop invokes the reactions of the element queue on top.
	Pop()
}

func host(rl *js.Realm) *Host {
	h, _ := rl.Data.(*Host)
	return h
}

// Func is the body of a generated member. The receiver has been checked.
type Func[T any] func(c *Ctx, self T) (js.Value, error)

// Flags select the behaviour of a member.
type Flags uint8

// The flags.
const (
	Async       Flags = 1 << iota // errors reject the returned promise
	CEReactions                   // run custom element reactions
	LenientThis                   // a wrong receiver gives undefined
)

// Method makes a host function of an operation, getter or setter. It needs at
// least the given number of arguments.
func Method[T any](class *js.Class, name string, args int, flags Flags, f Func[T]) js.HostFunc {
	return member(name, flags, func(call *js.Call) (v js.Value, err error) {
		obj, err := call.Receiver(class)
		if err != nil {
			if flags&LenientThis != 0 {
				err = nil
			}
			return v, err
		}
		self, ok := obj.(T)
		if !ok {
			return v, fmt.Errorf("%T does not implement %s", obj, class.Name)
		}
		if err := need(call, args); err != nil {
			return v, err
		}
		return f(&Ctx{Realm: call.Realm, Call: call, Owner: obj}, self)
	})
}

// Static makes a host function of a static member.
func Static[T any](class *js.Class, name string, args int, flags Flags, f Func[T]) js.HostFunc {
	return member(name, flags, func(call *js.Call) (v js.Value, err error) {
		self, err := statics[T](call, class.Name)
		if err != nil {
			return v, err
		}
		if err := need(call, args); err != nil {
			return v, err
		}
		return f(&Ctx{Realm: call.Realm, Call: call}, self)
	})
}

// Constructor makes the New function of a class.
func Constructor[T any](name string, args int, flags Flags, f func(c *Ctx, self T) (idl.Object, error)) func(*js.Call) (any, error) {
	return func(call *js.Call) (any, error) {
		self, err := statics[T](call, name)
		if err != nil {
			return nil, err
		}
		if err := need(call, args); err != nil {
			return nil, prefix("Failed to construct '"+name+"'", err)
		}
		var refs []*js.Ref
		defer react(call.Realm, flags)()
		obj, err := f(&Ctx{Realm: call.Realm, Call: call, refs: &refs}, self)
		if err != nil {
			return nil, prefix("Failed to construct '"+name+"'", Throwable(err))
		}
		if isNil(obj) {
			return nil, errors.New("the constructor gave no object")
		}
		call.AfterWrap(func(obj any) {
			for _, ref := range refs {
				call.Realm.Runtime().Adopt(obj, ref)
			}
		})
		return obj, nil
	}
}

func statics[T any](call *js.Call, name string) (self T, err error) {
	if h := host(call.Realm); h != nil {
		if self, ok := h.Statics[name].(T); ok {
			return self, nil
		}
	}
	return self, js.TypeErrorf("Illegal constructor")
}

func need(call *js.Call, args int) error {
	if call.Len() < args {
		return js.TypeErrorf("%d argument(s) required, but only %d present", args, call.Len())
	}
	return nil
}

func react(rl *js.Realm, flags Flags) func() {
	if h := host(rl); flags&CEReactions != 0 && h != nil && h.Reactions != nil {
		h.Reactions.Push()
		return h.Reactions.Pop
	}
	return func() {}
}

func member(name string, flags Flags, f js.HostFunc) js.HostFunc {
	return func(call *js.Call) (v js.Value, err error) {
		defer react(call.Realm, flags)()
		if v, err = f(call); err == nil {
			return v, nil
		}
		err = prefix("Failed to execute '"+name+"'", Throwable(err))
		if flags&Async == 0 || errors.Is(err, js.ErrInterrupted) {
			return v, err
		}
		p, err1 := call.Realm.NewPromise()
		if err1 != nil {
			return v, err1
		}
		v = p.Value()
		return v, p.Reject(err)
	}
}

// prefix says where a TypeError of ours came from.
func prefix(where string, err error) error {
	if e, ok := err.(*js.Error); ok {
		return &js.Error{Kind: e.Kind, Message: where + ": " + e.Message}
	}
	return err
}

// Throwable maps the errors of package idl to those of package js.
func Throwable(err error) error {
	var d *idl.DOMException
	var e *idl.Error
	switch {
	case errors.As(err, &d):
		return &thrower{d}
	case errors.As(err, &e):
		kind := js.TypeError
		if e.Kind == idl.RangeError {
			kind = js.RangeError
		}
		return &js.Error{Kind: kind, Message: e.Message}
	}
	return err
}

type thrower struct{ *idl.DOMException }

func (t *thrower) ThrowJS(rl *js.Realm) (js.Value, error) {
	return wrapException(rl, t.DOMException)
}

// Unwrap gives the DOMException to errors.As.
func (t *thrower) Unwrap() error { return t.DOMException }

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Pointer && r.IsNil()
}

// Classes are the generated classes by interface name.
type Classes map[string]*js.Class

// Wrap returns the wrapper of a host object. The object names its class. Nil
// gives null.
func (cs Classes) Wrap(rl *js.Realm, obj idl.Object) (js.Value, error) {
	if isNil(obj) {
		return js.Null, nil
	}
	if e, ok := obj.(*idl.DOMException); ok {
		return wrapException(rl, e)
	}
	class := cs[obj.IDLName()]
	if class == nil {
		return js.Value{}, fmt.Errorf("no interface %q for a %T", obj.IDLName(), obj)
	}
	// An object of another window belongs to the realm of that.
	if h, ok := obj.(interface{ JSRealm() *js.Realm }); ok {
		if own := h.JSRealm(); own != nil && own != rl && own.Alive() {
			rl = own
		}
	}
	return rl.Wrap(class, obj)
}

// Replace implements Replaceable: the setter defines an ordinary property.
func Replace(class *js.Class, name string) js.HostFunc {
	return member(name, 0, func(call *js.Call) (js.Value, error) {
		if _, err := call.Receiver(class); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, call.Realm.Define(receiver(call), name, call.Arg(0), js.AllFlags)
	})
}

// PutForwards implements the setter of an attribute with PutForwards.
func PutForwards(class *js.Class, name, to string, flags Flags) js.HostFunc {
	return member(name, flags, func(call *js.Call) (v js.Value, err error) {
		if _, err := call.Receiver(class); err != nil {
			return v, err
		}
		target, err := call.Realm.Get(receiver(call), name)
		if err != nil {
			return v, err
		}
		if !target.IsObject() {
			return v, js.TypeErrorf("%s is not an object", name)
		}
		_, err = call.Realm.Put(target, to, call.Arg(0))
		return v, err
	})
}

func receiver(call *js.Call) js.Value {
	if this := call.This(); !this.IsNullish() {
		return this
	}
	return call.Realm.Global()
}

const domExceptionName = "DOMException"

// ExceptionClass is the class of DOMException.
var ExceptionClass = &js.Class{Name: domExceptionName, Base: js.ErrorPrototype}

func init() {
	get := func(name string, f func(*idl.DOMException) js.Value, s func(*idl.DOMException) string) *js.Member {
		return &js.Member{Name: name, Get: Method(ExceptionClass, name, 0, 0, func(c *Ctx, e *idl.DOMException) (js.Value, error) {
			if s != nil {
				return c.NewString(s(e))
			}
			return f(e), nil
		})}
	}
	ExceptionClass.New = func(call *js.Call) (any, error) {
		c := &Ctx{Realm: call.Realm, Call: call}
		e := &idl.DOMException{Name: "Error"}
		for i, s := range []*string{&e.Message, &e.Name} {
			if v := call.Arg(i); !v.IsUndefined() {
				var err error
				if *s, err = DOMString(c, v); err != nil {
					return nil, err
				}
			}
		}
		call.AfterWrap(func(any) { addStack(call.Realm, e) })
		return e, nil
	}
	ExceptionClass.Members = []*js.Member{
		get("name", nil, func(e *idl.DOMException) string { return e.Name }),
		get("message", nil, func(e *idl.DOMException) string { return e.Message }),
		get("code", func(e *idl.DOMException) js.Value { return js.Int(int32(e.Code())) }, nil),
	}
	constants := map[string]string{"HierarchyRequestError": "HIERARCHY_REQUEST_ERR", "WrongDocumentError": "WRONG_DOCUMENT_ERR",
		"InvalidCharacterError": "INVALID_CHARACTER_ERR", "NoModificationAllowedError": "NO_MODIFICATION_ALLOWED_ERR",
		"NotFoundError": "NOT_FOUND_ERR", "NotSupportedError": "NOT_SUPPORTED_ERR", "InUseAttributeError": "INUSE_ATTRIBUTE_ERR",
		"InvalidStateError": "INVALID_STATE_ERR", "SyntaxError": "SYNTAX_ERR", "InvalidModificationError": "INVALID_MODIFICATION_ERR",
		"NamespaceError": "NAMESPACE_ERR", "InvalidAccessError": "INVALID_ACCESS_ERR", "TypeMismatchError": "TYPE_MISMATCH_ERR",
		"SecurityError": "SECURITY_ERR", "NetworkError": "NETWORK_ERR", "AbortError": "ABORT_ERR", "URLMismatchError": "URL_MISMATCH_ERR",
		"QuotaExceededError": "QUOTA_EXCEEDED_ERR", "TimeoutError": "TIMEOUT_ERR", "InvalidNodeTypeError": "INVALID_NODE_TYPE_ERR",
		"DataCloneError": "DATA_CLONE_ERR", "IndexSizeError": "INDEX_SIZE_ERR"}
	unused := map[int]string{1: "DOMSTRING_SIZE_ERR", 5: "NO_DATA_ALLOWED_ERR", 15: "VALIDATION_ERR"}
	for i, name := range idl.ExceptionNames {
		c := constants[name]
		if name == "" {
			c = unused[i]
		}
		ExceptionClass.Members = append(ExceptionClass.Members, &js.Member{Name: c, Value: js.Int(int32(i + 1))})
	}
}

// InstallDOMException defines the DOMException global.
func InstallDOMException(rl *js.Realm) error { return rl.Install(ExceptionClass) }

func wrapException(rl *js.Realm, e *idl.DOMException) (js.Value, error) {
	if v, ok := rl.Runtime().Wrapped(e); ok {
		return v, nil
	}
	v, err := rl.Wrap(ExceptionClass, e)
	if err == nil {
		addStack(rl, e)
	}
	return v, err
}

// addStack gives an exception the stack that an Error would have here.
func addStack(rl *js.Realm, e *idl.DOMException) {
	v, ok := rl.Runtime().Wrapped(e)
	if !ok {
		return
	}
	plain, err := rl.NewError(errors.New(e.Message))
	if err != nil || !plain.IsObject() {
		return
	}
	if p, ok, err := rl.GetOwn(plain, "stack"); ok && err == nil {
		rl.Define(v, "stack", p.Value, js.Writable|js.Configurable)
	}
}
