// Package ipc is the protocol between bobo, the broker and the content
// processes of bobo-engine. README.md in engine/broker describes it. It imports
// no part of the engine, since bobo uses it too.
package ipc

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime/debug"
	"sync"
	"time"
)

// Protocol is the version of the protocol. Both sides must have the same.
const Protocol = 2

// Hello is the first message of each side.
type Hello struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"` // of the program
	Role     string `json:"role"`
	// Detail depends on the role. A content process tells its sandbox here.
	Detail json.RawMessage `json:"detail,omitempty"`
}

// VersionError means that the peer is another version.
type VersionError struct{ Ours, Theirs Hello }

func (e *VersionError) Error() string {
	return fmt.Sprintf("%s is version %q with protocol %d, but %s is version %q with protocol %d",
		e.Theirs.Role, e.Theirs.Version, e.Theirs.Protocol, e.Ours.Role, e.Ours.Version, e.Ours.Protocol)
}

// Error is a failure that crosses the connection. The code is for programs.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// Codes that this package makes. Callers add their own.
const (
	CodeInternal = "internal"
	CodeCanceled = "canceled"
	CodeDeadline = "deadline"
	CodeMethod   = "no_method"
	CodeTooLarge = "too_large"
)

var (
	// ErrClosed means that the connection was closed on this side.
	ErrClosed = errors.New("connection closed")
	// ErrFlood means that the peer sent far more messages than an honest one.
	ErrFlood = errors.New("message flood")
	// ErrStuck means that the peer stopped reading.
	ErrStuck = errors.New("peer does not read")

	errAbandoned = errors.New("body closed")
)

// Handler answers a request on a goroutine of its own. ctx ends when the
// caller gives up, at the deadline or with the connection. A returned stream is
// sent as the body of the reply and closed. body is empty if there is none.
type Handler func(ctx context.Context, method string, params json.RawMessage, body io.Reader) (result any, stream io.ReadCloser, err error)

// Options configure a connection.
type Options struct {
	// Parent is true on one side. It decides whose request ids are odd.
	Parent  bool
	Handler Handler
	// Event gets events in order. It runs in the reading loop, so it slows a
	// peer that sends too many. An error ends the connection.
	Event func(method string, params json.RawMessage) error
	// Limit ends the connection with ErrFlood if the peer sends too many
	// messages. Pace makes this side stay far below that limit.
	Limit, Pace bool
	// WriteTimeout ends the connection if the peer does not read for so long.
	// Zero waits forever.
	WriteTimeout time.Duration
	// OnFail is called once, when the connection ends. It must unblock reads
	// and writes, for example by closing the pipes.
	OnFail func(error)
}

