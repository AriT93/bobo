// Package content is the process that runs the scripts of one page. It talks
// to the broker through its standard input and output and can do nothing else.
// README.md in engine/broker has the design.
package content

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/sandbox"
	"github.com/AriT93/bobo/engine/wasm"
)

// Limits bound a page from the inside. The broker has its own on top.
type Limits struct {
	JSMemory, WasmMemory int64
	// Kernel is a bound for all memory that the kernel enforces on Linux.
	Kernel int64
	Task   time.Duration // a task that takes longer is interrupted
	// Overdue is how long a script may go on after that before the process ends.
	Overdue time.Duration
	Compile time.Duration // of a WebAssembly module
}

// Args encodes the limits for the command line.
func (l Limits) Args() []string {
	return []string{
		fmt.Sprint("-js-memory=", l.JSMemory), fmt.Sprint("-wasm-memory=", l.WasmMemory), fmt.Sprint("-memory=", l.Kernel),
		fmt.Sprint("-task=", l.Task), fmt.Sprint("-overdue=", l.Overdue), fmt.Sprint("-compile=", l.Compile),
	}
}

// NoSandbox is the argument that lets the process run without isolation.
const NoSandbox = "-no-sandbox"

const maxSource = 16 << 20

type page struct {
	conn  *ipc.Conn
	rt    *js.Runtime
	loop  *js.Loop
	realm *js.Realm
	wasm  *wasm.Engine

	quota  float64 // console messages, see console
	quotaT time.Time
	missed int
}

// Main runs the process and returns its exit status.
func Main(version string, args []string) int {
	in, out := os.Stdin, os.Stdout
	os.Stdout = os.Stderr // so that nothing else writes into the protocol
	var l Limits
	f := flag.NewFlagSet("content", flag.ContinueOnError)
	f.Int64Var(&l.JSMemory, "js-memory", 0, "")
	f.Int64Var(&l.WasmMemory, "wasm-memory", 0, "")
	f.Int64Var(&l.Kernel, "memory", 0, "")
	f.DurationVar(&l.Task, "task", 10*time.Second, "")
	f.DurationVar(&l.Overdue, "overdue", 3*time.Second, "")
	f.DurationVar(&l.Compile, "compile", time.Minute, "")
	off := f.Bool(NoSandbox[1:], false, "")
	if f.Parse(args) != nil {
		return 2
	}
	// A page has one thread for scripts. The others collect garbage and compile.
	runtime.GOMAXPROCS(min(runtime.NumCPU(), 4))

	// The engine starts before the sandbox does, while it may still read the
	// time zone. No byte from outside has been read yet.
	p := &page{quota: consoleBurst}
	if err := p.start(l); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	status, serr := sandbox.Enter(l.Kernel, *off)
	detail := ipc.ContentDetail{Active: status.Active, Sandbox: status.String()}
	if serr != nil {
		detail.Sandbox = serr.Error()
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return 1
	}
	p.conn = ipc.New(in, out, ipc.Options{Handler: p.handle, Pace: true, OnFail: func(err error) {
		// The broker is gone, or it is about to end us anyway.
		if err != io.EOF {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}})
	if _, err := p.conn.Handshake(ipc.Hello{Version: version, Role: ipc.RoleContent, Detail: b}); err != nil || serr != nil {
		return 1
	}
	go p.conn.Serve()
	go p.watch(l)
	err = p.loop.Run(context.Background())
	fmt.Fprintln(os.Stderr, err)
	return ipc.ExitBroken
}

func (p *page) start(l Limits) (err error) {
	p.rt, err = js.New(js.Options{
		MemoryLimit: l.JSMemory,
		OnError:     func(_ *js.Realm, err error) { p.say("error", "Uncaught "+describe(err)) },
		OnRejection: func(rl *js.Realm, r js.Rejection) {
			if !r.Handled {
				text, err := p.text(rl, r.Reason)
				if err != nil {
					text = "a value"
				}
				p.say("error", "Uncaught (in promise) "+text)
			}
		},
		OnPanic: func(v any, stack []byte) { fmt.Fprintf(os.Stderr, "panic in a host function: %v\n%s\n", v, stack) },
	})
	if err != nil {
		return err
	}
	p.loop = js.NewLoop(p.rt, js.LoopOptions{TaskLimit: l.Task, Prefer: []js.Source{js.SourceUser}})
	if p.wasm, err = wasm.New(p.rt, wasm.Options{Loop: p.loop, MaxMemory: l.WasmMemory, Response: wasmResponse}); err != nil {
		return err
	}
	debug.SetMemoryLimit(max(l.JSMemory, 256<<20)) // of Go's heap, a soft one
	return p.rt.Do(context.Background(), func() error {
		if p.realm, err = p.rt.NewRealm(); err != nil {
			return err
		}
		if err := p.install(); err != nil {
			return err
		}
		if err := p.wasm.Install(p.realm); err != nil {
			return err
		}
		_, err := p.realm.Eval("start", "new Date().getTimezoneOffset()")
		return err
	})
}

// watch ends the process when something runs on that nothing can stop.
func (p *page) watch(l Limits) {
	for range time.Tick(100 * time.Millisecond) {
		if p.rt.Overdue() > l.Overdue {
			os.Exit(ipc.ExitScript)
		}
		if p.wasm.Compiling() > l.Compile {
			os.Exit(ipc.ExitCompile)
		}
	}
}

func (p *page) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	switch method {
	case ipc.Ping:
		return nil, nil, nil
	case ipc.Eval:
		var a ipc.EvalParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		src, err := io.ReadAll(io.LimitReader(body, maxSource+1))
		if err != nil {
			return nil, nil, err
		}
		if len(src) > maxSource {
			return nil, nil, &ipc.Error{Code: ipc.CodeTooLarge, Message: "the script is too large"}
		}
		ctx, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
		defer cancel()
		v, err := p.eval(ctx, a.Name, string(src))
		if ctx.Err() == context.DeadlineExceeded {
			err = &ipc.Error{Code: ipc.CodeDeadline, Message: "the script took too long"}
		}
		return v, nil, err
	}
	return nil, nil, &ipc.Error{Code: ipc.CodeMethod, Message: "unknown method"}
}

