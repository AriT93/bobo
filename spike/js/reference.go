//go:build reference && cgo

package jsrt

/*
#cgo CFLAGS: -I${SRCDIR}/quickjs-2025-09-13
#cgo LDFLAGS: ${SRCDIR}/quickjs-2025-09-13/libquickjs.a -lm -lpthread
#include <stdlib.h>
#include "quickjs.h"

static int run(JSContext *ctx, const char *src, size_t size) {
 JSValue v=JS_Eval(ctx,src,size,"main.js",JS_EVAL_TYPE_GLOBAL);
 int failed=JS_IsException(v);
 JS_FreeValue(ctx,v);
 return failed;
}
*/
import "C"

import (
	"testing"
	"unsafe"
)

func benchmarkReference(b *testing.B) {
	for name, src := range workloads() {
		if name == "dom" {
			continue
		}
		b.Run(name, func(b *testing.B) {
			p := C.CString(src)
			defer C.free(unsafe.Pointer(p))
			for range b.N {
				b.StopTimer()
				rt := C.JS_NewRuntime()
				ctx := C.JS_NewContext(rt)
				b.StartTimer()
				failed := C.run(ctx, p, C.size_t(len(src)))
				b.StopTimer()
				C.JS_FreeContext(ctx)
				C.JS_FreeRuntime(rt)
				if failed != 0 {
					b.Fatal("evaluation failed")
				}
				b.StartTimer()
			}
		})
	}
}
