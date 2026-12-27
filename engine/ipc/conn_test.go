package ipc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type pipe struct {
	r, w *os.File
}

func newPipe(t testing.TB) pipe {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return pipe{r, w}
}

// pair connects two sides and serves both.
func pair(t testing.TB, parent, child Options) (*Conn, *Conn) {
	down, up := newPipe(t), newPipe(t)
	parent.Parent = true
	parent.OnFail = func(error) { up.r.Close(); down.w.Close() }
	child.OnFail = func(error) { down.r.Close(); up.w.Close() }
	p, c := New(up.r, down.w, parent), New(down.r, up.w, child)
	errs := make(chan error, 1)
	go func() {
		_, err := c.Handshake(Hello{Version: "1", Role: "child"})
		errs <- err
	}()
	if h, err := p.Handshake(Hello{Version: "1", Role: "parent"}); err != nil || h.Role != "child" {
		t.Fatal(h, err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Conn{p, c} {
		go x.Serve()
		t.Cleanup(func() { x.Close(nil) })
	}
	return p, c
}

// echo answers with the parameters and the body.
func echo(_ context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	if method == "fail" {
		return nil, nil, &Error{"bad", "no"}
	}
	b, err := io.ReadAll(body)
	return params, io.NopCloser(bytes.NewReader(b)), err
}

func within(t testing.TB, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(30 * time.Second):
		t.Fatal(what, "took too long")
	}
}

// idle waits until no exchange is left.
func (c *Conn) idle(t testing.TB) {
	t.Helper()
	for range 3000 {
		c.mu.Lock()
		n, m, s := len(c.live), c.theirs, len(c.slots)
		c.mu.Unlock()
		if n+m+s == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("exchanges are left")
}

func TestCalls(t *testing.T) {
	p, c := pair(t, Options{Handler: echo, Limit: true}, Options{Handler: echo, Pace: true})
	big := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // more than the window
	done := make(chan error)
	const n = 300 // more than MaxRequests
	for i := range 2 * n {
		from := []*Conn{p, c}[i%2]
		go func() {
			var got int
			body, err := from.Call(context.Background(), "echo", i, bytes.NewReader(big[:i*1700]), &got)
			if err != nil || got != i {
				done <- errors.Join(err, errors.New("wrong result"))
				return
			}
			b, err := io.ReadAll(body)
			if !bytes.Equal(b, big[:i*1700]) {
				err = errors.Join(err, errors.New("wrong body"))
			}
			done <- err
		}()
	}
	for range 2 * n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	var e *Error
	if _, err := p.Call(context.Background(), "fail", nil, nil, nil); !errors.As(err, &e) || e.Code != "bad" {
		t.Error(err)
	}
	if _, err := p.Call(context.Background(), "echo", strings.Repeat("x", MaxMessage), nil, nil); !errors.As(err, &e) || e.Code != CodeTooLarge {
		t.Error(err)
	}
	p.idle(t)
	c.idle(t)
}

// endless is a body that counts what was read of it.
type endless struct {
	read   atomic.Int64
	closed chan struct{}
}

func (e *endless) Read(p []byte) (int, error) { e.read.Add(int64(len(p))); return len(p), nil }
func (e *endless) Close() error               { close(e.closed); return nil }

func TestBackPressure(t *testing.T) {
	src := &endless{closed: make(chan struct{})}
	canceled := make(chan struct{})
	p, c := pair(t, Options{}, Options{Handler: func(ctx context.Context, _ string, _ json.RawMessage, _ io.Reader) (any, io.ReadCloser, error) {
		context.AfterFunc(ctx, func() { close(canceled) })
		return nil, src, nil
	}})
	body, err := p.Call(context.Background(), "x", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := src.read.Load(); n > window {
		t.Errorf("%d bytes read ahead", n)
	}
	if _, err := io.CopyN(io.Discard, body, 10*window); err != nil {
		t.Fatal(err)
	}
	if n := src.read.Load(); n > 11*window {
		t.Errorf("%d bytes read ahead", n)
	}
	body.Close()
	within(t, "reset", src.closed)
	within(t, "cancel", canceled)
	if _, err := body.Read(make([]byte, 1)); err == nil {
		t.Error("read after close")
	}
	p.idle(t)
	c.idle(t)
}

func TestCancelAndDeadline(t *testing.T) {
	ended := make(chan error, 2)
	p, c := pair(t, Options{}, Options{Handler: func(ctx context.Context, _ string, _ json.RawMessage, _ io.Reader) (any, io.ReadCloser, error) {
		<-ctx.Done()
		err := context.Cause(ctx)
		ended <- err
		if err == context.Canceled {
			return nil, io.NopCloser(strings.NewReader("late")), nil
		}
		return nil, nil, err
	}})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := p.Call(ctx, "x", nil, nil, nil); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if err := <-ended; err != context.Canceled {
		t.Error(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.Call(ctx, "x", nil, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	<-ended
	p.idle(t)
	c.idle(t)
}

func TestEnd(t *testing.T) {
	block := func(ctx context.Context, _ string, _ json.RawMessage, _ io.Reader) (any, io.ReadCloser, error) {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	p, c := pair(t, Options{Handler: block}, Options{Handler: block})
	errs := make(chan error)
	go func() { _, err := p.Call(context.Background(), "x", nil, nil, nil); errs <- err }()
	go func() { _, err := c.Call(context.Background(), "x", nil, nil, nil); errs <- err }()
	time.Sleep(20 * time.Millisecond)
	c.Close(nil)
	for range 2 {
		if err := <-errs; err == nil {
			t.Error("call survived the connection")
		}
	}
	within(t, "end", p.Done())
	if err := p.Err(); err != io.EOF {
		t.Error(err)
	}

	p, _ = pair(t, Options{Handler: func(context.Context, string, json.RawMessage, io.Reader) (any, io.ReadCloser, error) { panic("x") }}, Options{})
	_, c = pair(t, Options{Handler: func(context.Context, string, json.RawMessage, io.Reader) (any, io.ReadCloser, error) { panic("x") }}, Options{})
	if _, err := c.Call(context.Background(), "x", nil, nil, nil); err == nil {
		t.Error("panic was lost")
	}
	if p.Err() != nil {
		t.Error("panic of another connection")
	}
}

func TestStuck(t *testing.T) {
	down, up := newPipe(t), newPipe(t)
	p := New(up.r, down.w, Options{Parent: true, WriteTimeout: 50 * time.Millisecond, OnFail: func(error) { down.w.Close() }})
	var err error
	for range 1000 {
		if err = p.Emit("x", strings.Repeat("x", 10000)); err != nil {
			break
		}
	}
	if err != ErrStuck {
		t.Error(err)
	}
}

func TestVersions(t *testing.T) {
	for _, theirs := range []string{
		`{"protocol":3,"version":"1","role":"child","new":1}`,
		`{"protocol":2,"version":"2","role":"child"}`,
	} {
		p := New(bytes.NewReader(appendFrame(nil, kindHello, 0, []byte(theirs))), io.Discard, Options{Parent: true})
		_, err := p.Handshake(Hello{Version: "1", Role: "parent"})
		var v *VersionError
		if !errors.As(err, &v) || !strings.Contains(err.Error(), "child") {
			t.Error(err)
		}
	}
}

const greeting = `{"protocol":2,"version":"1","role":"x"}`

// feed gives a side raw frames of its peer and returns why it ended.
func feed(parent bool, frames []byte) error {
	in := append(appendFrame(nil, kindHello, 0, []byte(greeting)), frames...)
	c := New(bytes.NewReader(in), io.Discard, Options{Parent: parent, Limit: true,
		Handler: echo, Event: func(string, json.RawMessage) error { return nil }})
	if _, err := c.Handshake(Hello{Version: "1"}); err != nil {
		return err
	}
	go c.Call(context.Background(), "x", nil, strings.NewReader("body"), nil)
	return c.Serve()
}

func TestViolations(t *testing.T) {
	f := func(k kind, id uint32, p string) []byte { return appendFrame(nil, k, id, []byte(p)) }
	req := func(id uint32) []byte { return f(kindRequest, id, `{"method":"x","body":true}`) }
	join := func(b ...[]byte) []byte { return bytes.Join(b, nil) }
	credit := func(n uint32) string { return string(binary.BigEndian.AppendUint32(nil, n)) }
	var many []byte
	for i := range uint32(MaxRequests + 1) {
		many = append(many, req(2+2*i)...)
	}
	for name, in := range map[string][]byte{
		"second hello":     f(kindHello, 0, greeting),
		"unknown kind":     f(77, 0, ""),
		"huge length":      {byte(kindRequest), 0, 0, 0, 2, 0xff, 0xff, 0xff, 0xff},
		"empty request":    f(kindRequest, 2, ""),
		"bad JSON":         f(kindRequest, 2, "{"),
		"unknown field":    f(kindRequest, 2, `{"method":"x","origin":"y"}`),
		"trailing data":    f(kindRequest, 2, `{"method":"x"}{}`),
		"not UTF-8":        f(kindRequest, 2, "{\"method\":\"\xff\"}"),
		"depth":            f(kindEvent, 0, `{"method":"x","params":`+strings.Repeat("[", 40)+strings.Repeat("]", 40)+"}"),
		"negative timeout": f(kindRequest, 2, `{"method":"x","timeout_ms":-1}`),
		"our parity":       req(3),
		"id 0":             req(0),
		"same id":          join(req(2), req(2)),
		"smaller id":       join(req(6), req(4)),
		"too many":         many,
		"event id":         f(kindEvent, 2, `{"method":"x"}`),
		"unknown reply":    f(kindReply, 99, `{}`),
		"own reply":        join(req(2), f(kindReply, 2, `{}`)),
		"data, no body":    join(f(kindRequest, 2, `{"method":"x"}`), f(kindData, 2, "x")),
		"empty data":       join(req(2), f(kindData, 2, "")),
		"data after end":   join(req(2), f(kindEnd, 2, ""), f(kindData, 2, "x")),
		"unknown data":     f(kindData, 8, "x"),
		"cancel for us":    f(kindCancel, 1, ""),
		"cancel unknown":   f(kindCancel, 8, ""),
		"no credit":        f(kindCredit, 2, credit(0)),
		"huge credit":      join(req(2), f(kindCredit, 2, credit(1<<31))),
		"credit unknown":   f(kindCredit, 8, credit(1)),
	} {
		var v Violation
		if err := feed(true, in); !errors.As(err, &v) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A body that nobody reads must not exceed its window.
	c := New(bytes.NewReader(join(req(2), bytes.Repeat(f(kindData, 2, strings.Repeat("x", maxData)), 5))), io.Discard,
		Options{Parent: true, Handler: func(ctx context.Context, _ string, _ json.RawMessage, _ io.Reader) (any, io.ReadCloser, error) {
			<-ctx.Done()
			return nil, nil, nil
		}})
	if err := c.Serve(); err != Violation("more data than granted") {
		t.Error(err)
	}
}

func TestFlood(t *testing.T) {
	event := appendFrame(nil, kindEvent, 0, []byte(`{"method":"x"}`))
	cancel := appendFrame(appendFrame(nil, kindRequest, 2, []byte(`{"method":"x"}`)), kindCancel, 2, nil)
	for name, in := range map[string][]byte{
		"events":  bytes.Repeat(event, 300_000),
		"cancels": append(cancel, bytes.Repeat(cancel[len(cancel)-headerSize:], 300_000)...),
	} {
		c := New(bytes.NewReader(in), io.Discard, Options{Parent: true, Limit: true, Event: func(string, json.RawMessage) error { return nil }})
		c.limit.rate = 1 // whatever the speed of this machine
		if err := c.Serve(); err != ErrFlood {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// FuzzConn gives both sides the frames of a hostile peer.
func FuzzConn(f *testing.F) {
	req := appendFrame(nil, kindRequest, 2, []byte(`{"method":"x","body":true,"params":[1]}`))
	req = appendFrame(req, kindData, 2, []byte("body"))
	f.Add(true, append(req, appendFrame(appendFrame(nil, kindEnd, 2, nil), kindCredit, 2, []byte{0, 0, 0, 1})...))
	reply := appendFrame(nil, kindReply, 2, []byte(`{"body":true,"result":{}}`))
	reply = appendFrame(reply, kindData, 2, []byte("body"))
	f.Add(false, appendFrame(appendFrame(reply, kindReset, 2, nil), kindEnd, 2, []byte(`{"code":"a","message":"b"}`)))
	f.Add(true, appendFrame(nil, kindEvent, 0, []byte(`{"method":"x"}`)))
	f.Fuzz(func(t *testing.T, parent bool, in []byte) {
		if feed(parent, in) == nil {
			t.Error("no reason")
		}
	})
}
