package js

// The translated C API: values, callback addresses and the C heap. Nothing
// outside this package sees them.

import (
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"modernc.org/libc"
	"modernc.org/memory"

	q "modernc.org/libquickjs"
)

// The value layout used here is the 64-bit one.
var _ = [1]struct{}{}[8-unsafe.Sizeof(uintptr(0))]

type raw = q.TJSValue

const rawSize = unsafe.Sizeof(raw{})

var (
	rawUndefined = raw{Ftag: q.EJS_TAG_UNDEFINED}
	rawNull      = raw{Ftag: q.EJS_TAG_NULL}
	rawException = raw{Ftag: q.EJS_TAG_EXCEPTION}
)

func address(v raw) uintptr { return uintptr(v.Fu.Fuint641) }

// callback returns the address the translated C code calls f by. f must be a
// top-level function.
func callback[F any](f F) uintptr { return *(*uintptr)(unsafe.Pointer(&f)) }

// at views C memory, whose address the translation passes as an integer.
func at[T any](p uintptr) *T { return *(**T)(unsafe.Pointer(&p)) }

// cHeap is the C heap of one runtime. All of it goes back to the system when
// the runtime closes, whatever state a script left it in.
type cHeap struct {
	budget  *Budget
	charged int64
	mem     memory.Allocator
	limit   uintptr
	due     uintptr // collect garbage above this size
	want    bool    // a collection is due
	full    bool    // an allocation failed during this Do
	onDue   func()

	live   int64 // blocks in use
	allocs int64 // number of allocations, for tests
	failAt int64 // the first allocation that fails, for tests; 0 means none
	once   bool  // only that one fails
}

var (
	heaps    sync.Map // id -> *cHeap; the id is the allocator's opaque value
	heapID   atomic.Uintptr
	runtimes sync.Map // JSRuntime address -> *Runtime
)

const allocOverhead = 8

func heapOf(s *q.TJSMallocState) *cHeap {
	h, _ := heaps.Load(s.Fopaque)
	return h.(*cHeap)
}

func (h *cHeap) allowed(s *q.TJSMallocState, more uintptr) bool {
	size := uintptr(s.Fmalloc_size)
	h.allocs++
	if size+more < size || size+more > h.limit || more > 1<<40 || h.failAt != 0 && (h.allocs == h.failAt || h.allocs > h.failAt && !h.once) {
		h.full, h.want = true, true
		return false
	}
	if size+more > h.due && !h.want {
		h.want = true
		h.onDue()
	}
	return true
}

func heapMalloc(_ *libc.TLS, state uintptr, size q.Tsize_t) uintptr {
	s := at[q.TJSMallocState](state)
	h := heapOf(s)
	if !h.allowed(s, uintptr(size)) {
		return 0
	}
	p, err := h.mem.UintptrMalloc(int(size))
	if err != nil || p == 0 {
		return 0
	}
	sizeUsed := memory.UintptrUsableSize(p) + allocOverhead
	if b := h.budget; b != nil {
		n := int64(sizeUsed)
		if b.used.Add(n) > b.limit {
			b.used.Add(-n)
			h.mem.UintptrFree(p)
			h.full, h.want = true, true
			return 0
		}
		h.charged += n
	}
	s.Fmalloc_count++
	h.live++
	s.Fmalloc_size += q.Tsize_t(sizeUsed)
	return p
}

func heapFree(_ *libc.TLS, state, p uintptr) {
	if p == 0 {
		return
	}
	s := at[q.TJSMallocState](state)
	s.Fmalloc_count--
	h := heapOf(s)
	h.live--
	if h.budget != nil {
		n := int64(memory.UintptrUsableSize(p) + allocOverhead)
		h.charged -= n
		h.budget.used.Add(-n)
	}
	s.Fmalloc_size -= q.Tsize_t(memory.UintptrUsableSize(p) + allocOverhead)
	h.mem.UintptrFree(p)
}

