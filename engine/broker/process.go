package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/sandbox"
)

// process is a content process. All of its documents are of one origin.
type process struct {
	b   *Broker
	g   *group
	key string // the origin, or a name of its own for an opaque one

	link    *ipc.Conn
	sandbox string
	stderr  tail
	begun   chan struct{} // closed when it has started, or not
	ended   chan struct{} // closed when it has ended

	size atomic.Int64 // bytes of memory

	// Used by the reading loop, and by requests under the lock of the group.
	navigations bucket
	messages    bucket
	reading     sync.Mutex // for one large body at a time
	out         outbox

	// Guarded by the lock of the group.
	docs     map[uint32]*Page
	workers  map[uint32]*worker
	lastDoc  uint32
	lastPort uint32
	held     int // by documents that are about to come
	dead     bool

	mu   sync.Mutex
	proc *sandbox.Process
	err  *PageError // the first reason counts
}

func newProcess(g *group, key string) *process {
	return &process{b: g.b, g: g, key: key, begun: make(chan struct{}), ended: make(chan struct{}), docs: map[uint32]*Page{}, workers: map[uint32]*worker{},
		navigations: bucket{rate: 20, burst: 100}, messages: bucket{rate: 500, burst: 5000}}
}

// start runs the process and waits for its greeting.
func (ps *process) start(ctx context.Context) error {
	defer close(ps.begun)
	c, l := ps.b.config, ps.b.config.Limits
	args := append(append([]string{}, c.Args...), l.Args()...)
	args = append(args, "-user-agent="+c.Client.UserAgent())
	if c.AllowHeavyResources {
		args = append(args, "-allow-heavy-resources")
	}
	if c.AllowNoSandbox {
		args = append(args, content.NoSandbox)
	}
	fail := func(err error) error {
		ps.fail(ipc.CodeStart, "")
		ps.over()
		return err
	}
	in, w, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	r, out, err := os.Pipe()
	if err != nil {
		in.Close()
		w.Close()
		return fail(err)
	}
	ps.stderr.flood = func() { ps.fail(ipc.CodeFlood, "on its error output") }
	proc, err := sandbox.Start(sandbox.Config{Path: c.Program, Args: args, Stdin: in, Stdout: out, Stderr: &ps.stderr,
		Memory: l.Kernel, Off: c.AllowNoSandbox})
	in.Close()
	out.Close()
	if err != nil {
		w.Close()
		r.Close()
		return fail(&PageError{ipc.CodeStart, err.Error()})
	}
	ps.link = ipc.New(r, w, ipc.Options{Parent: true, Limit: true, WriteTimeout: l.Answer,
		Handler: ps.handle, Event: ps.event,
		OnFail: func(error) { w.Close(); r.Close() }})
	ps.mu.Lock()
	ps.proc = proc
	failed := ps.err != nil // closed meanwhile
	ps.mu.Unlock()
	if failed {
		proc.Kill()
	}

	timer := time.AfterFunc(l.Start, func() { ps.fail(ipc.CodeStart, "no greeting") })
	stop := context.AfterFunc(ctx, func() { ps.fail(ipc.CodeClosed, "") })
	theirs, err := ps.link.Handshake(ipc.Hello{Version: c.Version, Role: ipc.RoleBroker})
	timer.Stop()
	stop()
	var d ipc.ContentDetail
	if err == nil {
		err = ipc.Decode(theirs.Detail, &d)
	}
	switch {
	case err != nil:
		ps.finish(err, ipc.CodeStart)
	case !d.Active && !c.AllowNoSandbox:
		ps.fail(ipc.CodeSandbox, clean(d.Sandbox))
		ps.finish(nil, "")
	default:
		ps.sandbox = clean(d.Sandbox)
		go ps.run()
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ps.err
}

// run serves the process until it ends and watches it meanwhile.
func (ps *process) run() {
	stop := make(chan struct{})
	go ps.watch(stop)
	err := ps.link.Serve()
	close(stop)
	ps.finish(err, ipc.CodeCrash)
}

// finish ends the process, finds the reason and lets go of everything. other is
// the code if the process ended without telling why.
func (ps *process) finish(err error, other string) {
	var v ipc.Violation
	var version *ipc.VersionError
	switch {
	case errors.As(err, &v):
		ps.fail(ipc.CodeProtocol, string(v))
	case errors.Is(err, ipc.ErrFlood):
		ps.fail(ipc.CodeFlood, "")
	case errors.Is(err, ipc.ErrStuck):
		ps.fail(ipc.CodeSilent, "")
	case errors.As(err, &version):
		ps.fail(ipc.CodeStart, version.Error())
	}
	ps.link.Close(err)
	// It has probably ended, and then its exit status tells more.
	select {
	case <-ps.proc.Done():
	case <-time.After(time.Second):
	}
	ps.proc.Kill()
	ps.fail(ps.diagnose(ps.proc.Wait(), other))
	ps.over()
}

// over takes the documents of a process that has ended out of the tree.
func (ps *process) over() {
	tops := ps.g.processEnded(ps)
	close(ps.ended)
	ps.b.releaseProcess()
	if ps.b.config.OnGone != nil && ps.err.Code != ipc.CodeClosed {
		for _, p := range tops {
			ps.b.config.OnGone(p, ps.err)
		}
	}
}

func (ps *process) diagnose(err error, other string) (code, detail string) {
	text := ps.stderr.String()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case ipc.ExitScript:
			return ipc.CodeScript, ""
		case ipc.ExitCompile:
			return ipc.CodeCompile, ""
		case ipc.ExitBroken:
			return ipc.CodeBroken, ""
		}
	}
	// The limit of the kernel makes the Go runtime give up.
	if strings.Contains(text, "out of memory") || strings.Contains(text, "cannot allocate memory") {
		return ipc.CodeMemory, ""
	}
	if strings.HasPrefix(text, "sandbox-exec:") {
		return ipc.CodeSandbox, text
	}
	if text == "" && err != nil {
		text = err.Error()
	}
	return other, text
}

