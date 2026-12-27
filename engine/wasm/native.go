package wasm

// Access to wazero's instances. The public API of wazero gives neither tables
// nor the identity of functions, and a host module cannot export a memory,
// table or global. But the api.Module of an instance is a pointer to a struct
// with exported fields, and reflection may read and set those. It may also make
// new structs of that type. All of that is in this file, and TestNative fails
// if a new version of wazero changes any of it.

import (
	"context"
	"reflect"
	"strings"
	"sync/atomic"
	"unsafe"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// native is an instance of wazero.
type native struct {
	api.Module
	v      reflect.Value // the struct
	engine nativeEngine

	block        *block        // of the memory it defines
	bytes        *atomic.Int64 // counted in the usage
	host         *native       // the functions of scripts that it imports
	compiledHost wazero.CompiledModule
}

type nativeEngine interface {
	FunctionInstanceReference(index uint32) uintptr
	NewFunction(index uint32) api.Function
}

// nativeTable is a table. Its elements are references: zero for null, a pointer
// of wazero's for a function or a handle of ours for an externref.
type nativeTable interface {
	Grow(delta uint32, init uintptr) uint32
}

type nativeGlobal interface {
	Value() (lo, hi uint64)
	SetValue(lo, hi uint64)
}

func newNative(m api.Module) *native {
	v := reflect.ValueOf(m).Elem()
	return &native{Module: m, v: v, engine: v.FieldByName("Engine").Interface().(nativeEngine), bytes: &atomic.Int64{}}
}

func (n *native) address() uintptr { return n.v.Addr().Pointer() }

// source is the address of the module of n.
func (n *native) source() uintptr { return n.v.FieldByName("Source").Pointer() }

func (n *native) table(i int) nativeTable {
	return n.v.FieldByName("Tables").Index(i).Interface().(nativeTable)
}

func (n *native) global(i int) nativeGlobal {
	return n.v.FieldByName("Globals").Index(i).Interface().(nativeGlobal)
}

// elements gives the elements of a table. A growing table moves them.
func elements(t nativeTable) *[]uintptr {
	return reflect.ValueOf(t).Elem().FieldByName("References").Addr().Interface().(*[]uintptr)
}

func tableMax(t nativeTable) **uint32 {
	return reflect.ValueOf(t).Elem().FieldByName("Max").Addr().Interface().(**uint32)
}

// setConstant sets a global before anything uses it. Constant expressions of
// modules that import the global read the fields.
func setConstant(g nativeGlobal, lo, hi uint64) {
	g.SetValue(lo, hi)
	v := reflect.ValueOf(g).Elem()
	v.FieldByName("Val").SetUint(lo)
	v.FieldByName("ValHi").SetUint(hi)
}

func setMemoryMax(n *native, pages uint32) {
	n.v.FieldByName("MemoryInstance").Elem().FieldByName("Max").SetUint(uint64(pages))
}

// close takes a dead instance out of wazero's lists. Closing also ends the
// growth of the memory, even if that belongs to another instance or is still in
// use. So take the memory away first.
func (n *native) close() {
	m := n.v.FieldByName("MemoryInstance")
	m.Set(reflect.Zero(m.Type()))
	n.Close(context.Background())
}

// provide makes a module instance whose only export, importName, is the object
// number index of the kind in n.
func (n *native) provide(k kind, index uint32) api.Module {
	p := reflect.New(n.v.Type())
	for _, name := range []string{"Globals", "MemoryInstance", "Tables", "Engine", "TypeIDs", "Source"} {
		p.Elem().FieldByName(name).Set(n.v.FieldByName(name))
	}
	exports := p.Elem().FieldByName("Exports")
	e := reflect.New(exports.Type().Elem().Elem())
	e.Elem().FieldByName("Type").SetUint(uint64(k))
	e.Elem().FieldByName("Name").SetString(importName)
	e.Elem().FieldByName("Index").SetUint(uint64(index))
	exports.Set(reflect.MakeMap(exports.Type()))
	exports.SetMapIndex(reflect.ValueOf(importName), e)
	return p.Interface().(api.Module)
}

// funcKey identifies a function. References to one function may differ, but
// not their keys.
type funcKey struct {
	module uintptr // address of the instance, or of the source of a host module
	code   uintptr
}

// word reads memory of wazero's. The pointer to a pointer avoids a conversion
// that the race detector refuses.
func word(p uintptr, i uintptr) uintptr {
	p += i * unsafe.Sizeof(p)
	return **(**uintptr)(unsafe.Pointer(&p))
}

func (e *Engine) funcKey(ref uintptr) funcKey {
	if e.opt.Interpreter {
		// function{funcType, moduleInstance, typeID, parent}
		return funcKey{word(ref, 1), word(ref, 3)}
	}
	// functionInstance{executable, moduleContextOpaquePtr, typeID, ...}
	return funcKey{word(word(ref, 1), 0), word(ref, 0)}
}

// frameSize is what a call in wazero's interpreter takes of Go's stack: about
// 4 KB, or 9 KB with the race detector. Go ends the process at 1 GB, and wazero
// allows 2000 calls inside each other for each call from outside.
const frameSize = 10 << 10

// stackSize is the memory that a function object of wazero holds for the stack
// of its calls.
func stackSize(f api.Function) int {
	v := reflect.ValueOf(f)
	if v.Kind() != reflect.Pointer {
		return 0
	}
	s := v.Elem().FieldByName("stack")
	if !s.IsValid() {
		return 0 // a host function
	}
	n := s.Cap() * int(s.Type().Elem().Size())
	if frames := v.Elem().FieldByName("frames"); frames.IsValid() {
		n += frames.Len() * frameSize
	}
	return n
}

// trapText is the first line of an error of wazero without its prefix.
func trapText(err error) (text string, trap bool) {
	text, _, _ = strings.Cut(err.Error(), "\n")
	return strings.CutPrefix(text, "wasm error: ")
}

// instantiate makes an instance. Import number i comes from from[i].
func (e *Engine) instantiate(c wazero.CompiledModule, from []api.Module, mem *block) (n *native, err error) {
	ctx := experimental.WithMemoryAllocator(context.Background(), allocator{mem})
	ctx = experimental.WithImportResolver(ctx, func(name string) api.Module {
		i := 0
		for _, c := range []byte(name) {
			i = 10*i + int(c-'0')
		}
		return from[i]
	})
	m, err := e.runtime.InstantiateModule(ctx, c, wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, err
	}
	n = newNative(m)
	n.block = mem
	return n, nil
}
