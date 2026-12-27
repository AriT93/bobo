package wasm

import (
	"math"
	"strconv"

	"github.com/tetratelabs/wazero/api"

	"github.com/AriT93/bobo/engine/js"
)

// failure is an error that scripts see as one of the classes of the
// WebAssembly namespace.
type failure struct{ class, message string }

func (f *failure) Error() string { return f.class + ": " + f.message }

// ThrowJS implements js.Thrower.
func (f *failure) ThrowJS(rl *js.Realm) (js.Value, error) {
	m, err := rl.NewString(f.message)
	if err != nil {
		return m, err
	}
	return rl.Construct(rl.Cached("wasm."+f.class), m)
}

func compileError(message string) error { return &failure{"CompileError", message} }
func linkError(message string) error    { return &failure{"LinkError", message} }
func runtimeError(message string) error { return &failure{"RuntimeError", message} }

func rangeError(message string) error { return &js.Error{Kind: js.RangeError, Message: message} }

// toWasm is ToWebAssemblyValue. The second word is for v128, which scripts
// cannot give.
func (e *Engine) toWasm(rl *js.Realm, v js.Value, t valType) (uint64, error) {
	switch t {
	case i64:
		n, err := rl.ToBigInt64(v)
		return uint64(n), err
	case i32, f32, f64:
		x, err := rl.ToNumber(v)
		if err != nil {
			return 0, err
		}
		switch t {
		case i32:
			return uint64(toInt32(x)), nil
		case f32:
			return api.EncodeF32(float32(x)), nil
		}
		return api.EncodeF64(x), nil
	case externref:
		return e.extern(rl, v)
	case funcref:
		f, err := e.toFunc(v)
		if f == nil {
			return 0, err
		}
		return uint64(f.ref()), nil
	}
	return 0, js.TypeErrorf("a v128 has no JavaScript value")
}

// toFunc gives nil for null.
func (e *Engine) toFunc(v js.Value) (*Func, error) {
	if v == js.Null {
		return nil, nil
	}
	if f, ok := e.rt.FunctionData(v).(*Func); ok {
		return f, nil
	}
	return nil, js.TypeErrorf("the value is neither null nor an exported WebAssembly function")
}

func toInt32(x float64) uint32 {
	if x == float64(int32(x)) {
		return uint32(int32(x))
	}
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	const all = 1 << 32
	if x = math.Mod(math.Trunc(x), all); x < 0 {
		x += all
	}
	return uint32(x)
}

// fromWasm is ToJSValue.
func (e *Engine) fromWasm(rl *js.Realm, x uint64, t valType) (js.Value, error) {
	switch t {
	case i32:
		return js.Int(int32(x)), nil
	case i64:
		return rl.NewBigInt64(int64(x))
	case f32:
		return js.Number(float64(api.DecodeF32(x))), nil
	case f64:
		return js.Number(api.DecodeF64(x)), nil
	case externref:
		return e.fromExtern(x), nil
	case funcref:
		return e.fromRef(rl, uintptr(x))
	}
	return js.Undefined, js.TypeErrorf("a v128 has no JavaScript value")
}

// fromRef finds the function of a reference.
func (e *Engine) fromRef(rl *js.Realm, ref uintptr) (js.Value, error) {
	if ref == 0 {
		return js.Null, nil
	}
	key := e.funcKey(ref)
	inst := e.instances[key.module].Value()
	if inst == nil {
		return js.Undefined, runtimeError("a reference to an unknown function")
	}
	return inst.funcByCode(key.code).value(rl)
}

// toUint32 converts as Web IDL does for [EnforceRange] unsigned long.
func toUint32(rl *js.Realm, v js.Value, what string) (uint32, error) {
	x, err := rl.ToNumber(v)
	if err != nil {
		return 0, err
	}
	if x = math.Trunc(x); !(x >= 0 && x <= math.MaxUint32) {
		return 0, js.TypeErrorf("the %s is not an unsigned 32-bit integer", what)
	}
	return uint32(x), nil
}

func toValType(rl *js.Realm, v js.Value) (valType, error) {
	s, err := rl.ToString(v)
	if err != nil {
		return 0, err
	}
	switch s {
	case "i32":
		return i32, nil
	case "i64":
		return i64, nil
	case "f32":
		return f32, nil
	case "f64":
		return f64, nil
	case "v128":
		return v128, nil
	case "externref":
		return externref, nil
	case "anyfunc":
		return funcref, nil
	}
	return 0, js.TypeErrorf("%q is not a value type", s)
}

func need(c *js.Call, n int) error {
	if c.Len() < n {
		return js.TypeErrorf("%d arguments required, but only %d given", n, c.Len())
	}
	return nil
}

func index(i int) string { return strconv.Itoa(i) }
