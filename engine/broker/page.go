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
	"unicode"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/sandbox"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engine"
)

// Page is a document with its content process.
type Page struct {
	dbID    uint64
	dbBusy  atomic.Bool
	static  bool
	source  []byte
	headers map[string]string
	noStore bool
	b       *Broker

	// Facts about the document. The content process has no say in them.
	url    *url.URL
	origin string
	space  fetch.AddressSpace
	policy fetch.ReferrerPolicy

	policies csp.List
	status   int
	tab      uint64
	content  ipc.LoadParams
	body     io.ReadCloser   // of the document
	ctx      context.Context // ends with the page
	cancel   context.CancelFunc

	conn    *ipc.Conn
	sandbox string
	stderr  tail
	done    chan struct{} // closed when the process has ended

	changes     changes // guarded by the lock of the store
	storing     atomic.Bool
	navigations bucket // used by the reading loop only
	sockets     sockets

	kept atomic.Int32 // requests that may outlive the page

	mu   sync.Mutex
	proc *sandbox.Process
	err  *PageError // the first reason counts
}

// URL is the address of the document after redirects.
func (p *Page) URL() string { return p.url.Href() }

// Origin is the serialized origin of the document.
func (p *Page) Origin() string { return p.origin }

// Sandbox describes the isolation of the process.
func (p *Page) Sandbox() string { return p.sandbox }

// Done is closed when the page is gone.
func (p *Page) Done() <-chan struct{} { return p.done }

// Err tells why the page is gone, or nil.
func (p *Page) Err() error {
	select {
	case <-p.done:
		return p.err
	default:
		return nil
	}
}

// Close ends the page.
func (p *Page) Close() {
	if p.static {
		p.cancel()
		p.b.databases.close(p)
		p.b.storage.unregister(p)
		p.b.forget(p)
		return
	}
	p.fail(ipc.CodeClosed, "")
	<-p.done
}

// start runs the process and waits for its greeting.
func (p *Page) start(ctx context.Context) error {
	c, l := p.b.config, p.b.config.Limits
	args := append(append([]string{}, c.Args...), l.Args()...)
	args = append(args, "-user-agent="+c.Client.UserAgent())
	if c.AllowNoSandbox {
		args = append(args, content.NoSandbox)
	}
	in, w, err := os.Pipe()
	if err != nil {
		return err
	}
	r, out, err := os.Pipe()
	if err != nil {
		in.Close()
		w.Close()
		return err
	}
	p.stderr.flood = func() { p.fail(ipc.CodeFlood, "on its error output") }
	proc, err := sandbox.Start(sandbox.Config{Path: c.Program, Args: args, Stdin: in, Stdout: out, Stderr: &p.stderr,
		Memory: l.Kernel, Off: c.AllowNoSandbox})
	in.Close()
	out.Close()
	if err != nil {
		w.Close()
		r.Close()
		return &PageError{ipc.CodeStart, err.Error()}
	}
	p.conn = ipc.New(r, w, ipc.Options{Parent: true, Limit: true, WriteTimeout: l.Answer,
		Handler: p.handle, Event: p.event,
		OnFail: func(error) { w.Close(); r.Close() }})
	p.mu.Lock()
	p.proc = proc
	failed := p.err != nil // closed meanwhile
	p.mu.Unlock()
	if failed {
		proc.Kill()
	}

	timer := time.AfterFunc(l.Start, func() { p.fail(ipc.CodeStart, "no greeting") })
	stop := context.AfterFunc(ctx, func() { p.fail(ipc.CodeClosed, "") })
	theirs, err := p.conn.Handshake(ipc.Hello{Version: c.Version, Role: ipc.RoleBroker})
	timer.Stop()
	stop()
	var d ipc.ContentDetail
	if err == nil {
		err = ipc.Decode(theirs.Detail, &d)
	}
	switch {
	case err != nil:
		p.finish(err, ipc.CodeStart)
	case !d.Active && !c.AllowNoSandbox:
		p.fail(ipc.CodeSandbox, clean(d.Sandbox))
		p.finish(nil, "")
	default:
		p.sandbox = clean(d.Sandbox)
		p.dbID = p.b.databases.next.Add(1)
		p.b.storage.register(p)
		go p.run()
		go p.send()
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return p.err
}

// run serves the process until it ends and watches it meanwhile.
func (p *Page) run() {
	stop := make(chan struct{})
	go p.watch(stop)
	err := p.conn.Serve()
	close(stop)
	p.finish(err, ipc.CodeCrash)
	if p.b.config.OnGone != nil && p.err.Code != ipc.CodeClosed {
		p.b.config.OnGone(p, p.err)
	}
}

// finish ends the process, finds the reason and lets go of everything. other is
// the code if the process ended without telling why.
func (p *Page) finish(err error, other string) {
	var v ipc.Violation
	var version *ipc.VersionError
	switch {
	case errors.As(err, &v):
		p.fail(ipc.CodeProtocol, string(v))
	case errors.Is(err, ipc.ErrFlood):
		p.fail(ipc.CodeFlood, "")
	case errors.Is(err, ipc.ErrStuck):
		p.fail(ipc.CodeSilent, "")
	case errors.As(err, &version):
		p.fail(ipc.CodeStart, version.Error())
	}
	p.conn.Close(err)
	// It has probably ended, and then its exit status tells more.
	select {
	case <-p.proc.Done():
	case <-time.After(time.Second):
	}
	p.proc.Kill()
	p.fail(p.diagnose(p.proc.Wait(), other))
	p.cancel()
	p.b.databases.close(p)
	p.b.storage.unregister(p)
	p.b.forget(p)
	close(p.done)
}

func (p *Page) diagnose(err error, other string) (code, detail string) {
	text := p.stderr.String()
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

// fail ends the page for a reason. Later reasons are ignored.
func (p *Page) fail(code, detail string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		p.err = &PageError{code, detail}
	}
	if p.proc != nil {
		p.proc.Kill()
	}
}

// watch looks at the process from outside.
func (p *Page) watch(stop <-chan struct{}) {
	l := p.b.config.Limits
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
		if n, err := p.proc.Memory(); err != nil {
			// Normal for a process that ends, but no reason to go without a limit.
			if blind++; blind > 50 {
				p.fail(ipc.CodeMemory, "it cannot be measured: "+err.Error())
				return
			}
		} else if blind = 0; n > l.Memory {
			p.fail(ipc.CodeMemory, fmt.Sprintf("%d MiB", n>>20))
			return
		}
		if i%20 != 0 {
			continue
		}
		select {
		case <-answered:
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), l.Answer)
				defer cancel()
				if _, err := p.conn.Call(ctx, ipc.Ping, nil, nil, nil); errors.Is(err, context.DeadlineExceeded) {
					p.fail(ipc.CodeSilent, "")
				}
				answered <- struct{}{}
			}()
		default:
		}
	}
}