type requestMsg struct {
	Method  string          `json:"method"`
	Timeout int64           `json:"timeout_ms,omitempty"` // from the arrival
	Body    bool            `json:"body,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type replyMsg struct {
	Error  *Error          `json:"error,omitempty"`
	Body   bool            `json:"body,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

type eventMsg struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Conn is one side of a connection. Serve must run for anything to arrive.
type Conn struct {
	r   *bufio.Reader
	w   io.Writer
	opt Options

	wmu  sync.Mutex // held while writing a frame
	wbuf []byte
	pace meter

	slots chan struct{} // one for each exchange of ours

	mu     sync.Mutex
	last   [2]uint32 // the newest id, of ours and of the peer's
	live   map[uint32]*exchange
	theirs int
	err    error
	done   chan struct{}
	limit  meter
}

// exchange is a request with its reply and bodies. It lives until all of them
// have ended.
type exchange struct {
	id      uint32
	mine    bool
	replied bool
	reply   chan replyMsg // of our request
	gone    bool          // our caller gave up before the reply
	cancel  context.CancelCauseFunc
	in      *Body
	out     *outflow
}

type outflow struct {
	credit int
	reset  bool
	wake   *sync.Cond
}

// New makes a connection. Call Handshake next and then Serve.
func New(r io.Reader, w io.Writer, opt Options) *Conn {
	c := &Conn{r: bufio.NewReaderSize(r, 64<<10), w: w, opt: opt, slots: make(chan struct{}, MaxRequests),
		live: map[uint32]*exchange{}, done: make(chan struct{}),
		limit: meter{rate: 8000, burst: 80000}, pace: meter{rate: 4000, burst: 20000}}
	if opt.Parent {
		c.last = [2]uint32{math.MaxUint32, 0} // first ids 1 and 2
	} else {
		c.last = [2]uint32{0, math.MaxUint32}
	}
	return c
}

// Handshake exchanges the greetings. It fails with a *VersionError if the
// protocol or the program version differ.
func (c *Conn) Handshake(ours Hello) (Hello, error) {
	theirs, err := c.handshake(ours)
	if err != nil {
		c.Close(err)
	}
	return theirs, err
}

func (c *Conn) handshake(ours Hello) (Hello, error) {
	ours.Protocol = Protocol
	b, err := json.Marshal(ours)
	if err != nil {
		return Hello{}, err
	}
	if err := c.write(kindHello, 0, b); err != nil {
		return Hello{}, err
	}
	f, err := readFrame(c.r)
	if err != nil {
		return Hello{}, err
	}
	var theirs Hello
	if f.kind != kindHello || f.id != 0 {
		return Hello{}, Violation("no greeting")
	}
	// Another version may have other fields, so look at the number first.
	var version struct {
		Protocol int    `json:"protocol"`
		Version  string `json:"version"`
		Role     string `json:"role"`
	}
	if err := json.Unmarshal(f.payload, &version); err != nil {
		return Hello{}, Violation("bad greeting")
	}
	if version.Protocol != Protocol || version.Version != ours.Version {
		return Hello{}, &VersionError{ours, Hello{Protocol: version.Protocol, Version: version.Version, Role: version.Role}}
	}
	return theirs, Decode(f.payload, &theirs)
}

// Close ends the connection. All calls fail with err, or ErrClosed if nil.
func (c *Conn) Close(err error) {
	if err == nil {
		err = ErrClosed
	}
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	close(c.done)
	for _, x := range c.live {
		if x.cancel != nil {
			x.cancel(err)
		}
		if x.in != nil {
			x.in.wake.Broadcast()
		}
		if x.out != nil {
			x.out.wake.Broadcast()
		}
	}
	c.mu.Unlock()
	if c.opt.OnFail != nil {
		c.opt.OnFail(err)
	}
}

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err tells why the connection ended.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Serve reads until the connection ends and returns the reason. That is io.EOF
// if the peer closed it between two messages.
func (c *Conn) Serve() error {
	for {
		f, err := readFrame(c.r)
		if err == nil {
			err = c.receive(f)
		}
		if err != nil {
			c.Close(err)
			return c.Err()
		}
	}
}

// Call sends a request and waits for the reply, whose result it stores in
// result unless that is nil. The deadline of ctx goes along. The returned body
// is nil if the reply has none. Otherwise the caller must read it to its end or
// close it. Call reads body on another goroutine, maybe after it has returned.
func (c *Conn) Call(ctx context.Context, method string, params any, body io.Reader, result any) (*Body, error) {
	m := requestMsg{Method: method, Body: body != nil}
	if at, ok := ctx.Deadline(); ok {
		m.Timeout = max(time.Until(at).Milliseconds(), 1)
	}
	var err error
	if m.Params, err = marshal(params); err != nil {
		return nil, err
	}
	b, err := marshal(m)
	if err != nil {
		return nil, err
	}
	select {
	case c.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.Err()
	}
	if err := c.wait(ctx, len(b)); err != nil {
		<-c.slots
		return nil, err
	}
	x := &exchange{mine: true, reply: make(chan replyMsg, 1)}
	if body != nil {
		x.out = c.outflow()
	}
	if err := c.start(x, b); err != nil {
		return nil, err
	}
	if body != nil {
		go c.pump(x, body)
	}
	select {
	case r := <-x.reply:
		if r.Error != nil {
			if r.Error.Code == CodeDeadline && m.Timeout > 0 {
				return nil, context.DeadlineExceeded
			}
			return nil, r.Error
		}
		if result != nil {
			if err := Decode(r.Result, result); err != nil {
				c.Close(err)
				return nil, err
			}
		}
		return x.in, nil // set before the reply was
	case <-ctx.Done():
		c.mu.Lock()
		x.gone = true
		in := x.in
		c.mu.Unlock()
		if in != nil {
			in.Close()
		}
		c.write(kindCancel, x.id, nil)
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.Err()
	}
}

// start numbers a request and sends it, so that ids arrive in order.
func (c *Conn) start(x *exchange, b []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.mu.Lock()
	if c.err == nil && c.last[0] >= math.MaxUint32-3 && c.last[0] != math.MaxUint32 {
		c.mu.Unlock()
		c.Close(errors.New("request ids used up"))
		c.mu.Lock()
	}
	if c.err != nil {
		defer c.mu.Unlock()
		return c.err
	}
	c.last[0] += 2
	x.id = c.last[0]
	c.live[x.id] = x
	c.mu.Unlock()
	return c.writeLocked(kindRequest, x.id, b)
}

// Emit sends an event.
func (c *Conn) Emit(method string, params any) error {
	p, err := marshal(params)
	if err != nil {
		return err
	}
	b, err := marshal(eventMsg{method, p})
	if err != nil {
		return err
	}
	if err := c.wait(context.Background(), len(b)); err != nil {
		return err
	}
	return c.write(kindEvent, 0, b)
}

func marshal(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err == nil && len(b) > MaxMessage {
		err = &Error{CodeTooLarge, "message too large"}
	}
	return b, err
}

// wait delays a message as Options.Pace asks for.
func (c *Conn) wait(ctx context.Context, size int) error {
	if !c.opt.Pace {
		return nil
	}
	c.mu.Lock()
	d := c.pace.take(size)
	c.mu.Unlock()
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return c.Err()
	}
}

