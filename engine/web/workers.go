package web

import (
	"context"
	"io"
	"runtime"
	"strings"
	"sync"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/wasm"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// WorkerHost opens a new authority for the worker. The host owns the response
// and decides the origin and policy. A local script has its bytes in the owner.
type WorkerHost interface {
	OpenWorker(context.Context, string, string) (Host, *Response, error)
	CloseWorker()
}

type workerPool struct {
	mu                            sync.Mutex
	wg                            sync.WaitGroup
	loop                          *js.Loop
	wasmBudget                    *wasm.Budget
	workers                       map[*worker]bool
	ports                         map[uint32]*wire
	broadcasts                    map[*Window]string
	broadcastCount, broadcastSize int
	next, lastPort                uint32
	closed                        bool
}

type worker struct {
	pool                             *workerPool
	owner, root                      *Window
	id                               uint32
	depth                            int
	ctx                              context.Context
	cancel                           context.CancelFunc
	name, address, credentials, self string
	module, secure                   bool
	policy                           policy
	wasm                             *wasm.Engine
	local                            *Response
	page                             *Page // published under pool.mu
	waiting                          []func(*Window)
	pending                          map[*int]func()
	queued, bytes                    int
}

// Context is canceled when the worker ends.
func (p *Page) Context() context.Context {
	if p.worker != nil {
		return p.worker.ctx
	}
	return context.Background()
}

// WaitWorkers waits for all workers to finish after the runtime closes.
func (p *Page) WaitWorkers() { p.all.pool.wg.Wait() }

func (pool *workerPool) close() {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	pool.closed = true
	clear(pool.broadcasts)
	for x := range pool.workers {
		x.cancel()
	}
}

func (w *Window) stopWorkers() {
	pool := w.page.all.pool
	pool.mu.Lock()
	delete(pool.broadcasts, w)
	pool.mu.Unlock()
	for _, x := range w.workers {
		x.cancel()
	}
	clear(w.workers)
}

func (w *Window) startWorker(address, name string, module bool, credentials string, local *Response) (uint32, error) {
	pool := w.page.all.pool
	pool.mu.Lock()
	defer pool.mu.Unlock()
	root, depth := w, 1
	if parent := w.page.worker; parent != nil {
		root, depth = parent.root, parent.depth+1
	}
	count := 0
	for x := range pool.workers {
		if x.root == root {
			count++
		}
	}
	if pool.closed || w.gone || w.ctx.Err() != nil {
		return 0, idl.NewDOMException("InvalidStateError", "the owner is gone")
	}
	if depth > 4 || count >= 16 || len(pool.workers) >= 32 {
		return 0, idl.NewDOMException("QuotaExceededError", "too many workers or workers nested too deeply")
	}
	pool.next++
	ctx, cancel := context.WithCancel(w.ctx)
	x := &worker{pool: pool, owner: w, root: root, depth: depth, id: pool.next, ctx: ctx, cancel: cancel,
		name: name, address: address, module: module, credentials: credentials, local: local, secure: w.IsSecureContext(), pending: map[*int]func(){}}
	if !module {
		x.credentials = "same-origin"
	}
	if local != nil {
		x.policy = w.policy
	}
	if w.workers == nil {
		w.workers = map[uint32]*worker{}
	}
	w.workers[x.id] = x
	pool.workers[x] = true
	opt := w.page.opt
	opt.Host = w.host
	allowed := w.allows(Request{URL: address, Destination: "worker"})
	origin := w.Origin()
	end := pool.loop.Begin()
	pool.wg.Go(func() { x.run(opt, origin, allowed, end) })
	return x.id, nil
}

func (x *worker) run(opt Options, origin string, allowed bool, end func()) {
	defer end()
	defer x.finish()
	defer func() {
		if x.wasm != nil {
			x.wasm.Close()
		}
	}()
	defer x.cancel()
	u, err := url.Parse(x.address, nil)
	if err != nil || !allowed || u.Protocol() != "data:" && (origin == "null" || u.Origin() != origin) {
		x.fail("", "", 0, 0)
		return
	}
	local := u.Protocol() == "data:" || u.Protocol() == "blob:"
	if local && x.local == nil {
		x.fail("", "", 0, 0)
		return
	}
	res := x.local
	if h, ok := opt.Host.(WorkerHost); ok {
		var head *Response
		opt.Host, head, err = h.OpenWorker(x.ctx, x.address, x.credentials)
		if err == nil {
			defer func() {
				x.cancel()
				opt.Host.(WorkerHost).CloseWorker()
			}()
			origin, x.self, x.secure = head.WorkerOrigin, head.WorkerSelf, head.WorkerSecure
			if !local {
				res = head
			}
		}
	} else if !local {
		res, err = opt.Host.Fetch(x.ctx, Request{URL: x.address, Destination: "worker", Mode: "same-origin", Credentials: x.credentials})
	}
	if err != nil || res == nil {
		x.fail("", "", 0, 0)
		return
	}
	if !local && (checkModule(res, "") != nil || !workerOrigin(res.URL, origin)) {
		if res.Body != nil {
			res.Body.Close()
		}
		x.fail("", "", 0, 0)
		return
	}
	var body []byte
	if res.Body != nil {
		stop := context.AfterFunc(x.ctx, func() { res.Body.Close() })
		body, err = io.ReadAll(io.LimitReader(res.Body, maxScript+1))
		stop()
		res.Body.Close()
		if err != nil || len(body) > maxScript || x.ctx.Err() != nil {
			x.fail("", "", 0, 0)
			return
		}
	}
	x.address = res.URL
	if x.address == "" {
		x.address = u.Href()
	}
	if u.Protocol() == "data:" {
		origin = "null"
	}
	opt.JS.OnClose = nil
	opt.Setup = nil
	opt.Layout = nil
	p := &Page{opt: opt, worker: x}
	if _, err = p.start(); err != nil {
		x.fail(err.Error(), x.address, 0, 0)
		return
	}
	defer p.RT.Close()
	defer p.Loop.Detach()
	defer p.w.stopWorkers()
	// Cancellation can start Close on another goroutine. Wait for it to
	// release the heap before reporting that this worker has finished.
	closed := make(chan struct{})
	stop := context.AfterFunc(x.ctx, func() {
		p.RT.Close()
		close(closed)
	})
	defer func() {
		if !stop() {
			<-closed
		}
	}()
	w := p.w
	w.origin, w.self = origin, x.self
	w.policy = x.policy
	x.local = nil
	if !local {
		for _, header := range res.Header {
			if strings.EqualFold(header[0], "Content-Security-Policy") {
				res.WorkerPolicies = append(res.WorkerPolicies, header[1])
			}
		}
		for _, h := range res.WorkerPolicies {
			w.policy.header = append(w.policy.header, csp.Parse(h)...)
		}
	}
	p.Loop.Post(js.SourceDOM, func() error {
		end()
		if err := w.applyPolicy(); err != nil {
			return err
		}
		src := strings.TrimPrefix(strings.ToValidUTF8(string(body), "�"), "\ufeff")
		if x.module {
			var promise js.Value
			promise, err = p.Realm.EvalModule(x.address, x.address, src)
			if err == nil {
				_, err = w.call("workers", "module", promise)
			}
		} else {
			var parsed bool
			parsed, _, err = p.Realm.EvalClassic(x.address, src)
			if !parsed {
				x.fail("", "", 0, 0)
				p.Loop.StopAfterTask()
				return nil
			}
		}
		return err
	})
	x.pool.mu.Lock()
	x.page = p
	for _, f := range x.waiting {
		w.post(func() error { f(w); return nil })
	}
	x.waiting = nil
	x.pool.mu.Unlock()
	if err := p.Loop.Run(x.ctx); err != js.ErrClosed && x.ctx.Err() == nil {
		x.fail(err.Error(), x.address, 0, 0)
	}
}

func workerOrigin(address, origin string) bool {
	u, err := url.Parse(address, nil)
	return err == nil && origin != "null" && u.Origin() == origin
}

func (x *worker) finish() {
	pool := x.pool
	pool.mu.Lock()
	delete(pool.workers, x)
	for _, end := range x.pending {
		end()
	}
	x.pending = nil
	for id, port := range pool.ports {
		if port.a == x || port.b == x {
			delete(pool.ports, id)
		}
	}
	pool.mu.Unlock()
	x.owner.post(func() error {
		delete(x.owner.workers, x.id)
		_, err := x.owner.call("workers", "done", js.Number(float64(x.id)))
		return err
	})
}

func (x *worker) fail(message, file string, line, col uint32) {
	if x.ctx.Err() != nil {
		return
	}
	x.owner.post(func() error {
		w := x.owner
		if w.workers[x.id] != x {
			return nil
		}
		msg := js.Null
		var err error
		if message != "" {
			msg, err = w.rl.NewString(message)
			if err != nil {
				return err
			}
		}
		name, err := w.rl.NewString(file)
		if err != nil {
			return err
		}
		_, err = w.call("workers", "error", js.Number(float64(x.id)), msg, name, js.Number(float64(line)), js.Number(float64(col)))
		return err
	})
}

type workerScope struct {
	*Window
	loc workerLocation
	nav workerNavigator
}

type workerLocation struct{ *location }
type workerNavigator struct{ *navigator }

func (*workerLocation) IDLName() string               { return "WorkerLocation" }
func (*workerNavigator) IDLName() string              { return "WorkerNavigator" }
func (*workerNavigator) HardwareConcurrency() uint64  { return uint64(runtime.GOMAXPROCS(0)) }
func (*workerScope) IDLName() string                  { return "DedicatedWorkerGlobalScope" }
func (s *workerScope) Self() api.WorkerGlobalScope    { return s }
func (s *workerScope) Location() api.WorkerLocation   { return &s.loc }
func (s *workerScope) Navigator() api.WorkerNavigator { return &s.nav }
func (s *workerScope) Name() string                   { return s.page.worker.name }
func (s *workerScope) Close() error {
	s.loop.StopAfterTask()
	return nil
}

func (w *Window) openWorker() error {
	x := w.page.worker
	w.ctx = x.ctx
	w.scope = &workerScope{Window: w, loc: workerLocation{w.location}, nav: workerNavigator{w.navigator}}
	w.init(w, w.scope)
	rl := w.rl
	rl.Exposure, rl.Secure = "Worker", x.secure
	rl.Data = &bind.Host{Statics: w.statics()}
	if err := binding.Install(rl); err != nil {
		return err
	}
	if err := rl.SetGlobal(binding.Classes["DedicatedWorkerGlobalScope"], w.scope); err != nil {
		return err
	}
	// The URL and base used by the common network code are private.
	d := dom.NewDocument()
	d.Info.URL = x.address
	w.doc = &document{}
	w.doc.n = d
	w.doc.w = w
	if err := w.installExtras(); err != nil {
		return err
	}
	if err := w.secureAsDocument(); err != nil {
		return err
	}
	if h, ok := w.host.(interface{ SetupWorker(*Page) error }); ok {
		return h.SetupWorker(w.page)
	}
	var err error
	x.wasm, err = wasm.New(w.rt, wasm.Options{Budget: x.pool.wasmBudget, Context: x.ctx, Loop: w.loop, Response: func(_ *js.Realm, v js.Value) (*wasm.Response, error) {
		b, err := w.page.TakeBody(v)
		if err != nil {
			return nil, err
		}
		return &wasm.Response{OK: b.OK, Body: b.Body, ContentType: b.ContentType}, nil
	}})
	if err != nil {
		return err
	}
	return x.wasm.Install(rl)
}

// Keep opaque code identifiable in later callback stacks without exposing
// the response URL or confusing a same-origin load of the same script.
const opaqueWorkerScript = "<opaque worker script>"

func (s *workerScope) ImportScripts(urls ...string) error {
	if s.page.worker.module {
		return js.TypeErrorf("importScripts in a module worker")
	}
	sources := make([]string, len(urls))
	muted := make([]bool, len(urls))
	for i, ref := range urls {
		u, err := s.resolve(s.doc.n, ref)
		if err != nil {
			return syntaxError("invalid script URL")
		}
		src, opaque, err := s.loadScript(Request{URL: u.Href(), Destination: "script", Mode: "no-cors", Credentials: "same-origin"}, "")
		muted[i] = opaque
		if err != nil {
			return idl.NewDOMException("NetworkError", "%s", err)
		}
		sources[i], urls[i] = src, u.Href()
	}
	for i, src := range sources {
		name := urls[i]
		if muted[i] {
			name = opaqueWorkerScript
		}
		if _, err := s.rl.Eval(name, src); err != nil {
			if muted[i] {
				return idl.NewDOMException("NetworkError", "The script at another origin failed.")
			}
			return err
		}
	}
	return nil
}

func (s *workerScope) load(r Request, kind string) (string, error) {
	src, _, err := s.loadScript(r, kind)
	return src, err
}

func (s *workerScope) loadScript(r Request, kind string) (string, bool, error) {
	if !s.allows(r) {
		return "", false, js.TypeErrorf("worker script forbidden")
	}
	if strings.HasPrefix(r.URL, "data:") || strings.HasPrefix(r.URL, "blob:") {
		src, err := s.localScript(r.URL, kind)
		return src, false, err
	}
	if r.Mode == "cors" {
		r.Credentials = s.page.worker.credentials
	}
	end := s.loop.Begin()
	defer end()
	res, b, err := s.get(s.rt.Context(), r, maxScript)
	if err != nil || checkModule(res, kind) != nil {
		return "", false, js.TypeErrorf("could not load worker script %s", r.URL)
	}
	return strings.TrimPrefix(strings.ToValidUTF8(string(b), "�"), "\ufeff"), res.CrossOrigin || res.Type == "opaque", nil
}

func (s *workerScope) localScript(address, kind string) (string, error) {
	v, err := s.rl.NewString(address)
	if err != nil {
		return "", err
	}
	pair, err := s.call("fetch", "localScript", v)
	if err != nil {
		return "", err
	}
	if pair.IsNullish() {
		return "", js.TypeErrorf("could not load worker script")
	}
	mime, err := s.rl.Get(pair, 0)
	if err != nil {
		return "", err
	}
	t, err := s.rl.ToString(mime)
	if err != nil {
		return "", err
	}
	if checkModule(&Response{Status: 200, ContentType: t}, kind) != nil {
		return "", js.TypeErrorf("invalid worker script type")
	}
	bytes, err := s.rl.Get(pair, 1)
	if err != nil {
		return "", err
	}
	b, err := s.rl.Bytes(bytes)
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.ToValidUTF8(string(b), "�"), "\ufeff"), nil
}

