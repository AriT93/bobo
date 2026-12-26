package main

// The translated C API: values, strings and calls. Callback addresses and
// value ownership stay inside this package.

import (
	"unsafe"

	"modernc.org/libc"
	q "modernc.org/libquickjs"
)

// The value layout used here is the 64-bit one.
var _ = [1]struct{}{}[8-unsafe.Sizeof(uintptr(0))]

type value = q.TJSValue

const tagFloat64 = 8 // not among the translated constants

var (
	undefined = value{Ftag: q.EJS_TAG_UNDEFINED}
	null      = value{Ftag: q.EJS_TAG_NULL}
)

func isException(v value) bool { return v.Ftag == q.EJS_TAG_EXCEPTION }

func number(n int32) value {
	return value{Fu: q.TJSValueUnion{Fuint641: uint64(uint32(n))}, Ftag: q.EJS_TAG_INT}
}

// callback returns the address the translated C code calls f by. f must be a
// top-level function.
func callback[F any](f F) uintptr { return *(*uintptr)(unsafe.Pointer(&f)) }

// at views C memory, whose address the translation passes as an integer.
func at[T any](p uintptr) *T { return *(**T)(unsafe.Pointer(&p)) }

// cstring copies s to C memory. Call the returned function to free it.
func cstring(t *libc.TLS, s string) (uintptr, func()) {
	p, err := libc.CString(s)
	if err != nil {
		panic(err)
	}
	return p, func() { libc.Xfree(t, p) }
}