func (c *Conn) write(k kind, id uint32, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.writeLocked(k, id, payload)
}

func (c *Conn) writeLocked(k kind, id uint32, payload []byte) error {
	if err := c.Err(); err != nil {
		return err
	}
	c.wbuf = appendFrame(c.wbuf[:0], k, id, payload)
	if c.opt.WriteTimeout > 0 {
		defer time.AfterFunc(c.opt.WriteTimeout, func() { c.Close(ErrStuck) }).Stop()
	}
	if _, err := c.w.Write(c.wbuf); err != nil {
		c.Close(err)
		return c.Err()
	}
	return nil
}

// side is 0 for our ids and 1 for those of the peer.
func (c *Conn) side(id uint32) int {
	if (id%2 == 1) == c.opt.Parent {
		return 0
	}
	return 1
}

// find returns the exchange of a frame, or nil if it has ended. That is normal
// for frames that crossed its end.
func (c *Conn) find(f frame) (*exchange, error) {
	if x := c.live[f.id]; x != nil {
		return x, nil
	}
	last := c.last[c.side(f.id)]
	if f.id == 0 || last == math.MaxUint32 || f.id > last {
		return nil, Violationf("frame of kind %d for unknown id %d", f.kind, f.id)
	}
	return nil, c.count(0)
}

// count charges the peer for a message.
func (c *Conn) count(size int) error {
	if c.opt.Limit && c.limit.take(size) > 0 {
		return ErrFlood
	}
	return nil
}