// Eval runs a script and returns its value. A script that throws gives an
// *ipc.Error with the code ipc.CodeException, one that takes too long gives
// ipc.CodeDeadline, and a page that is gone gives a *PageError.
func (p *Page) Eval(ctx context.Context, name, source string) (ipc.Value, error) {
	timeout := p.b.config.Limits.Eval
	if at, ok := ctx.Deadline(); ok {
		timeout = max(time.Until(at), time.Millisecond)
	}
	// An honest process answers at the deadline, so wait a little longer.
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout+p.b.config.Limits.Answer)
	defer cancel()
	defer context.AfterFunc(ctx, func() {
		if ctx.Err() == context.Canceled {
			cancel()
		}
	})()
	var v ipc.Value
	body, err := p.conn.Call(call, ipc.Eval, ipc.EvalParams{Name: name, Timeout: max(timeout.Milliseconds(), 1)}, strings.NewReader(source), &v)
	if body != nil {
		body.Close()
	}
	var e *ipc.Error
	switch {
	case err == nil:
		return v, nil
	case ctx.Err() == context.Canceled:
		return v, ctx.Err()
	case errors.As(err, &e):
		return v, e
	case call.Err() == context.DeadlineExceeded:
		p.fail(ipc.CodeSilent, "")
		<-p.done
		return v, p.err
	case errors.Is(err, context.DeadlineExceeded): // the process said so
		return v, &ipc.Error{Code: ipc.CodeDeadline, Message: "the script took too long"}
	}
	select {
	case <-p.conn.Done():
		<-p.done
		return v, p.err
	default:
		return v, err // for example a script name that is too long
	}
}

func (p *Page) event(method string, params json.RawMessage) error {
	switch method {
	case ipc.Console:
	case ipc.Navigate:
		var n ipc.Navigation
		if err := ipc.Decode(params, &n); err != nil {
			return err
		}
		if err := checkNavigation(n); err != nil {
			return err
		}
		if !p.navigations.take() {
			return nil
		}
		u, err := url.Parse(n.URL, p.url)
		if err != nil || len(u.Href()) > ipc.MaxNavigationURL {
			return nil
		}
		if u.Protocol() != "http:" && u.Protocol() != "https:" {
			if n.Method != "GET" || !engine.AppScheme(n.URL) || strings.IndexFunc(n.URL, unicode.IsControl) >= 0 {
				return nil
			}
		}
		n.URL = u.Href()
		if p.b.config.OnNavigate != nil {
			p.b.config.OnNavigate(p, n)
		}
		return nil
	default:
		return ipc.Violationf("event %.40q", method)
	}
	var m ipc.ConsoleMessage
	if err := ipc.Decode(params, &m); err != nil {
		return err
	}
	switch m.Level {
	case "debug", "error", "info", "log", "warn":
	default:
		return ipc.Violation("console level")
	}
	if p.b.config.OnConsole != nil {
		p.b.config.OnConsole(p, m)
	}
	return nil
}

func (p *Page) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	switch method {
	case ipc.IDB:
		return p.databaseRequest(params, body)
	case ipc.StorageRead, ipc.StorageWrite:
		return p.storageRequest(method, params, body)
	case ipc.Fetch:
		return p.fetch(ctx, params, body)
	case ipc.SocketOpen:
		return p.openSocket(ctx, params)
	case ipc.SocketSend:
		return p.sendSocket(params, body)
	case ipc.Cookie, ipc.SetCookie:
		var c ipc.CookieText
		if method == ipc.SetCookie {
			if err := ipc.Decode(params, &c); err != nil {
				return nil, nil, err
			}
		}
		if p.origin == "null" {
			return ipc.CookieText{}, nil, nil
		}
		jar := p.b.config.Client.Jar()
		if method == ipc.SetCookie {
			jar.SetDocumentCookie(p.url, c.Text, p.cookies()) // the page is not told about a bad one
			return nil, nil, nil
		}
		return ipc.CookieText{Text: jar.DocumentCookie(p.url, p.cookies())}, nil, nil
	}
	return nil, nil, ipc.Violationf("request %.40q", method)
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

// clean makes text of a content process safe for a terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == ' ' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.ReplaceAll(s, "\t", " "))
}
