package js

import (
	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// Promise is a promise that Go settles.
type Promise struct {
	rl                       *Realm
	promise, resolve, reject *Ref
}

// NewPromise makes a pending promise. The host keeps it alive until it is
// settled or until Go drops it.
func (rl *Realm) NewPromise() (*Promise, error) { return rl.NewPromiseFor(nil) }

// NewPromiseFor makes a pending promise that owner, a wrapped Go object, keeps
// alive. Use it for promises that the object stores.
func (rl *Realm) NewPromiseFor(owner any) (*Promise, error) {
	r, ctx := rl.r, rl.use()
	funcs := r.tls.Alloc(int(2 * rawSize))
	defer r.tls.Free(int(2 * rawSize))
	v, err := rl.result(q.XJS_NewPromiseCapability(r.tls, ctx, funcs))
	if err != nil {
		return nil, err
	}
	p := &Promise{rl: rl}
	for i, ref := range []**Ref{&p.promise, &p.resolve, &p.reject} {
		x := v
		if i > 0 {
			x = r.own(*at[raw](funcs + uintptr(i-1)*rawSize))
		}
		if *ref, err = r.NewRef(owner, x); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Value returns the promise object.
func (p *Promise) Value() Value {
	v, _ := p.promise.Value()
	return v
}

// Resolve resolves the promise. Settling it twice has no effect.
func (p *Promise) Resolve(v Value) error { return p.settle(p.resolve, v) }

// Reject rejects the promise with the value that throwing err would give.
func (p *Promise) Reject(err error) error {
	v, err := p.rl.NewError(err)
	if err != nil {
		return err
	}
	return p.settle(p.reject, v)
}

func (p *Promise) settle(ref *Ref, v Value) error {
	f, ok := ref.Value()
	if !ok {
		return nil
	}
	p.resolve.Release()
	p.reject.Release()
	_, err := p.rl.Call(f, Undefined, v)
	return err
}

// IsPromise tells whether v is a promise object.
func (r *Runtime) IsPromise(v Value) bool {
	x := r.raw(v)
	return x.Ftag == q.EJS_TAG_OBJECT && at[q.TJSObject](address(x)).Fclass_id == q.EJS_CLASS_PROMISE
}

// Then calls one of the functions when the promise v is settled. A nil reject
// leaves a rejection unhandled. Values that the functions need belong in keep,
// read with Call.Kept.
func (rl *Realm) Then(v Value, resolve, reject func(*Call) (Value, error), keep ...Value) error {
	if !rl.r.IsPromise(v) {
		return TypeErrorf("not a promise")
	}
	var fs [2]Value
	for i, f := range []func(*Call) (Value, error){resolve, reject} {
		if f == nil {
			continue
		}
		var err error
		if fs[i], err = rl.NewFunction("", 1, f, keep...); err != nil {
			return err
		}
	}
	_, err := rl.callRaw(rl.then, rl.r.raw(v), fs[:])
	return err
}

// PromiseState is the state of a promise.
type PromiseState int32

// The states.
const (
	Pending   PromiseState = q.EJS_PROMISE_PENDING
	Fulfilled PromiseState = q.EJS_PROMISE_FULFILLED
	Rejected  PromiseState = q.EJS_PROMISE_REJECTED
)

// PromiseResult returns the state of a promise with its value or reason.
func (r *Runtime) PromiseResult(v Value) (PromiseState, Value) {
	if !r.IsPromise(v) {
		return Pending, Undefined
	}
	x := r.raw(v)
	return PromiseState(q.XJS_PromiseState(r.tls, r.base, x)), r.own(q.XJS_PromiseResult(r.tls, r.base, x))
}

// Microtask queues f as a microtask of the realm. An error goes to OnError.
func (rl *Realm) Microtask(f func() error) error {
	r, ctx := rl.r, rl.use()
	r.jobID++
	id := r.jobID
	arg, free := r.args([]raw{{Ftag: q.EJS_TAG_INT, Fu: q.TJSValueUnion{Fuint641: uint64(uint32(id))}}})
	defer free()
	r.jobs[id] = f
	if q.XJS_EnqueueJob(r.tls, ctx, callback(runJob), 1, arg) < 0 {
		delete(r.jobs, id)
		return rl.exception()
	}
	return nil
}

func runJob(t *libc.TLS, ctx uintptr, _ int32, argv uintptr) raw {
	r, rl := byContext(ctx)
	id := int32(uint32(at[raw](argv).Fu.Fuint641))
	f := r.jobs[id]
	delete(r.jobs, id)
	if f == nil || rl == nil {
		return rawUndefined
	}
	return rl.invoke(func(*Call) (Value, error) { return Value{}, f() }, nil)
}

// Checkpoint performs a microtask checkpoint: it runs promise jobs and
// microtasks until none are left and then reports unhandled rejections. It
// does nothing below a script or inside another checkpoint, so callers can
// use it after every callback. The only errors are ErrInterrupted and those
// of a broken engine.
func (r *Runtime) Checkpoint() error {
	r.check()
	if r.depth > 0 || r.inJobs {
		return nil
	}
	r.inJobs = true
	defer func() { r.inJobs = false }()
	p := r.tls.Alloc(8)
	defer r.tls.Free(8)
	for {
		if r.Interrupted() {
			return ErrInterrupted
		}
		n := q.XJS_ExecutePendingJob(r.tls, r.rt, p)
		if n == 0 {
			break
		}
		if n < 0 {
			rl := r.realms[*at[uintptr](p)]
			err := r.Scope(func() error {
				if err := r.exception(); err != ErrInterrupted {
					r.report(rl, err)
					return nil
				}
				return ErrInterrupted
			})
			if err != nil {
				return err
			}
		}
	}
	return r.reportRejections()
}

// Rejection is a rejected promise that no handler had seen.
type Rejection struct {
	Promise, Reason Value
	Handled         bool // a handler came after the first report
}

type rejection struct {
	realm           *Realm
	promise, reason raw
	handled         bool
	withdrawn       bool
}

func onRejection(t *libc.TLS, ctx uintptr, promise, reason raw, handled int32, _ uintptr) {
	r, rl := byContext(ctx)
	if r.opt.OnRejection == nil {
		return
	}
	if x := r.rejecting[address(promise)]; x != nil && handled != 0 {
		x.withdrawn = true
		delete(r.rejecting, address(promise))
		return
	}
	x := &rejection{realm: rl, promise: r.dup(promise), reason: r.dup(reason), handled: handled != 0}
	r.rejected = append(r.rejected, x)
	if !x.handled {
		r.rejecting[address(promise)] = x
	}
}

func (r *Runtime) reportRejections() error {
	list := r.rejected
	r.rejected = nil
	clear(r.rejecting)
	return r.Scope(func() error {
		for _, x := range list {
			rj := Rejection{r.own(x.promise), r.own(x.reason), x.handled}
			if !x.withdrawn && x.realm != nil && !x.realm.dead && !r.Interrupted() {
				r.opt.OnRejection(x.realm, rj)
			}
		}
		return nil
	})
}