func (c *Conn) receive(f frame) error {
	switch f.kind {
	case kindRequest:
		return c.receiveRequest(f)
	case kindReply:
		return c.receiveReply(f)
	case kindEvent:
		return c.receiveEvent(f)
	case kindHello:
		return Violation("second greeting")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	x, err := c.find(f)
	if err != nil {
		return err
	}
	switch f.kind {
	case kindCancel:
		if c.side(f.id) == 0 {
			return Violation("cancel of a request by its receiver")
		}
		if x != nil && !x.replied {
			x.cancel(context.Canceled)
		}
		return c.count(0)
	case kindData, kindEnd:
		// Nothing of a body can come after its end.
		if x == nil || x.in == nil || x.in.ended {
			return Violation("data without a body")
		}
		if f.kind == kindData {
			return x.in.receive(f.payload)
		}
		return x.in.end(f.payload)
	case kindCredit:
		n := binary.BigEndian.Uint32(f.payload)
		if n == 0 || n > window {
			return Violationf("credit of %d bytes", n)
		}
		if x == nil || x.out == nil {
			return c.count(0) // the body has ended, or there never was one
		}
		if x.out.credit+int(n) > window {
			return Violation("too much credit")
		}
		x.out.credit += int(n)
		x.out.wake.Broadcast()
	case kindReset:
		if x != nil && x.out != nil && !x.out.reset {
			x.out.reset = true
			x.out.wake.Broadcast()
			if x.cancel != nil {
				x.cancel(errAbandoned)
			}
			return nil
		}
		return c.count(0)
	}
	return nil
}

func (c *Conn) receiveEvent(f frame) error {
	var m eventMsg
	if f.id != 0 {
		return Violation("event with an id")
	}
	c.mu.Lock()
	err := c.count(len(f.payload))
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err := Decode(f.payload, &m); err != nil {
		return err
	}
	if c.opt.Event == nil {
		return Violationf("unexpected event %.40q", m.Method)
	}
	return c.opt.Event(m.Method, m.Params)
}

func (c *Conn) receiveRequest(f frame) error {
	var m requestMsg
	if err := Decode(f.payload, &m); err != nil {
		return err
	}
	if m.Timeout < 0 || m.Timeout > math.MaxInt64/int64(time.Millisecond) {
		return Violation("bad timeout")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.count(len(f.payload)); err != nil {
		return err
	}
	if last := c.last[1]; f.id == 0 || c.side(f.id) != 1 || last != math.MaxUint32 && f.id <= last {
		return Violationf("bad request id %d", f.id)
	}
	if c.theirs == MaxRequests {
		return Violation("too many requests")
	}
	if c.err != nil {
		return c.err
	}
	c.last[1] = f.id
	c.theirs++
	ctx, cancel := context.WithCancelCause(context.Background())
	x := &exchange{id: f.id, cancel: cancel}
	c.live[f.id] = x
	if m.Body {
		x.in = c.newBody(x)
	}
	go c.answer(ctx, x, m)
	return nil
}

func (c *Conn) answer(ctx context.Context, x *exchange, m requestMsg) {
	defer x.cancel(nil)
	defer func() {
		// One page must not take the others along.
		if p := recover(); p != nil {
			c.Close(fmt.Errorf("panic in %.40q: %v\n%s", m.Method, p, debug.Stack()))
		}
	}()
	if m.Timeout > 0 {
		t := time.AfterFunc(time.Duration(m.Timeout)*time.Millisecond, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if !x.replied {
				x.cancel(context.DeadlineExceeded)
			}
		})
		defer t.Stop()
	}
	var body io.Reader = eof{}
	if x.in != nil {
		body = x.in
	}
	var (
		result any
		stream io.ReadCloser
		err    error = &Error{CodeMethod, "unknown method"}
	)
	if c.opt.Handler != nil {
		result, stream, err = c.opt.Handler(ctx, m.Method, m.Params, body)
	}
	if x.in != nil {
		x.in.Close()
	}
	var v Violation
	if errors.As(err, &v) {
		c.Close(v)
	}
	r := replyMsg{Body: stream != nil && err == nil}
	if err == nil {
		r.Result, err = marshal(result)
	}
	b, merr := marshal(r)
	if err = errors.Join(err, merr); err != nil {
		r.Body = false
		b, _ = json.Marshal(replyMsg{Error: asError(ctx, err)})
	}
	c.mu.Lock()
	x.replied = true
	if r.Body {
		x.out = c.outflow()
	}
	c.settleLocked(x) // before the peer can see the reply, see pump
	c.mu.Unlock()
	c.write(kindReply, x.id, b)
	if r.Body {
		c.pump(x, stream)
	}
	if stream != nil {
		stream.Close()
	}
}

func asError(ctx context.Context, err error) *Error {
	var e *Error
	switch cause := context.Cause(ctx); {
	case errors.As(err, &e):
		return &Error{fmt.Sprintf("%.40s", e.Code), fmt.Sprintf("%.1000s", e.Message)}
	case errors.Is(cause, context.DeadlineExceeded):
		return &Error{CodeDeadline, "deadline exceeded"}
	case cause != nil:
		return &Error{CodeCanceled, "canceled"}
	}
	return &Error{CodeInternal, fmt.Sprintf("%.1000s", err.Error())}
}

func (c *Conn) receiveReply(f frame) error {
	var m replyMsg
	if err := Decode(f.payload, &m); err != nil {
		return err
	}
	c.mu.Lock()
	x := c.live[f.id]
	if x == nil || !x.mine || x.replied {
		c.mu.Unlock()
		return Violationf("reply to unknown request %d", f.id)
	}
	if m.Error != nil && m.Body {
		c.mu.Unlock()
		return Violation("error with a body")
	}
	x.replied = true
	if m.Body {
		x.in = c.newBody(x)
	}
	gone := x.gone
	x.reply <- m
	c.settleLocked(x)
	c.mu.Unlock()
	if gone && m.Body {
		// Writing here could block the reading loop.
		go x.in.Close()
	}
	return nil
}

// settleLocked forgets an exchange if all of it has ended.
func (c *Conn) settleLocked(x *exchange) {
	if !x.replied || x.out != nil || x.in != nil && !x.in.ended || c.live[x.id] != x {
		return
	}
	delete(c.live, x.id)
	if x.mine {
		<-c.slots
	} else {
		c.theirs--
	}
}

func (c *Conn) outflow() *outflow { return &outflow{credit: window, wake: sync.NewCond(&c.mu)} }

// pump sends a body as far as the peer gives credit.
func (c *Conn) pump(x *exchange, body io.Reader) {
	buf := make([]byte, maxData)
	var end []byte
	for {
		c.mu.Lock()
		for x.out.credit == 0 && !x.out.reset && c.err == nil {
			x.out.wake.Wait()
		}
		n, stop := min(x.out.credit, len(buf)), x.out.reset || c.err != nil
		c.mu.Unlock()
		if stop {
			break
		}
		n, err := body.Read(buf[:n])
		if n > 0 {
			c.mu.Lock()
			x.out.credit -= n
			c.mu.Unlock()
			if c.write(kindData, x.id, buf[:n]) != nil {
				break
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			end, _ = json.Marshal(asError(context.Background(), err))
			break
		}
	}
	// The side that asked must count the exchange for at least as long as the
	// other one, or it could seem to have too many.
	if x.mine {
		c.write(kindEnd, x.id, end)
	}
	c.mu.Lock()
	x.out = nil
	c.settleLocked(x)
	c.mu.Unlock()
	if !x.mine {
		c.write(kindEnd, x.id, end)
	}
}

type eof struct{}

func (eof) Read([]byte) (int, error) { return 0, io.EOF }

// Body is a body that arrives. At most 128 KiB of it wait for the reader.
type Body struct {
	c       *Conn
	x       *exchange
	wake    *sync.Cond
	buf     []byte
	granted int // what the peer may still send
	used    int // read, but not yet granted again
	ended   bool
	closed  bool
	err     error
}

func (c *Conn) newBody(x *exchange) *Body {
	return &Body{c: c, x: x, wake: sync.NewCond(&c.mu), granted: window}
}

func (b *Body) receive(p []byte) error {
	if len(p) > b.granted {
		return Violation("more data than granted")
	}
	b.granted -= len(p)
	if !b.closed {
		b.buf = append(b.buf, p...)
		b.wake.Broadcast()
	}
	return nil
}

func (b *Body) end(p []byte) error {
	b.err = io.EOF
	if len(p) > 0 {
		e := new(Error)
		if err := Decode(p, e); err != nil {
			return err
		}
		b.err = e
	}
	b.ended = true
	b.wake.Broadcast()
	b.c.settleLocked(b.x)
	return nil
}

// Read implements io.Reader.
func (b *Body) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c := b.c
	c.mu.Lock()
	for len(b.buf) == 0 && !b.ended && !b.closed && c.err == nil {
		b.wake.Wait()
	}
	if b.closed || len(b.buf) == 0 {
		defer c.mu.Unlock()
		switch {
		case b.closed:
			return 0, errAbandoned
		case b.ended:
			return 0, b.err
		}
		return 0, c.err
	}
	n := copy(p, b.buf)
	if b.buf = b.buf[n:]; len(b.buf) == 0 {
		b.buf = nil
	}
	grant := 0
	if b.used += n; b.used >= window/2 && !b.ended {
		grant, b.used = b.used, 0
		b.granted += grant
	}
	c.mu.Unlock()
	if grant > 0 {
		c.write(kindCredit, b.x.id, binary.BigEndian.AppendUint32(nil, uint32(grant)))
	}
	return n, nil
}

// Close gives the rest of the body up. It also ends a Read that waits.
// Complete tells that all of the body has arrived, so that it keeps nothing
// open at the peer.
func (b *Body) Complete() bool {
	b.c.mu.Lock()
	defer b.c.mu.Unlock()
	return b.ended && b.err == io.EOF
}

func (b *Body) Close() error {
	b.c.mu.Lock()
	again := b.closed
	b.closed, b.buf = true, nil
	tell := !again && !b.ended && b.c.err == nil
	b.wake.Broadcast()
	b.c.mu.Unlock()
	if tell {
		b.c.write(kindReset, b.x.id, nil)
	}
	return nil
}

// meter is a token bucket. A message costs one token and one more for each KiB.
type meter struct {
	rate, burst float64
	level       float64 // tokens used
	at          time.Time
}

// take uses tokens and returns how long to wait until the level is allowed.
func (m *meter) take(size int) time.Duration {
	now := time.Now()
	if !m.at.IsZero() {
		m.level = max(m.level-now.Sub(m.at).Seconds()*m.rate, 0)
	}
	m.at = now
	m.level += 1 + float64(size)/1024
	return time.Duration(max(m.level-m.burst, 0) / m.rate * float64(time.Second))
}