// fail ends the process for a reason. Later reasons are ignored.
func (ps *process) fail(code, detail string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.err == nil {
		ps.err = &PageError{code, detail}
	}
	if ps.proc != nil {
		ps.proc.Kill()
	}
}

// watch looks at the process from outside.
func (ps *process) watch(stop <-chan struct{}) {
	l := ps.b.config.Limits
	// A process can fill several GiB in a second, so do not wait for long.
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	answered := make(chan struct{}, 1)
	answered <- struct{}{}
	blind := 0
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if n, err := ps.proc.Memory(); err != nil {
			// Normal for a process that ends, but no reason to go without a limit.
			if blind++; blind > 50 {
				ps.fail(ipc.CodeMemory, "it cannot be measured: "+err.Error())
				return
			}
		} else if blind = 0; n > l.Memory {
			ps.fail(ipc.CodeMemory, fmt.Sprintf("%d MiB", n>>20))
			return
		} else {
			ps.size.Store(n)
			ps.g.weigh()
		}
		if i%20 != 0 {
			continue
		}
		select {
		case <-answered:
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), l.Answer)
				defer cancel()
				if _, err := ps.link.Call(ctx, ipc.Ping, nil, nil, nil); errors.Is(err, context.DeadlineExceeded) {
					ps.fail(ipc.CodeSilent, "")
				}
				answered <- struct{}{}
			}()
		default:
		}
	}
}

// document finds the document that a message names. It is nil for one that has
// left, of which messages may still come.
func (ps *process) document(method string) (string, *Page, error) {
	name, number, err := ipc.Split(method)
	if err != nil {
		return "", nil, err
	}
	ps.g.mu.Lock()
	defer ps.g.mu.Unlock()
	if number > ps.lastDoc {
		return "", nil, ipc.Violation("a document that it does not have")
	}
	if x := ps.workers[number]; x != nil {
		if x.page == nil && name != ipc.WorkerStart && name != ipc.WorkerEnd {
			return "", nil, ipc.Violation("worker is not ready")
		}
		if name != ipc.WorkerStart && name != ipc.WorkerEnd && name != ipc.WorkerNew && name != ipc.Fetch && name != ipc.SocketOpen && name != ipc.SocketSend && name != ipc.IDB && name != ipc.Console {
			return "", nil, ipc.Violation("request from a worker")
		}
		return name, x.page, nil
	}
	return name, ps.docs[number], nil
}

func (ps *process) event(method string, params json.RawMessage) error {
	name, p, err := ps.document(method)
	if err != nil {
		return err
	}
	if p == nil {
		if name != ipc.Console && name != ipc.Navigate {
			return ipc.Violationf("event %.40q", method)
		}
		return nil
	}
	return p.event(name, params)
}

func (ps *process) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	name, p, err := ps.document(method)
	if err != nil {
		return nil, nil, err
	}
	switch name {
	case ipc.WorkerEnd, ipc.WorkerStart:
		_, number, _ := ipc.Split(method)
		return ps.workerRequest(ctx, number, name, params)
	case ipc.PortMessage, ipc.PortClose:
		return nil, nil, ps.port(name, params, body)
	}
	if p == nil {
		return nil, nil, errGone
	}
	if name == ipc.WorkerNew {
		return ps.newWorker(p, params)
	}
	return p.handle(ctx, name, params, body)
}

var errGone = &ipc.Error{Code: ipc.CodeFrame, Message: "the document is gone"}

// outbox has what goes to a process, in order, so that nobody waits for one that
// does not read.
type outbox struct {
	mu      sync.Mutex
	list    []parcel
	size    int
	running bool
}

type parcel struct {
	size int
	send func()
}

const (
	maxParcels = 1000
	maxWaiting = 16 << 20 // bytes of messages
)

// post queues what must arrive. A process that lets very much of it wait ends.
func (ps *process) post(send func()) { ps.put(0, true, send) }

// put queues a message of a size. It tells whether there was room.
func (ps *process) put(size int, must bool, send func()) bool {
	q := &ps.out
	q.mu.Lock()
	defer q.mu.Unlock()
	if !must && (len(q.list) >= maxParcels || q.size+size > maxWaiting) {
		return false
	}
	if len(q.list) >= 10*maxParcels {
		go ps.fail(ipc.CodeSilent, "")
		return false
	}
	q.list = append(q.list, parcel{size, send})
	q.size += size
	if !q.running {
		q.running = true
		go q.run()
	}
	return true
}

func (q *outbox) run() {
	for {
		q.mu.Lock()
		if len(q.list) == 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		p := q.list[0]
		q.list[0] = parcel{}
		q.list = q.list[1:]
		q.mu.Unlock()
		p.send()
		q.mu.Lock()
		q.size -= p.size
		q.mu.Unlock()
	}
}

// emit queues an event for the process.
func (ps *process) emit(method string, params any) {
	ps.post(func() { ps.link.Emit(method, params) })
}

// tail keeps the start of what a process writes to its error output.
type tail struct {
	mu    sync.Mutex
	text  []byte
	size  int
	flood func()
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	t.text = append(t.text, b[:min(len(b), 2000-len(t.text))]...)
	before := t.size
	t.size += len(b)
	flood := before <= 1<<20 && t.size > 1<<20
	t.mu.Unlock()
	if flood {
		t.flood()
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(clean(string(t.text)))
}
