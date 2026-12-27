// Package engineproc runs pages in bobo-engine, a program of its own. It
// imports none of the engine, so bobo does not grow by it. No engine of
// internal/engine uses it yet.
package engineproc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

// Program is the name of the engine on PATH.
const Program = "bobo-engine"

// ErrNotFound means that bobo-engine is not installed.
var ErrNotFound = errors.New("bobo-engine is not on PATH")

// ErrStopped means that bobo-engine has ended.
var ErrStopped = errors.New("bobo-engine stopped")

// Options configure an Engine.
type Options struct {
	Version string // of bobo; bobo-engine must have the same
	Path    string // default: Program on PATH
	Args    []string
	// AllowNoSandbox lets pages run without isolation, for development.
	AllowNoSandbox bool
	Stderr         io.Writer
}

// Engine is a running bobo-engine.
type Engine struct {
	cmd  *exec.Cmd
	conn *ipc.Conn
	done chan struct{}

	mu     sync.Mutex
	next   uint64
	pages  map[uint64]*Page
	reaped bool
}

// Page is a page in the engine. Its process may end at any time.
type Page struct {
	e  *Engine
	id uint64
	ipc.PageOpened

	console func(ipc.ConsoleMessage)
	done    chan struct{}
	err     error
}

// Start starts bobo-engine and checks its version.
func Start(ctx context.Context, o Options) (*Engine, error) {
	path := o.Path
	if path == "" {
		var err error
		if path, err = exec.LookPath(Program); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
	}
	args := o.Args
	if args == nil {
		args = []string{"broker"}
	}
	if o.AllowNoSandbox {
		args = append(slices.Clone(args), "-allow-no-sandbox")
	}
	cmd := exec.Command(path, args...)
	cmd.Env = environment(os.Environ())
	cmd.Stderr = o.Stderr
	cmd.WaitDelay = time.Second
	ownGroup(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	e := &Engine{cmd: cmd, done: make(chan struct{}), pages: map[uint64]*Page{}}
	e.conn = ipc.New(out, in, ipc.Options{Parent: true, Event: e.event, OnFail: func(error) { in.Close() }})
	stop := context.AfterFunc(ctx, func() { e.conn.Close(ctx.Err()); e.kill() })
	defer stop()
	if _, err := e.conn.Handshake(ipc.Hello{Version: o.Version, Role: ipc.RoleBobo}); err != nil {
		e.end()
		return nil, fmt.Errorf("start %s: %w", path, err)
	}
	go func() {
		e.conn.Serve()
		e.end()
	}()
	return e, nil
}

// environment keeps what requests need, proxies and certificates, and the time
// zone.
func environment(all []string) []string {
	keep := []string{}
	for _, v := range all {
		name, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(name) {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR", "TZ":
			keep = append(keep, v)
		}
	}
	return keep
}

// kill ends the program and its content processes, if it has not been reaped.
// After that its number could belong to somebody else.
func (e *Engine) kill() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.reaped {
		killGroup(e.cmd)
	}
}

// end cleans up after the program has closed its output, which it does when it
// ends, or after it broke the protocol.
func (e *Engine) end() {
	e.kill()
	e.mu.Lock()
	e.reaped = true
	e.mu.Unlock()
	e.conn.Close(nil)
	e.cmd.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, p := range e.pages {
		delete(e.pages, id)
		p.err = ErrStopped
		close(p.done)
	}
	close(e.done)
}

// Done is closed when the program has ended.
func (e *Engine) Done() <-chan struct{} { return e.done }

// Close ends all pages and the program.
func (e *Engine) Close() {
	e.conn.Close(nil)
	defer time.AfterFunc(5*time.Second, e.kill).Stop()
	<-e.done
}

func (e *Engine) event(method string, params json.RawMessage) error {
	switch method {
	case ipc.PageConsole:
		var m ipc.PageMessage
		if err := ipc.Decode(params, &m); err != nil {
			return err
		}
		e.mu.Lock()
		p := e.pages[m.Page]
		e.mu.Unlock()
		if p != nil && p.console != nil {
			p.console(m.ConsoleMessage)
		}
	case ipc.PageGone:
		var m ipc.PageEnd
		if err := ipc.Decode(params, &m); err != nil {
			return err
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if p := e.pages[m.Page]; p != nil {
			delete(e.pages, m.Page)
			p.err = &m.Error
			close(p.done)
		}
	}
	return nil
}

// failure prefers the reason why the connection ended.
func (e *Engine) failure(err error) error {
	var known *ipc.Error
	if err == nil || errors.As(err, &known) || e.conn.Err() == nil {
		return err
	}
	return ErrStopped
}

// Open loads a page. console gets its messages and must not block. It may be
// nil. Errors about the page are *ipc.Error.
func (e *Engine) Open(ctx context.Context, url string, console func(ipc.ConsoleMessage)) (*Page, error) {
	p := &Page{e: e, console: console, done: make(chan struct{})}
	e.mu.Lock()
	e.next++
	p.id = e.next
	e.pages[p.id] = p
	e.mu.Unlock()
	_, err := e.conn.Call(ctx, ipc.PageOpen, ipc.PageOpenParams{Page: p.id, URL: url}, nil, &p.PageOpened)
	if err != nil {
		e.mu.Lock()
		delete(e.pages, p.id)
		e.mu.Unlock()
		return nil, e.failure(err)
	}
	return p, nil
}

// Eval runs a script and returns its value, or that of its promise.
func (p *Page) Eval(ctx context.Context, name, source string) (v ipc.Value, err error) {
	a := ipc.PageEvalParams{Page: p.id, Name: name}
	if at, ok := ctx.Deadline(); ok {
		a.Timeout = max(time.Until(at).Milliseconds(), 1)
	}
	_, err = p.e.conn.Call(ctx, ipc.PageEval, a, strings.NewReader(source), &v)
	return v, p.e.failure(err)
}

// Done is closed when the page is gone without Close.
func (p *Page) Done() <-chan struct{} { return p.done }

// Err tells why the page is gone: an *ipc.Error with one of the page codes, or
// ErrStopped.
func (p *Page) Err() error {
	select {
	case <-p.done:
		return p.err
	default:
		return nil
	}
}

// Close ends the page.
func (p *Page) Close(ctx context.Context) error {
	_, err := p.e.conn.Call(ctx, ipc.PageClose, ipc.PageID{Page: p.id}, nil, nil)
	p.e.mu.Lock()
	delete(p.e.pages, p.id)
	p.e.mu.Unlock()
	return p.e.failure(err)
}
