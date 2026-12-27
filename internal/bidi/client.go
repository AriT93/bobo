// Package bidi connects to a local WebDriver BiDi endpoint.
package bidi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"sync"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

type Error struct {
	Code       string `json:"error"`
	Message    string `json:"message"`
	Stacktrace string `json:"stacktrace"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

type Event struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type message struct {
	Event
	Error
	ID     uint64          `json:"id"`
	Type   string          `json:"type"`
	Result json.RawMessage `json:"result"`
}

type Client struct {
	Version int // Firefox's major version, 0 if unknown

	conn     net.Conn
	done     chan struct{}
	writes   chan wsutil.Message
	pongs    chan wsutil.Message
	mu       sync.Mutex
	err      error
	next     uint64
	pending  map[uint64]chan message
	queues   map[*Queue]bool
	shutdown func()
	cleanup  func() error
	workers  sync.WaitGroup
	once     sync.Once
	closeErr error
}

func Dial(ctx context.Context, address string) (*Client, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "ws" || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
		return nil, errors.New("BiDi requires a loopback ws address with a port")
	}
	conn, reader, _, err := ws.Dial(ctx, address)
	if err != nil {
		return nil, err
	}
	var r io.Reader = conn
	if reader != nil {
		r = reader
	}
	c := &Client{conn: conn, done: make(chan struct{}), writes: make(chan wsutil.Message), pongs: make(chan wsutil.Message, 16), pending: make(map[uint64]chan message), queues: make(map[*Queue]bool)}
	c.workers.Add(2)
	go c.write()
	go c.read(r)
	return c, nil
}

func (c *Client) stop(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	c.err = err
	close(c.done)
	c.conn.Close()
	for q := range c.queues {
		q.finish(err)
	}
}

func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) Close() error {
	c.once.Do(func() {
		if c.shutdown != nil {
			c.shutdown()
		}
		c.stop(net.ErrClosed)
		c.workers.Wait()
		if c.cleanup != nil {
			c.closeErr = c.cleanup()
		}
	})
	return c.closeErr
}

func (c *Client) write() {
	defer c.workers.Done()
	for {
		var m wsutil.Message
		select {
		case <-c.done:
			return
		case m = <-c.pongs:
		case m = <-c.writes:
		}
		if err := wsutil.WriteClientMessage(c.conn, m.OpCode, m.Payload); err != nil {
			c.stop(err)
			return
		}
	}
}

// A 100 MiB document grows by a third in a base64 BiDi response.
const maxMessageSize = 136 << 20

func (c *Client) read(source io.Reader) {
	defer c.workers.Done()
	reader := wsutil.NewClientSideReader(source)
	reader.CheckUTF8 = true
	reader.MaxFrameSize = maxMessageSize
	reader.OnIntermediate = c.control
	for {
		header, err := reader.NextFrame()
		if err == nil {
			switch {
			case header.OpCode.IsControl():
				err = c.control(header, reader)
			case header.OpCode == ws.OpText:
				var data []byte
				data, err = io.ReadAll(io.LimitReader(reader, maxMessageSize+1))
				if err == nil && len(data) > maxMessageSize {
					err = wsutil.ErrFrameTooLarge
				}
				if err == nil {
					err = c.dispatch(data)
				}
			default:
				err = errors.New("unexpected BiDi frame")
			}
		}
		if err != nil {
			c.stop(err)
			return
		}
	}
}

func (c *Client) control(header ws.Header, reader io.Reader) error {
	payload, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	switch header.OpCode {
	case ws.OpClose:
		return io.EOF
	case ws.OpPing:
		select {
		case c.pongs <- wsutil.Message{OpCode: ws.OpPong, Payload: payload}:
		case <-c.done:
			return c.err
		default:
			return errors.New("BiDi ping queue full")
		}
	}
	return nil
}

func (c *Client) dispatch(data []byte) error {
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("BiDi message: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch m.Type {
	case "event":
		if m.Method == "" || len(m.Params) == 0 || m.Params[0] != '{' {
			break
		}
		for q := range c.queues {
			if len(q.methods) > 0 && !q.methods[m.Method] {
				continue
			}
			select {
			case q.events <- m.Event:
			default:
				q.finish(ErrOverflow)
			}
		}
		return nil
	case "success", "error":
		if m.Type == "success" && (m.ID == 0 || len(m.Result) == 0 || m.Result[0] != '{') {
			break
		}
		if m.Type == "error" && m.Code == "" {
			break
		}
		if m.ID == 0 {
			return &m.Error
		}
		if ch := c.pending[m.ID]; ch != nil {
			delete(c.pending, m.ID)
			ch <- m
		}
		return nil
	}
	return errors.New("invalid BiDi message")
}

// Call sends one command. A canceled caller can leave a late reply on the wire.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ch := make(chan message, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.next++
	id := c.next
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, id); c.mu.Unlock() }()
	if params == nil {
		params = struct{}{}
	}
	data, err := json.Marshal(struct {
		ID     uint64 `json:"id"`
		Method string `json:"method"`
		Params any    `json:"params"`
	}{id, method, params})
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return c.err
	case c.writes <- wsutil.Message{OpCode: ws.OpText, Payload: data}:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		select {
		case m := <-ch:
			return m.decode(result)
		default:
			return c.err
		}
	case m := <-ch:
		return m.decode(result)
	}
}

func (m message) decode(result any) error {
	if m.Type == "error" {
		return &m.Error
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(m.Result, result)
}

var ErrOverflow = errors.New("BiDi event queue full")

type Queue struct {
	Events  <-chan Event
	events  chan Event
	client  *Client
	methods map[string]bool
	err     error
}

// Listen filters local events. Subscribe separately to enable them on the server.
func (c *Client) Listen(size int, methods ...string) *Queue {
	events := make(chan Event, max(1, size))
	q := &Queue{Events: events, events: events, client: c, methods: make(map[string]bool)}
	for _, method := range methods {
		q.methods[method] = true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queues[q] = true
	if c.err != nil {
		q.finish(c.err)
	}
	return q
}

func (q *Queue) finish(err error) {
	if q.client.queues[q] {
		delete(q.client.queues, q)
		q.err = err
		close(q.events)
	}
}
func (q *Queue) Close()     { q.client.mu.Lock(); defer q.client.mu.Unlock(); q.finish(net.ErrClosed) }
func (q *Queue) Err() error { q.client.mu.Lock(); defer q.client.mu.Unlock(); return q.err }