// eval runs a script as a task and waits for its value.
func (p *page) eval(ctx context.Context, name, src string) (ipc.Value, error) {
	type result struct {
		v   ipc.Value
		err error
	}
	done := make(chan result, 1)
	finish := func(v ipc.Value, err error) {
		select {
		case done <- result{v, err}:
		default:
		}
	}
	var mu sync.Mutex // held to change or use running
	running := false
	set := func(on bool) { mu.Lock(); running = on; mu.Unlock() }

	p.loop.Post(js.SourceUser, func() error {
		if ctx.Err() != nil {
			return nil
		}
		set(true)
		defer set(false)
		v, err := p.realm.Eval(name, src)
		if err != nil {
			finish(ipc.Value{}, scriptError(err))
			return nil
		}
		if !p.rt.IsPromise(v) {
			finish(p.show(p.realm, v))
			return nil
		}
		return p.realm.Then(v, func(c *js.Call) (js.Value, error) {
			finish(p.show(c.Realm, c.Arg(0)))
			return js.Undefined, nil
		}, func(c *js.Call) (js.Value, error) {
			text, err := p.text(c.Realm, c.Arg(0))
			if err != nil {
				text = "a value"
			}
			finish(ipc.Value{}, &ipc.Error{Code: ipc.CodeException, Message: text})
			return js.Undefined, nil
		})
	})
	select {
	case r := <-done:
		return r.v, r.err
	case <-ctx.Done():
		mu.Lock()
		if running {
			p.loop.Interrupt()
		}
		mu.Unlock()
		return ipc.Value{}, ctx.Err()
	}
}

func describe(err error) string {
	var e *js.Exception
	if errors.As(err, &e) && e.Stack != "" {
		return e.Error() + "\n" + e.Stack
	}
	return err.Error()
}

func scriptError(err error) error {
	if errors.Is(err, js.ErrInterrupted) {
		return &ipc.Error{Code: ipc.CodeDeadline, Message: "the script took too long"}
	}
	return &ipc.Error{Code: ipc.CodeException, Message: describe(err)}
}
