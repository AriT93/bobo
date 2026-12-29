package bind

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// From converts a script value to Go, and To does the reverse. Generated code
// composes them.
type (
	From[T any] func(*Ctx, js.Value) (T, error)
	To[T any]   func(*Ctx, T) (js.Value, error)
)

// Arg converts an argument.
func Arg[T any](c *Ctx, i int, from From[T]) (T, error) {
	if i < len(c.early) && c.early[i].done {
		x, _ := c.early[i].x.(T) // a nil interface gives nil
		return x, nil
	}
	v, err := from(c, c.Call.Arg(i))
	return v, prefix(fmt.Sprintf("parameter %d", i+1), err)
}

// OptArg converts an argument that may be missing.
func OptArg[T any](c *Ctx, i int, from From[T]) (o idl.Optional[T], err error) {
	if c.Call.Arg(i).IsUndefined() {
		return o, nil
	}
	o.Value, err = Arg(c, i, from)
	o.Set = err == nil
	return o, err
}

// DefArg converts an argument that has a default.
func DefArg[T any](c *Ctx, i int, from From[T], def T) (T, error) {
	if c.Call.Arg(i).IsUndefined() {
		return def, nil
	}
	return Arg(c, i, from)
}

// RestArgs converts variadic arguments.
func RestArgs[T any](c *Ctx, i int, from From[T]) ([]T, error) {
	var out []T
	for ; i < c.Call.Len(); i++ {
		v, err := Arg(c, i, from)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Ptr returns a pointer to a default value.
func Ptr[T any](v T) *T { return &v }

// Boolean, DOMString and so on convert the simple types.
func Boolean(c *Ctx, v js.Value) (bool, error) { return c.rt().ToBool(v), nil }

// ToBoolean is the reverse of Boolean.
func ToBoolean(_ *Ctx, b bool) (js.Value, error) { return js.Bool(b), nil }

// DOMString keeps lone surrogates in the form that package js describes.
func DOMString(c *Ctx, v js.Value) (string, error) { return c.ToString(v) }

// ToDOMString makes a string.
func ToDOMString(c *Ctx, s string) (js.Value, error) { return c.NewString(s) }

// NullToEmpty is LegacyNullToEmptyString for DOMString.
func NullToEmpty(from From[string]) From[string] {
	return func(c *Ctx, v js.Value) (string, error) {
		if v.Kind() == js.KindNull {
			return "", nil
		}
		return from(c, v)
	}
}

// USVString replaces lone surrogates.
func USVString(c *Ctx, v js.Value) (string, error) {
	s, err := c.ToString(v)
	return js.USVString(s), err
}

// ByteString gives one byte per character.
func ByteString(c *Ctx, v js.Value) (string, error) {
	s, err := c.ToString(v)
	if err != nil {
		return "", err
	}
	b := make([]byte, 0, len(s))
	for i, r := range s {
		if r > 255 {
			return "", js.TypeErrorf("character %d is not a byte", i)
		}
		b = append(b, byte(r))
	}
	return string(b), nil
}

// ToByteString is the reverse of ByteString.
func ToByteString(c *Ctx, s string) (js.Value, error) {
	b := make([]byte, 0, len(s))
	for i := range len(s) {
		b = utf8.AppendRune(b, rune(s[i]))
	}
	return c.NewString(string(b))
}

// Integer is any integer type of Web IDL.
type Integer interface {
	int8 | uint8 | int16 | uint16 | int32 | uint32 | int64 | uint64
}

func bounds[T Integer]() (lo, hi float64, bits uint) {
	var zero T
	bits = uint(reflect.TypeOf(zero).Size()) * 8
	signed := zero-1 < zero
	switch {
	case bits == 64 && signed:
		return -(1<<53 - 1), 1<<53 - 1, 64
	case bits == 64:
		return 0, 1<<53 - 1, 64
	case signed:
		return -math.Ldexp(1, int(bits)-1), math.Ldexp(1, int(bits)-1) - 1, bits
	}
	return 0, math.Ldexp(1, int(bits)) - 1, bits
}

// Int converts to an integer modulo its size.
func Int[T Integer](c *Ctx, v js.Value) (T, error) {
	x, err := c.ToNumber(v)
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, err
	}
	x = math.Trunc(x)
	if math.Abs(x) < 1<<53 {
		return T(int64(x)), nil
	}
	x = math.Mod(x, math.Ldexp(1, 64))
	if x < 0 {
		return T(-uint64(-x)), nil
	}
	return T(uint64(x)), nil
}

// EnforceRange converts to an integer and rejects what does not fit.
func EnforceRange[T Integer](c *Ctx, v js.Value) (T, error) {
	x, err := c.ToNumber(v)
	if err != nil {
		return 0, err
	}
	lo, hi, _ := bounds[T]()
	x = math.Trunc(x)
	if math.IsNaN(x) || x < lo || x > hi {
		return 0, js.TypeErrorf("value is out of range")
	}
	return fromFloat[T](x), nil
}

// Clamp converts to the nearest integer in range.
func Clamp[T Integer](c *Ctx, v js.Value) (T, error) {
	x, err := c.ToNumber(v)
	if err != nil || math.IsNaN(x) {
		return 0, err
	}
	lo, hi, _ := bounds[T]()
	return fromFloat[T](math.RoundToEven(min(max(x, lo), hi))), nil
}

func fromFloat[T Integer](x float64) T {
	if x < 0 {
		return T(int64(x))
	}
	return T(uint64(x))
}

// ToInt makes a number.
func ToInt[T Integer](_ *Ctx, x T) (js.Value, error) { return js.Number(float64(x)), nil }

// Double converts to a finite number.
func Double(c *Ctx, v js.Value) (float64, error) {
	x, err := c.ToNumber(v)
	if err == nil && (math.IsNaN(x) || math.IsInf(x, 0)) {
		err = js.TypeErrorf("value is not finite")
	}
	return x, err
}

// UnrestrictedDouble converts to any number.
func UnrestrictedDouble(c *Ctx, v js.Value) (float64, error) { return c.ToNumber(v) }

// ToDouble makes a number.
func ToDouble(_ *Ctx, x float64) (js.Value, error) { return js.Number(x), nil }

// Float converts to a finite single precision number.
func Float(c *Ctx, v js.Value) (float32, error) {
	x, err := Double(c, v)
	if err == nil && math.IsInf(float64(float32(x)), 0) {
		err = js.TypeErrorf("value is out of range")
	}
	return float32(x), err
}

// UnrestrictedFloat converts to any single precision number.
func UnrestrictedFloat(c *Ctx, v js.Value) (float32, error) {
	x, err := c.ToNumber(v)
	return float32(x), err
}

// ToFloat makes a number.
func ToFloat(_ *Ctx, x float32) (js.Value, error) { return js.Number(float64(x)), nil }

// Enum converts to an enumeration, of which it knows the values.
func Enum[T ~string](name string, values ...T) From[T] {
	return func(c *Ctx, v js.Value) (T, error) {
		s, err := c.ToString(v)
		if err != nil {
			return "", err
		}
		for _, x := range values {
			if string(x) == s {
				return x, nil
			}
		}
		return "", js.TypeErrorf("%q is not a valid value of %s", s, name)
	}
}

// EnumSetter wraps the setter of an attribute with an enumeration type: it
// ignores unknown values.
func EnumSetter[T ~string](c *Ctx, v js.Value, values ...T) (x T, ok bool, err error) {
	s, err := c.ToString(v)
	if err != nil {
		return "", false, err
	}
	for _, x := range values {
		if string(x) == s {
			return x, true, nil
		}
	}
	return "", false, nil
}

// ToEnum makes a string.
func ToEnum[T ~string](c *Ctx, x T) (js.Value, error) { return c.NewString(string(x)) }

// Interface converts to a host object of the class.
func Interface[T any](class *js.Class) From[T] {
	return func(c *Ctx, v js.Value) (x T, err error) {
		obj, cl := c.rt().Unwrap(v)
		if obj != nil && cl.Is(class) {
			if x, ok := obj.(T); ok {
				return x, nil
			}
		}
		return x, js.TypeErrorf("value is not of type %s", class.Name)
	}
}

// ToInterface makes the wrapper of a host object.
func ToInterface[T idl.Object](classes Classes) To[T] {
	return func(c *Ctx, x T) (js.Value, error) { return classes.Wrap(c.Realm, x) }
}

// Exception converts to a DOMException.
func Exception(c *Ctx, v js.Value) (*idl.DOMException, error) {
	return Interface[*idl.DOMException](ExceptionClass)(c, v)
}

// ToException makes the wrapper of a DOMException.
func ToException(c *Ctx, e *idl.DOMException) (js.Value, error) {
	if e == nil {
		return js.Null, nil
	}
	return wrapException(c.Realm, e)
}

// Nullable converts null and undefined to the zero value, for types that have
// one that means null.
func Nullable[T any](from From[T]) From[T] {
	return func(c *Ctx, v js.Value) (x T, err error) {
		if v.IsNullish() {
			return x, nil
		}
		return from(c, v)
	}
}

// NullablePtr converts null and undefined to a nil pointer.
func NullablePtr[T any](from From[T]) From[*T] {
	return func(c *Ctx, v js.Value) (*T, error) {
		if v.IsNullish() {
			return nil, nil
		}
		x, err := from(c, v)
		if err != nil {
			return nil, err
		}
		return &x, nil
	}
}

// ToNullable gives null for a nil interface or pointer.
func ToNullable[T any](to To[T]) To[T] {
	return func(c *Ctx, x T) (js.Value, error) {
		if isNil(x) {
			return js.Null, nil
		}
		return to(c, x)
	}
}

// ToNullablePtr gives null for a nil pointer.
func ToNullablePtr[T any](to To[T]) To[*T] {
	return func(c *Ctx, x *T) (js.Value, error) {
		if x == nil {
			return js.Null, nil
		}
		return to(c, *x)
	}
}

// opaque is a script value in Go. The Ref is canonical for its owner and
// object, so two opaques for one object are equal.
type opaque struct{ ref *js.Ref }

func (o opaque) HostObject() idl.Object {
	v, ok := o.ref.Value()
	if !ok {
		return nil
	}
	obj, _ := o.ref.Runtime().Unwrap(v)
	h, _ := obj.(idl.Object)
	return h
}

// Adopt gives values without an owner to obj, a wrapped object, so that they
// can refer back to it without a leak.
func Adopt(rt *js.Runtime, obj any, values ...idl.Any) error {
	for _, v := range values {
		if o, ok := v.(opaque); ok {
			if err := rt.Adopt(obj, o.ref); err != nil {
				return err
			}
		}
	}
	return nil
}

// Own makes a value that lives as long as owner, a wrapped object, of one that
// belongs to another object.
func Own(rt *js.Runtime, owner any, v idl.Any) (idl.Any, error) {
	o, ok := v.(opaque)
	if !ok {
		return v, nil
	}
	x, err := fromRef(o.ref)
	if err != nil {
		return nil, err
	}
	ref, err := rt.NewRef(owner, x)
	return opaque{ref}, err
}

// Any converts any value.
func Any(c *Ctx, v js.Value) (idl.Any, error) {
	switch v.Kind() {
	case js.KindUndefined:
		return idl.Undefined{}, nil
	case js.KindNull:
		return nil, nil
	case js.KindBool:
		return v == js.True, nil
	case js.KindNumber:
		f, _ := v.Float()
		return f, nil
	case js.KindString:
		return c.ToString(v)
	}
	ref, err := c.ref(v)
	return opaque{ref}, err
}

// ToAny makes a script value of what an idl.Any may hold.
func ToAny(classes Classes) To[idl.Any] {
	return func(c *Ctx, x idl.Any) (js.Value, error) { return toAny(c, classes, x) }
}

func toAny(c *Ctx, classes Classes, x any) (js.Value, error) {
	switch x := x.(type) {
	case nil:
		return js.Null, nil
	case idl.Undefined:
		return js.Undefined, nil
	case bool:
		return js.Bool(x), nil
	case string:
		return c.NewString(x)
	case opaque:
		return fromRef(x.ref)
	case callback:
		return fromRef(x.function().ref)
	case idl.Object:
		return classes.Wrap(c.Realm, x)
	}
	switch v := reflect.ValueOf(x); {
	case v.CanInt():
		return js.Number(float64(v.Int())), nil
	case v.CanUint():
		return js.Number(float64(v.Uint())), nil
	case v.CanFloat():
		return js.Number(v.Float()), nil
	case v.Kind() == reflect.String:
		return c.NewString(v.String())
	}
	return js.Value{}, fmt.Errorf("a %T cannot be given to a script", x)
}

func fromRef(ref *js.Ref) (js.Value, error) {
	v, ok := ref.Value()
	if !ok {
		return js.Value{}, idl.ErrGone
	}
	return v, nil
}

// Object converts any object.
func Object(c *Ctx, v js.Value) (idl.Opaque, error) {
	if !v.IsObject() {
		return nil, js.TypeErrorf("value is not an object")
	}
	ref, err := c.ref(v)
	return opaque{ref}, err
}

// ToObject gives back an object that came from a script.
func ToObject(_ *Ctx, o idl.Opaque) (js.Value, error) {
	x, ok := o.(opaque)
	if !ok {
		return js.Value{}, fmt.Errorf("a %T did not come from a script", o)
	}
	return fromRef(x.ref)
}

// Buffer converts a buffer of one of the kinds, by copying it. The memory must
// be neither shared nor resizable, as neither AllowShared nor AllowResizable is
// supported.
func Buffer(kinds ...string) From[*idl.Buffer] {
	return func(c *Ctx, v js.Value) (*idl.Buffer, error) {
		kind := c.rt().BufferKind(v)
		for _, k := range kinds {
			if k == kind {
				switch shared, resizable := c.rt().BufferMemory(v); {
				case shared:
					return nil, js.TypeErrorf("the buffer is shared")
				case resizable:
					return nil, js.TypeErrorf("the buffer is resizable")
				}
				b, err := c.Bytes(v)
				return &idl.Buffer{Kind: kind, Data: b}, err
			}
		}
		return nil, js.TypeErrorf("value is not of type %s", strings.Join(kinds, " or "))
	}
}

// ToBuffer makes a new buffer or view.
func ToBuffer(c *Ctx, b *idl.Buffer) (js.Value, error) {
	return c.NewView(b.Kind, b.Data)
}

// Sequence converts an iterable object.
func Sequence[T any](from From[T]) From[[]T] {
	return func(c *Ctx, v js.Value) ([]T, error) {
		if !v.IsObject() {
			return nil, js.TypeErrorf("value is not iterable")
		}
		method, err := c.iterator(v)
		if err != nil {
			return nil, err
		}
		if !c.rt().IsCallable(method) {
			return nil, js.TypeErrorf("value is not iterable")
		}
		it, err := c.Realm.Call(method, v)
		if err != nil {
			return nil, err
		}
		if !it.IsObject() {
			return nil, js.TypeErrorf("the iterator is not an object")
		}
		next, err := c.Get(it, "next")
		if err != nil {
			return nil, err
		}
		out := []T{}
		for done := false; !done; {
			err := c.rt().Scope(func() error {
				r, err := c.Realm.Call(next, it)
				if err != nil {
					return err
				}
				if !r.IsObject() {
					return js.TypeErrorf("the iterator result is not an object")
				}
				d, err := c.Get(r, "done")
				if err != nil {
					return err
				}
				if done = c.rt().ToBool(d); done {
					return nil
				}
				x, err := c.Get(r, "value")
				if err != nil {
					return err
				}
				item, err := from(c, x)
				out = append(out, item)
				return err
			})
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}

// ToSequence makes an array.
func ToSequence[T any](to To[T]) To[[]T] {
	return func(c *Ctx, list []T) (js.Value, error) {
		a, err := c.NewArray()
		for i, x := range list {
			if err != nil {
				break
			}
			err = c.rt().Scope(func() error {
				v, err := to(c, x)
				if err != nil {
					return err
				}
				return c.Define(a, i, v, js.AllFlags)
			})
		}
		return a, err
	}
}

// ToFrozenArray makes a frozen array.
func ToFrozenArray[T any](to To[T]) To[[]T] {
	return func(c *Ctx, list []T) (js.Value, error) {
		a, err := ToSequence(to)(c, list)
		if err != nil {
			return a, err
		}
		return a, c.FreezeArray(a)
	}
}

// Same returns the value that an attribute gave before if same agrees that x
// is unchanged. Otherwise it converts x and remembers the result.
func Same[T any](c *Ctx, name string, x T, to To[T], same func(a, b T) bool) (js.Value, error) {
	v, note := c.rt().Cached(c.Owner, name)
	if old, ok := note.(kept[T]); ok && same(old.x, x) {
		return v, nil
	}
	v, err := to(c, x)
	if err == nil {
		c.rt().SetCached(c.Owner, name, v, kept[T]{x})
	}
	return v, err
}

// Once is for SameObject attributes. It asks for the object only the first time.
func Once[T any](c *Ctx, name string, get func() T, to To[T]) (js.Value, error) {
	v, note := c.rt().Cached(c.Owner, name)
	if note != nil {
		return v, nil
	}
	v, err := to(c, get())
	if err == nil {
		c.rt().SetCached(c.Owner, name, v, true)
	}
	return v, err
}

type kept[T any] struct{ x T }

// SameItems is for FrozenArray attributes.
func SameItems[T any](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !same(any(a[i]), any(b[i])) {
			return false
		}
	}
	return true
}

// SameOptionalItems compares nullable FrozenArray attributes.
func SameOptionalItems[T any](a, b *[]T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return SameItems(*a, *b)
}

func same(a, b any) bool {
	if a != nil && !reflect.TypeOf(a).Comparable() || b != nil && !reflect.TypeOf(b).Comparable() {
		return reflect.DeepEqual(a, b)
	}
	return a == b
}

// Record converts the own enumerable properties of an object.
func Record[K comparable, V any](key From[K], value From[V]) From[[]idl.Pair[K, V]] {
	return func(c *Ctx, v js.Value) ([]idl.Pair[K, V], error) {
		if !v.IsObject() {
			return nil, js.TypeErrorf("value is not an object")
		}
		keys, err := c.OwnKeys(v, true, false)
		if err != nil {
			return nil, err
		}
		out := []idl.Pair[K, V]{}
		at := map[K]int{}
		for _, k := range keys {
			p, ok, err := c.GetOwn(v, k)
			if err != nil {
				return nil, err
			}
			if !ok || p.Flags&js.Enumerable == 0 {
				continue
			}
			var e idl.Pair[K, V]
			if e.Key, err = key(c, k); err != nil {
				return nil, err
			}
			x, err := c.Get(v, k)
			if err != nil {
				return nil, err
			}
			if e.Value, err = value(c, x); err != nil {
				return nil, err
			}
			if i, ok := at[e.Key]; ok {
				out[i] = e
				continue
			}
			at[e.Key] = len(out)
			out = append(out, e)
		}
		return out, nil
	}
}

// ToRecord makes an object.
func ToRecord[K, V any](key To[K], value To[V]) To[[]idl.Pair[K, V]] {
	return func(c *Ctx, list []idl.Pair[K, V]) (js.Value, error) {
		o, err := c.NewObject()
		for _, e := range list {
			if err != nil {
				break
			}
			var k, v js.Value
			if k, err = key(c, e.Key); err != nil {
				break
			}
			if v, err = value(c, e.Value); err == nil {
				err = c.Define(o, k, v, js.AllFlags)
			}
		}
		return o, err
	}
}

// Promise converts any value to a promise on the Go side.
func Promise[T any](from From[T]) From[*idl.Promise[T]] {
	return func(c *Ctx, v js.Value) (*idl.Promise[T], error) {
		p := &idl.Promise[T]{}
		if !c.rt().IsPromise(v) {
			outer, err := c.NewPromise()
			if err != nil {
				return nil, err
			}
			if err := outer.Resolve(v); err != nil {
				return nil, err
			}
			v = outer.Value()
		}
		rl := c.Realm
		return p, rl.Then(v, func(call *js.Call) (js.Value, error) {
			x, err := from(&Ctx{Realm: rl, Call: call}, call.Arg(0))
			if err != nil {
				p.Reject(err)
			} else {
				p.Resolve(x)
			}
			return js.Value{}, nil
		}, func(call *js.Call) (js.Value, error) {
			ref, err := rl.Runtime().NewRef(nil, call.Arg(0))
			if err == nil {
				err = &Reason{ref}
			}
			p.Reject(err)
			return js.Value{}, nil
		})
	}
}

// Reason is the reason of a rejected promise that came from a script. Thrown
// again, it gives the same value.
type Reason struct{ ref *js.Ref }

func (r *Reason) Error() string { return "promise rejected" }

// ThrowJS implements js.Thrower.
func (r *Reason) ThrowJS(*js.Realm) (js.Value, error) { return fromRef(r.ref) }

// ToPromise makes a promise that follows one on the Go side. The same one
// gives the same promise object as long as the owner lives. The host keeps the
// promise alive until it settles it or drops it.
func ToPromise[T any](to To[T]) To[*idl.Promise[T]] { return toPromise(to, false) }

// ToStoredPromise is ToPromise for attributes. The owner keeps the promise
// alive, so that it may refer back to the owner without a leak.
func ToStoredPromise[T any](to To[T]) To[*idl.Promise[T]] { return toPromise(to, true) }

func toPromise[T any](to To[T], stored bool) To[*idl.Promise[T]] {
	return func(c *Ctx, p *idl.Promise[T]) (js.Value, error) {
		if p == nil {
			return js.Value{}, errors.New("no promise")
		}
		if ref, ok := p.Binding.(*js.Ref); ok {
			if v, ok := ref.Value(); ok {
				return v, nil
			}
		}
		var owner any
		if stored {
			owner = c.Owner
		}
		out, err := c.NewPromiseFor(owner)
		if err != nil {
			return js.Value{}, err
		}
		v := out.Value()
		if p.Binding, err = c.rt().NewRef(c.Owner, v); err != nil {
			return js.Value{}, err
		}
		rl := c.Realm
		p.Then(func(x T, err error) {
			if !rl.Alive() {
				return
			}
			if err == nil {
				var v js.Value
				if v, err = to(&Ctx{Realm: rl}, x); err == nil {
					out.Resolve(v)
					return
				}
			}
			out.Reject(Throwable(err))
		})
		return v, nil
	}
}

// ToUndefined is the conversion of the type undefined.
func ToUndefined(*Ctx, idl.Undefined) (js.Value, error) { return js.Undefined, nil }

// AsUndefined converts any value to undefined.
func AsUndefined(*Ctx, js.Value) (idl.Undefined, error) { return idl.Undefined{}, nil }

// Dict reads the members of a dictionary.
type Dict struct {
	c   *Ctx
	v   js.Value
	err error
}

// Dictionary starts the conversion of a dictionary.
func Dictionary(c *Ctx, v js.Value) (*Dict, error) {
	if !v.IsNullish() && !v.IsObject() {
		return nil, js.TypeErrorf("value is not a dictionary")
	}
	return &Dict{c: c, v: v}, nil
}

// Err returns the first error.
func (d *Dict) Err() error { return d.err }

// Member converts a member into dst and tells whether it was there.
func Member[T any](d *Dict, name string, from From[T], dst *T) bool {
	if d.err != nil || d.v.IsNullish() {
		return false
	}
	v, err := d.c.Get(d.v, name)
	if err == nil && v.IsUndefined() {
		return false
	}
	if err == nil {
		*dst, err = from(d.c, v)
	}
	d.err = prefix("member '"+name+"'", err)
	return err == nil
}

// MemberOrEmpty is Member for a member with an empty dictionary as default.
func MemberOrEmpty[T any](d *Dict, name string, from From[T], dst *T) {
	if !Member(d, name, from, dst) && d.err == nil {
		*dst, d.err = from(d.c, js.Undefined)
	}
}

// Required fails the conversion unless ok.
func (d *Dict) Required(name string, ok bool) {
	if !ok && d.err == nil {
		d.err = js.TypeErrorf("required member '%s' is undefined", name)
	}
}

// OutDict makes an object from a dictionary.
type OutDict struct {
	c   *Ctx
	v   js.Value
	err error
}

// NewOutDict starts an object.
func NewOutDict(c *Ctx) *OutDict {
	v, err := c.NewObject()
	return &OutDict{c, v, err}
}

// Put adds a member.
func Put[T any](d *OutDict, name string, to To[T], x T) {
	if d.err != nil {
		return
	}
	v, err := to(d.c, x)
	if err == nil {
		err = d.c.Define(d.v, name, v, js.AllFlags)
	}
	d.err = err
}

// Value returns the object.
func (d *OutDict) Value() (js.Value, error) { return d.v, d.err }