func heapRealloc(t *libc.TLS, state, p uintptr, size q.Tsize_t) uintptr {
	if p == 0 {
		if size == 0 {
			return 0
		}
		return heapMalloc(t, state, size)
	}
	if size == 0 {
		heapFree(t, state, p)
		return 0
	}
	s := at[q.TJSMallocState](state)
	h := heapOf(s)
	old := memory.UintptrUsableSize(p)
	if uintptr(size) > uintptr(old) && !h.allowed(s, uintptr(size)-uintptr(old)) {
		return 0
	}
	if h.budget != nil && uintptr(size) > uintptr(old) {
		// Keep the old allocation valid if the shared budget runs out.
		n := heapMalloc(t, state, size)
		if n != 0 {
			copy(unsafe.Slice(at[byte](n), old), unsafe.Slice(at[byte](p), old))
			heapFree(t, state, p)
		}
		return n
	}
	n, err := h.mem.UintptrRealloc(p, int(size))
	if err != nil || n == 0 {
		return 0
	}
	delta := memory.UintptrUsableSize(n) - old
	if h.budget != nil {
		h.charged += int64(delta)
		h.budget.used.Add(int64(delta))
	}
	s.Fmalloc_size += q.Tsize_t(delta)
	return n
}

func heapUsable(_ *libc.TLS, p uintptr) q.Tsize_t {
	return q.Tsize_t(memory.UintptrUsableSize(p))
}

// cstring copies s to C memory with a final NUL. The caller frees it.
func (r *Runtime) cstring(s string) uintptr {
	p, err := r.heap.mem.UintptrMalloc(len(s) + 1)
	if err != nil {
		panic(usageError("no memory for a string"))
	}
	b := unsafe.Slice(at[byte](p), len(s)+1)
	copy(b, s)
	b[len(s)] = 0
	return p
}

func (r *Runtime) cfree(p uintptr) { r.heap.mem.UintptrFree(p) }

func (r *Runtime) dup(v raw) raw { return q.XDupValue(r.tls, r.base, v) }

// free drops a reference. It uses the base context, which outlives the realms.
func (r *Runtime) free(v raw) { q.XFreeValue(r.tls, r.base, v) }

// atom returns an owned atom for a property name.
func (r *Runtime) atom(ctx uintptr, name string) q.TJSAtom {
	p := r.cstring(name)
	defer r.cfree(p)
	return q.XJS_NewAtomLen(r.tls, ctx, p, q.Tsize_t(len(name)))
}

func (r *Runtime) atomText(ctx uintptr, a q.TJSAtom) string {
	n := r.tls.Alloc(8)
	defer r.tls.Free(8)
	return r.takeCString(ctx, q.XJS_AtomToCStringLen(r.tls, ctx, n, a), n)
}

func (r *Runtime) takeCString(ctx, p, n uintptr) string {
	if p == 0 {
		r.dropException()
		return ""
	}
	defer q.XJS_FreeCString(r.tls, ctx, p)
	return string(unsafe.Slice(at[byte](p), int(*at[q.Tsize_t](n))))
}

func (r *Runtime) dropException() { r.free(q.XJS_GetException(r.tls, r.base)) }

func (r *Runtime) newString(ctx uintptr, s string) raw {
	p := r.cstring(s)
	defer r.cfree(p)
	return q.XJS_NewStringLen(r.tls, ctx, p, q.Tsize_t(len(s)))
}

// args copies values to C memory for a call. The callee does not take them.
func (r *Runtime) args(vs []raw) (uintptr, func()) {
	if len(vs) == 0 {
		return 0, func() {}
	}
	p, err := r.heap.mem.UintptrMalloc(len(vs) * int(rawSize))
	if err != nil {
		panic(usageError("no memory for arguments"))
	}
	copy(unsafe.Slice(at[raw](p), len(vs)), vs)
	return p, func() { r.cfree(p) }
}

// fromEngine tells whether the panic being recovered started in the translated
// C code rather than in host code. The JavaScript heap is then unusable.
func fromEngine() bool {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	panicking := false
	for {
		f, more := frames.Next()
		switch {
		case strings.HasPrefix(f.Function, "runtime."):
			panicking = panicking || f.Function == "runtime.gopanic"
		case panicking:
			// The first frame below the panic is the one that caused it.
			return strings.HasPrefix(f.Function, "modernc.org/")
		}
		if !more {
			return false
		}
	}
}
