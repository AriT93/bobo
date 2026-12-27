package main

// Agents are the other threads of a test262 Atomics test. Each runs in its own
// runtime on its own goroutine and shares SharedArrayBuffer memory with the
// test's runtime.

import (
	"math"
	"sync"
	"time"

	q "modernc.org/libquickjs"

	"github.com/AriT93/bobo/internal/conformance"
)

type agents struct {
	stop    *stopper
	list    []*agent
	wg      sync.WaitGroup
	mu      sync.Mutex
	reports []string
}

type message struct {
	memory uintptr // shared memory owned by the test's runtime
	length q.Tsize_t
	number int32
}

type agent struct {
	broadcasts chan message
	done       chan struct{}
	onMessage  value
	context    uintptr // realm that registered onMessage, or 0
	leaving    bool
}

func (a *agents) add(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reports = append(a.reports, s)
}

func (a *agents) report() (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.reports) == 0 {
		return "", false
	}
	s := a.reports[0]
	a.reports = a.reports[1:]
	return s, true
}

func (a *agents) start(source string) {
	ag := &agent{broadcasts: make(chan message), done: make(chan struct{})}
	a.list = append(a.list, ag)
	a.wg.Go(func() {
		defer close(ag.done)
		defer func() {
			// An engine fault here must not take the run down. The test fails
			// because the agent's report never arrives.
			if p := recover(); p != nil {
				a.add("agent panic")
			}
		}()
		ag.run(a, source)
	})
}

func (ag *agent) run(a *agents, source string) {
	r := newRuntime(conformance.JSHost{}, a.stop, true)
	r.agents, r.agent = a, ag
	ctx := r.newContext()
	r.main = ctx

	v := r.eval(ctx, "agent", source, q.MJS_EVAL_TYPE_GLOBAL)
	if isException(v) {
		a.add(r.exception(ctx, "agent").Error())
	}
	q.XFreeValue(r.tls, ctx, v)
	for !a.stop.stopped.Load() {
		if err := r.jobs(); err != nil {
			a.add(err.Error())
			break
		}
		if ag.leaving || ag.context == 0 {
			break
		}
		select {
		case <-a.stop.c:
		case m := <-ag.broadcasts:
			ag.deliver(r, m)
		}
	}
	ag.receive(r, 0, undefined)
	// The agents value is shared, so free the runtime without closing it.
	r.free()
}

// receive sets the function that the next broadcast calls, taking ownership of
// it. A context of 0 clears it.
func (ag *agent) receive(r *runtime, ctx uintptr, f value) {
	if ag.context != 0 {
		q.XFreeValue(r.tls, ag.context, ag.onMessage)
	}
	ag.context, ag.onMessage = ctx, f
}

func (ag *agent) deliver(r *runtime, m message) {
	ctx, f := ag.context, ag.onMessage
	ag.context, ag.onMessage = 0, undefined
	defer q.XFreeValue(r.tls, ctx, f)

	args := r.tls.Alloc(32)
	defer r.tls.Free(32)
	buffer := q.XJS_NewArrayBuffer(r.tls, ctx, m.memory, m.length, 0, 0, 1)
	defer q.XFreeValue(r.tls, ctx, buffer)
	*at[[2]value](args) = [2]value{buffer, number(m.number)}
	v := q.XJS_Call(r.tls, ctx, f, undefined, 2, args)
	if isException(v) {
		r.agents.add(r.exception(ctx, "agent").Error())
	}
	q.XFreeValue(r.tls, ctx, v)
}

// broadcast gives every agent that is still listening the shared buffer, and
// returns once each has taken it.
func (r *runtime) broadcast(ctx uintptr, buffer, n value) value {
	size := r.tls.Alloc(8)
	defer r.tls.Free(8)
	memory := q.XJS_GetArrayBuffer(r.tls, ctx, size, buffer)
	if memory == 0 {
		return value{Ftag: q.EJS_TAG_EXCEPTION}
	}
	m := message{memory, *at[q.Tsize_t](size), int32(r.float(ctx, n))}
	for _, ag := range r.agents.list {
		select {
		case ag.broadcasts <- m:
		case <-ag.done:
		case <-r.stop.c:
		}
	}
	return undefined
}

// close stops the agents and reports whether they all did.
func (a *agents) close() bool {
	if len(a.list) == 0 {
		return true
	}
	a.stop.stop()
	done := make(chan struct{})
	go func() {
		a.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(time.Second):
		return false
	}
}

func (r *runtime) sleep(ctx uintptr, ms value) {
	d := r.float(ctx, ms)
	if d > 0 {
		select {
		case <-time.After(time.Duration(min(d, 60_000) * float64(time.Millisecond))):
		case <-r.stop.c:
		}
	}
}

var started = time.Now()

func (r *runtime) monotonicNow() value {
	ms := float64(time.Since(started).Microseconds()) / 1000
	return value{Fu: q.TJSValueUnion{Fuint641: math.Float64bits(ms)}, Ftag: tagFloat64}
}
