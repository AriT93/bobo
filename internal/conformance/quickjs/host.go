package main

// The $262 host object that test262 tests use.

import (
	"fmt"
	"unsafe"

	"modernc.org/libc"
	q "modernc.org/libquickjs"
)

// The host functions. A function's index is its magic number.
const (
	fnPrint = iota
	fnEvalScript
	fnCreateRealm
	fnDetachArrayBuffer
	fnGC
	fnIsHTMLDDA
	fnStart
	fnBroadcast
	fnGetReport
	fnSleep
	fnMonotonicNow
	fnReceiveBroadcast
	fnReport
	fnLeaving
)

var functions = [...]struct {
	name string
	args int32
}{
	fnPrint:             {"print", 1},
	fnEvalScript:        {"evalScript", 1},
	fnCreateRealm:       {"createRealm", 0},
	fnDetachArrayBuffer: {"detachArrayBuffer", 1},
	fnGC:                {"gc", 0},
	fnIsHTMLDDA:         {"IsHTMLDDA", 0},
	fnStart:             {"start", 1},
	fnBroadcast:         {"broadcast", 2},
	fnGetReport:         {"getReport", 0},
	fnSleep:             {"sleep", 1},
	fnMonotonicNow:      {"monotonicNow", 0},
	fnReceiveBroadcast:  {"receiveBroadcast", 1},
	fnReport:            {"report", 1},
	fnLeaving:           {"leaving", 0},
}

func (r *runtime) function(ctx uintptr, object value, id int) value {
	f := functions[id]
	name, free := cstring(r.tls, f.name)
	defer free()
	fn := q.XJS_NewCFunction2(r.tls, ctx, callback(call), name, f.args, q.EJS_CFUNC_generic_magic, int32(id))
	r.set(ctx, object, f.name, q.XDupValue(r.tls, ctx, fn))
	return fn
}

// install defines print and $262 in a realm. An agent's $262.agent has the
// agent side of the protocol.
func (r *runtime) install(ctx uintptr) {
	global := q.XJS_GetGlobalObject(r.tls, ctx)
	defer q.XFreeValue(r.tls, ctx, global)
	host := q.XJS_NewObject(r.tls, ctx)
	agent := q.XJS_NewObject(r.tls, ctx)
	add := func(object value, ids ...int) {
		for _, id := range ids {
			q.XFreeValue(r.tls, ctx, r.function(ctx, object, id))
		}
	}
	add(global, fnPrint)
	add(host, fnEvalScript, fnCreateRealm, fnDetachArrayBuffer, fnGC)
	dda := r.function(ctx, host, fnIsHTMLDDA)
	q.XJS_SetIsHTMLDDA(r.tls, ctx, dda)
	q.XFreeValue(r.tls, ctx, dda)
	if r.agent == nil {
		add(agent, fnStart, fnBroadcast, fnGetReport)
	} else {
		add(agent, fnReceiveBroadcast, fnReport, fnLeaving)
	}
	add(agent, fnSleep, fnMonotonicNow)
	r.set(ctx, host, "global", q.XDupValue(r.tls, ctx, global))
	r.set(ctx, host, "agent", agent)
	r.set(ctx, global, "$262", host)
}

// call dispatches a host function. ctx is the function's own realm.
func call(t *libc.TLS, ctx uintptr, _ value, argc int32, argv uintptr, magic int32) (result value) {
	r := lookup(t, ctx)
	defer func() {
		if p := recover(); p != nil {
			result = r.throw(ctx, "Error", fmt.Sprint(p))
		}
	}()
	// QuickJS pads missing arguments up to the declared count.
	arg := func(i int) value {
		if int32(i) >= argc && int32(i) >= functions[magic].args {
			return undefined
		}
		return *at[value](argv + uintptr(i)*unsafe.Sizeof(value{}))
	}
	switch magic {
	case fnPrint:
		if r.host.Print != nil {
			r.host.Print(r.text(ctx, arg(0)))
		}
	case fnEvalScript:
		return r.eval(ctx, "evalScript", r.text(ctx, arg(0)), q.MJS_EVAL_TYPE_GLOBAL)
	case fnCreateRealm:
		realm := r.newContext()
		global := q.XJS_GetGlobalObject(t, realm)
		defer q.XFreeValue(t, realm, global)
		return r.get(realm, global, "$262")
	case fnDetachArrayBuffer:
		q.XJS_DetachArrayBuffer(t, ctx, arg(0))
	case fnGC:
		q.XJS_RunGC(t, r.rt)
	case fnIsHTMLDDA:
		return null
	case fnStart:
		r.agents.start(r.text(ctx, arg(0)))
	case fnBroadcast:
		return r.broadcast(ctx, arg(0), arg(1))
	case fnGetReport:
		if s, ok := r.agents.report(); ok {
			return r.string(ctx, s)
		}
		return null
	case fnSleep:
		r.sleep(ctx, arg(0))
	case fnMonotonicNow:
		return r.monotonicNow()
	case fnReceiveBroadcast:
		r.agent.receive(r, ctx, q.XDupValue(t, ctx, arg(0)))
	case fnReport:
		r.agents.add(r.text(ctx, arg(0)))
	case fnLeaving:
		r.agent.leaving = true
	}
	return undefined
}

func (r *runtime) float(ctx uintptr, v value) float64 {
	p := r.tls.Alloc(8)
	defer r.tls.Free(8)
	if q.XJS_ToFloat64(r.tls, ctx, p, v) < 0 {
		q.XFreeValue(r.tls, ctx, q.XJS_GetException(r.tls, ctx))
		return 0
	}
	return *at[float64](p)
}
