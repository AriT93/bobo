// Package engineproc runs pages in bobo-engine, a program of its own. It
// imports none of the engine, so bobo does not grow by it.
package engineproc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

// Program is the name of the engine on PATH.
const Program = "bobo-engine"

// ErrNotFound means that bobo-engine is not installed.
var ErrNotFound = errors.New("install the bobo-engine package matching your bobo version, or put the matching binary next to bobo or on PATH")

// ErrStopped means that bobo-engine has ended.
var ErrStopped = errors.New("bobo-engine stopped")

// Options configure an Engine.
type Options struct {
	ipc.BrokerOptions
	Auth    func(context.Context, ipc.Challenge) ipc.Credentials
	Local   func(ipc.LocalBlock)
	AppLink func(ipc.AppLink)
	// Popup hears that a page opened a popup, or that a popup closes. See
	// Page.Pending. For a popup that a popup wanted, ignored is its address.
	Popup   func(p *Page, ignored string)
	Version string // of bobo; bobo-engine must have the same
	Path    string // default: Program on PATH
	Args    []string
	// AllowNoSandbox lets pages run without isolation, for development.
	AllowNoSandbox bool
	Stderr         io.Writer
}

// Engine is a running bobo-engine.
type Engine struct {
	auth    func(context.Context, ipc.Challenge) ipc.Credentials
	local   func(ipc.LocalBlock)
	appLink func(ipc.AppLink)
	popup   func(*Page, string)
	cmd     *exec.Cmd
	conn    *ipc.Conn
	done    chan struct{}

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
	changed chan struct{}
	done    chan struct{}
	err     error
}