func (n *natives) workers() {
	w := n.w
	n.add("worker", 0, func(c *js.Call) (js.Value, error) { return js.Bool(w.scope != nil), nil })
	n.add("startWorker", 6, func(c *js.Call) (js.Value, error) {
		address, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		name, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		credentials, err := str0(c, 3)
		if err != nil {
			return js.Undefined, err
		}
		var local *Response
		if !c.Arg(4).IsUndefined() {
			kind, err := str0(c, 4)
			if err != nil {
				return js.Undefined, err
			}
			b, err := bytesArg(c, 5)
			if err != nil {
				return js.Undefined, err
			}
			local = &Response{URL: address, Status: 200, ContentType: kind, Body: io.NopCloser(strings.NewReader(string(b)))}
		}
		id, err := w.startWorker(address, name, w.rt.ToBool(c.Arg(2)), credentials, local)
		if err != nil {
			return js.Undefined, w.exception(c.Realm, err)
		}
		return js.Number(float64(id)), nil
	})
	n.add("stopWorker", 1, func(c *js.Call) (js.Value, error) {
		id, _ := c.Arg(0).Float()
		if x := w.workers[uint32(id)]; x != nil {
			delete(w.workers, x.id)
			x.cancel()
		}
		return js.Undefined, nil
	})
	n.add("workerError", 4, func(c *js.Call) (js.Value, error) {
		msg, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		file, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		line, _ := c.Arg(2).Float()
		col, _ := c.Arg(3).Float()
		e := &errorEvent{event: event{w: w}, message: msg, filename: file, lineno: uint32(line), colno: uint32(col)}
		e.init("error", api.EventInit{Cancelable: true})
		w.reportEvent(e, msg)
		return js.Undefined, nil
	})
	n.workerMessages()
}
