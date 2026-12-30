package web

// WebSocket connections: the host does them, jsapi/websocket.js is the API.

import (
	"context"
	"sync"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
)

// SocketHost is a Host that can open WebSocket connections. Without it they all
// fail.
type SocketHost interface {
	// OpenSocket connects to a ws or wss URL. The connection ends when ctx
	// does. It runs on a goroutine of its own.
	OpenSocket(ctx context.Context, url string, protocols []string) (Socket, error)
}

// Socket is a WebSocket connection. Receive and Send each run on a goroutine of
// their own. A SocketClose message has the reason as its data.
type Socket interface {
	Protocol() string
	Receive() (kind byte, code int, data []byte, err error)
	Send(ctx context.Context, kind byte, code int, data []byte) error
	Close() error
}

// The kinds of a message of a Socket.
const (
	SocketText byte = iota + 1
	SocketBinary
	SocketClose
)

const (
	maxSockets      = 32 // of a page at a time
	maxSocketUnsent = 16 << 20
)

type outgoing struct {
	kind byte
	code int
	data []byte
}

// connection is the handle of a WebSocket of a script.
type connection struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	queue  []outgoing
	wake   chan struct{}
}

var connectionClass = &js.Class{Name: "SocketHandle"}

func (n *natives) sockets() {
	w := n.w
	// socket(url, protocols, on(type, a, b)) gives a handle.
	n.add("socket", 3, func(c *js.Call) (js.Value, error) {
		url, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		var protocols []string
		list, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		if list != "" {
			protocols = dom.Tokens(list)
		}
		host, ok := w.host.(SocketHost)
		if !ok || !w.allows(Request{URL: url}) || w.socketCount.Load() >= maxSockets {
			return js.Null, nil
		}
		on, err := w.rt.NewRef(nil, c.Arg(2))
		if err != nil {
			return js.Undefined, err
		}
		x := &connection{wake: make(chan struct{}, 1)}
		ctx, cancel := context.WithCancel(w.ctx)
		x.cancel = cancel
		handle, err := c.Realm.Wrap(connectionClass, x)
		if err != nil {
			cancel()
			return js.Undefined, err
		}
		w.socketCount.Add(1)
		go w.receive(ctx, x, on, host, url, protocols, w.loop.Begin())
		return handle, nil
	})
	connectionOf := func(c *js.Call) (*connection, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		x, ok := o.(*connection)
		if !ok {
			return nil, js.TypeErrorf("not a handle")
		}
		return x, nil
	}
	// socketSend(handle, data, code) queues a text, a binary message, or with a
	// code, which may be 0, a close. It gives the size.
	n.add("socketSend", 3, func(c *js.Call) (js.Value, error) {
		x, err := connectionOf(c)
		if err != nil {
			return js.Undefined, err
		}
		var m outgoing
		if v := c.Arg(1); v.Kind() == js.KindString {
			s, err := c.Realm.ToString(v)
			if err != nil {
				return js.Undefined, err
			}
			m.kind, m.data = SocketText, []byte(js.USVString(s))
		} else {
			m.kind = SocketBinary
			if m.data, err = c.Realm.Bytes(v); err != nil {
				return js.Undefined, err
			}
		}
		if v := c.Arg(2); !v.IsUndefined() {
			f, _ := v.Float()
			m.kind, m.code = SocketClose, int(f)
		}
		size := len(m.data)
		if w.unsent.Add(int64(size)) > maxSocketUnsent {
			w.unsent.Add(int64(-size))
			w.host.Console("error", "a WebSocket with too much unsent data was closed")
			x.cancel()
			return js.Number(float64(size)), nil
		}
		x.mu.Lock()
		x.queue = append(x.queue, m)
		x.mu.Unlock()
		select {
		case x.wake <- struct{}{}:
		default:
		}
		return js.Number(float64(size)), nil
	})
	n.add("socketAbort", 1, func(c *js.Call) (js.Value, error) {
		x, err := connectionOf(c)
		if err != nil {
			return js.Undefined, err
		}
		x.cancel()
		return js.Undefined, nil
	})
}

// receive connects and then hands the messages to the script, one at a time, so
// that a fast server waits for a slow page.
func (w *Window) receive(ctx context.Context, x *connection, on *js.Ref, host SocketHost, url string, protocols []string, opened func()) {
	defer x.cancel()
	defer opened()
	// tell calls the script and waits for it, unless the page goes away.
	tell := func(args func(rl *js.Realm) ([]js.Value, error), last bool) bool {
		done := make(chan struct{})
		w.loop.Post(js.SourceNetwork, func() error {
			defer close(done)
			if last {
				w.socketCount.Add(-1)
			}
			a, err := args(w.rl)
			switch {
			case err != nil:
				w.report(err)
				if last {
					on.Release()
				}
			case last:
				w.run(on, a...)
			default:
				w.again(on, a)
			}
			return nil
		})
		select {
		case <-done:
			return true
		case <-ctx.Done():
			return false
		}
	}
	event := func(name string, values ...any) func(rl *js.Realm) ([]js.Value, error) {
		return func(rl *js.Realm) (out []js.Value, err error) {
			for _, v := range append([]any{name}, values...) {
				var x js.Value
				switch v := v.(type) {
				case string:
					x, err = rl.NewString(v)
				case int:
					x = js.Number(float64(v))
				case []byte:
					x, err = rl.NewView("Uint8Array", v)
				}
				if err != nil {
					return nil, err
				}
				out = append(out, x)
			}
			return out, nil
		}
	}
	lost := event("close", 1006, "")
	s, err := host.OpenSocket(ctx, url, protocols)
	if err != nil {
		// Posted last, as a script may have given up already.
		w.loop.Post(js.SourceNetwork, func() error {
			w.socketCount.Add(-1)
			if a, err := lost(w.rl); err == nil {
				w.run(on, a...)
			} else {
				on.Release()
			}
			return nil
		})
		return
	}
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	if !tell(event("open", s.Protocol()), false) {
		tell(lost, true)
		return
	}
	opened()
	sending, sent := context.WithCancel(ctx)
	defer sent()
	go func() {
		for {
			select {
			case <-x.wake:
			case <-sending.Done():
				return
			}
			x.mu.Lock()
			queue := x.queue
			x.queue = nil
			x.mu.Unlock()
			for _, m := range queue {
				size := len(m.data)
				count := func() {
					w.loop.Post(js.SourceNetwork, func() error {
						if a, err := event("sent", size)(w.rl); err == nil {
							w.again(on, a)
						}
						return nil
					})
				}
				// The buffer of a connection takes a short message at once. It
				// counts as sent before the answer to it can arrive.
				short := size <= 16<<10
				if short && m.kind != SocketClose {
					count()
				}
				err := s.Send(sending, m.kind, m.code, m.data)
				w.unsent.Add(int64(-size))
				if err == nil && !short && m.kind != SocketClose {
					count()
				}
			}
		}
	}()
	for {
		kind, code, data, err := s.Receive()
		switch {
		case err != nil:
			tell(lost, true)
			return
		case kind == SocketClose:
			tell(event("close", code, string(data)), true)
			return
		case kind == SocketText:
			tell(event("text", string(data)), false)
		default:
			tell(event("binary", data), false)
		}
	}
}

// again is run for a callback that stays.
func (w *Window) again(ref *js.Ref, args []js.Value) {
	v, ok := ref.Value()
	if !ok {
		return
	}
	_, err := w.rl.Call(v, js.Undefined, args...)
	if cerr := w.rt.Checkpoint(); err == nil {
		err = cerr
	}
	w.report(err)
}