// Start starts bobo-engine and checks its version.
func Start(ctx context.Context, o Options) (*Engine, error) {
	path := o.Path
	if path == "" {
		var err error
		if exe, e := os.Executable(); e == nil {
			path, _ = exec.LookPath(filepath.Join(filepath.Dir(exe), Program))
		}
		if path == "" {
			path, err = exec.LookPath(Program)
		}
		if err != nil {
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
	detail, err := json.Marshal(o.BrokerOptions)
	if err != nil {
		return nil, err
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
	e := &Engine{auth: o.Auth, local: o.Local, appLink: o.AppLink, popup: o.Popup, cmd: cmd, done: make(chan struct{}), pages: map[uint64]*Page{}}
	e.conn = ipc.New(out, in, ipc.Options{Parent: true, Handler: e.handle, Event: e.event, OnFail: func(error) { in.Close() }})
	stop := context.AfterFunc(ctx, func() { e.conn.Close(ctx.Err()); e.kill() })
	defer stop()
	if _, err := e.conn.Handshake(ipc.Hello{Version: o.Version, Role: ipc.RoleBobo, Detail: detail}); err != nil {
		e.end()
		return nil, fmt.Errorf("start %s: %w", path, err)
	}
	go func() {
		e.conn.Serve()
		e.end()
	}()
	if o.Args == nil {
		if _, err := e.conn.Call(ctx, ipc.Ready, nil, nil, nil); err != nil {
			e.Close()
			return nil, fmt.Errorf("start %s: %w", path, err)
		}
	}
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
	case ipc.PageAppLink:
		var m ipc.AppLink
		if err := ipc.Decode(params, &m); err != nil {
			return err
		}
		if e.appLink != nil {
			e.appLink(m)
		}
	case ipc.PageLocal:
		var m ipc.LocalBlock
		if err := ipc.Decode(params, &m); err != nil {
			return err
		}
		if e.local != nil {
			e.local(m)
		}
	case ipc.PageNavigate:
		var m ipc.PageNavigation
		if err := ipc.Decode(params, &m); err != nil {
			return err
		}
		e.mu.Lock()
		if p := e.pages[m.Page]; p != nil {
			select {
			case p.changed <- struct{}{}:
			default:
			}
		}
		e.mu.Unlock()
	case ipc.PagePopup, ipc.PagePopupIgnored, ipc.PageClosing:
		var m ipc.PagePopupParams
		if err := ipc.Decode(params, &m); err != nil {
			return err
		}
		if method != ipc.PagePopupIgnored {
			m.URL = ""
		}
		e.mu.Lock()
		p := e.pages[m.Page]
		if p != nil && m.URL == "" {
			select {
			case p.changed <- struct{}{}:
			default:
			}
		}
		e.mu.Unlock()
		if p != nil && e.popup != nil {
			e.popup(p, m.URL)
		}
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
	return e.OpenPage(ctx, ipc.PageOpenParams{URL: url}, console)
}
func (e *Engine) OpenPage(ctx context.Context, a ipc.PageOpenParams, console func(ipc.ConsoleMessage)) (*Page, error) {
	p := &Page{e: e, console: console, done: make(chan struct{}), changed: make(chan struct{}, 1)}
	e.mu.Lock()
	e.next++
	p.id = e.next
	e.pages[p.id] = p
	e.mu.Unlock()
	a.Page = p.id
	_, err := e.conn.Call(ctx, ipc.PageOpen, a, nil, &p.PageOpened)
	if err != nil {
		e.mu.Lock()
		delete(e.pages, p.id)
		e.mu.Unlock()
		if ctx.Err() != nil {
			go p.Close(context.Background())
		}
		return nil, e.failure(err)
	}
	return p, nil
}

// Eval runs a script and returns its value, or that of its promise.
func (p *Page) Eval(ctx context.Context, name, source string) (v ipc.Value, err error) {
	return p.eval(ctx, ipc.PageEvalParams{Page: p.id, Name: name}, source)
}

// Act is Eval for what the user does, after which the page may open a popup.
func (p *Page) Act(ctx context.Context, name, source string) (v ipc.Value, err error) {
	return p.eval(ctx, ipc.PageEvalParams{Page: p.id, Name: name, User: true}, source)
}

func (p *Page) Frames(ctx context.Context) (frames []ipc.FrameDoc, err error) {
	_, err = p.e.conn.Call(ctx, ipc.PageFrames, ipc.PageID{Page: p.id}, nil, &frames)
	return frames, p.e.failure(err)
}

func (p *Page) FrameEval(ctx context.Context, id uint64, source string) (ipc.Value, error) {
	return p.eval(ctx, ipc.PageEvalParams{Page: p.id, Document: id, Name: "bobo"}, source)
}

func (p *Page) SetFiles(ctx context.Context, a ipc.Files, body io.Reader) error {
	a.Page = p.id
	_, err := p.e.conn.Call(ctx, ipc.PageFiles, a, body, nil)
	return p.e.failure(err)
}

func (p *Page) eval(ctx context.Context, a ipc.PageEvalParams, source string) (v ipc.Value, err error) {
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

func (e *Engine) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	if method != ipc.Auth {
		return nil, nil, &ipc.Error{Code: ipc.CodeMethod, Message: "unknown method"}
	}
	var a ipc.Challenge
	if err := ipc.Decode(params, &a); err != nil {
		return nil, nil, err
	}
	if e.auth == nil {
		return ipc.Credentials{Cancel: true}, nil, nil
	}
	return e.auth(ctx, a), nil, nil
}

func (e *Engine) Grant(ctx context.Context, origin string) error {
	_, err := e.conn.Call(ctx, ipc.Grant, origin, nil, nil)
	return e.failure(err)
}

func (p *Page) Pending(ctx context.Context) (n ipc.PageNavigation, err error) {
	_, err = p.e.conn.Call(ctx, ipc.PagePending, ipc.PageID{Page: p.id}, nil, &n)
	return n, p.e.failure(err)
}

func (p *Page) Settle(ctx context.Context, quiet, timeLimit time.Duration) (v ipc.Settled, err error) {
	_, err = p.e.conn.Call(ctx, ipc.PageSettle, ipc.PageSettleParams{Page: p.id, Quiet: quiet.Milliseconds(), Timeout: timeLimit.Milliseconds()}, nil, &v)
	return v, p.e.failure(err)
}

func (p *Page) Document(ctx context.Context, o ipc.DocumentParams) (info ipc.DocumentInfo, html string, err error) {
	body, err := p.e.conn.Call(ctx, ipc.PageDocument, ipc.PageDocumentParams{Page: p.id, DocumentParams: o}, nil, &info)
	if err != nil {
		return info, "", p.e.failure(err)
	}
	if body == nil {
		return info, "", io.ErrUnexpectedEOF
	}
	defer body.Close()
	stop := context.AfterFunc(ctx, func() { body.Close() })
	defer stop()
	b, err := io.ReadAll(body)
	return info, string(b), p.e.failure(err)
}

func (p *Page) Source(ctx context.Context) ([]byte, error) {
	body, err := p.e.conn.Call(ctx, ipc.PageSource, ipc.PageID{Page: p.id}, nil, nil)
	if err != nil {
		return nil, p.e.failure(err)
	}
	if body == nil {
		return nil, io.ErrUnexpectedEOF
	}
	defer body.Close()
	stop := context.AfterFunc(ctx, func() { body.Close() })
	defer stop()
	return io.ReadAll(body)
}

// Changed tells that the page asked for a navigation. See Pending.
func (p *Page) Changed() <-chan struct{} { return p.changed }

func (e *Engine) CloseTab(id uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e.conn.Call(ctx, ipc.TabClose, id, nil, nil)
}

func (e *Engine) ImportLogin(ctx context.Context, login ipc.Login) (ipc.LoginResult, error) {
	var result ipc.LoginResult
	data, err := json.Marshal(login)
	if err != nil {
		return result, err
	}
	_, err = e.conn.Call(ctx, ipc.ImportLogin, nil, bytes.NewReader(data), &result)
	return result, e.failure(err)
}

// Child returns the lifetime ID of the current document of a child frame.
func (p *Page) Child(ctx context.Context, document uint64, index int) (id uint64, err error) {
	_, err = p.e.conn.Call(ctx, ipc.PageChild, ipc.Child{Page: p.id, Document: document, Index: index}, nil, &id)
	return id, p.e.failure(err)
}

func (p *Page) Cookies(ctx context.Context, a ipc.Cookies) (result ipc.CookieResult, err error) {
	a.Page = p.id
	_, err = p.e.conn.Call(ctx, ipc.PageCookies, a, nil, &result)
	return result, p.e.failure(err)
}
