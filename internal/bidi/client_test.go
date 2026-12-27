package bidi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

type peer struct {
	t *testing.T
	net.Conn
}

func fake(t *testing.T) (*Client, peer, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	connections := make(chan net.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Origin"]; ok {
			http.Error(w, "Origin forbidden", http.StatusForbidden)
			return
		}
		conn, _, _, err := ws.UpgradeHTTP(r, w)
		if err != nil {
			t.Error(err)
			return
		}
		connections <- conn
	}))
	t.Cleanup(server.Close)
	c, err := Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/session")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	select {
	case conn := <-connections:
		t.Cleanup(func() { conn.Close() })
		conn.SetDeadline(time.Now().Add(10 * time.Second))
		return c, peer{t, conn}, ctx
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return nil, peer{}, nil
}

func (p peer) command(method string) message {
	p.t.Helper()
	data, err := wsutil.ReadClientText(p.Conn)
	if err != nil {
		p.t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		p.t.Fatal(err)
	}
	if m.ID == 0 || method != "" && method != m.Method || len(m.Params) == 0 || m.Params[0] != '{' {
		p.t.Fatalf("unexpected command %s", data)
	}
	return m
}
func (p peer) send(data string) {
	p.t.Helper()
	if err := wsutil.WriteServerText(p.Conn, []byte(data)); err != nil {
		p.t.Fatal(err)
	}
}
func (p peer) reply(id uint64, result string) {
	p.send(fmt.Sprintf(`{"type":"success","id":%d,"result":%s}`, id, result))
}
func (p peer) event(method, params string) {
	p.send(fmt.Sprintf(`{"type":"event","method":%q,"params":%s}`, method, params))
}

func TestConcurrent(t *testing.T) {
	c, p, ctx := fake(t)
	slow := c.Listen(1, Load)
	fast := c.Listen(4, Load)
	defer fast.Close()
	results := make(chan error, 2)
	for _, method := range []string{"first", "second"} {
		go func() {
			var out struct{ Name string }
			err := c.Call(ctx, method, nil, &out)
			if err == nil && out.Name != method {
				err = fmt.Errorf("wrong reply to %s", method)
			}
			results <- err
		}()
	}
	a, b := p.command(""), p.command("")
	if a.ID == b.ID {
		t.Fatal("duplicate command ID")
	}
	for range 3 {
		p.event(Load, `{"context":"tab"}`)
	}
	for _, m := range []message{b, a} {
		p.reply(m.ID, fmt.Sprintf(`{"name":%q}`, m.Method))
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if !errors.Is(slow.Err(), ErrOverflow) || len(fast.Events) != 3 {
		t.Fatal("event delivery")
	}
	if _, ok := <-slow.Events; !ok {
		t.Fatal("missing buffered event")
	}
	if _, ok := <-slow.Events; ok {
		t.Fatal("queue still open")
	}
}

func TestCanceled(t *testing.T) {
	c, p, ctx := fake(t)
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.End(child) }()
	m := p.command("session.end")
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p.reply(m.ID, "{}")
	go func() { result <- c.End(ctx) }()
	m = p.command("session.end")
	p.send(fmt.Sprintf(`{"type":"error","id":%d,"error":"no such frame","message":"gone"}`, m.ID))
	var failure *Error
	if err := <-result; !errors.As(err, &failure) || failure.Code != "no such frame" {
		t.Fatal(err)
	}
}

func TestDisconnect(t *testing.T) {
	for _, frame := range []string{"", "{", `{"type":"event","params":{}}`, `{"type":"success","id":1}`, `{"type":"error","id":1}`, `{"type":"unknown"}`, "binary"} {
		t.Run(frame, func(t *testing.T) {
			c, p, ctx := fake(t)
			q := c.Listen(1)
			results := make(chan error, 3)
			for range 3 {
				go func() { results <- c.End(ctx) }()
			}
			for range 3 {
				p.command("session.end")
			}
			switch frame {
			case "":
				p.Close()
			case "binary":
				if err := wsutil.WriteServerBinary(p.Conn, []byte("bad")); err != nil {
					t.Fatal(err)
				}
			default:
				p.send(frame)
			}
			for range 3 {
				if err := <-results; err == nil || errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("unexpected result: %v", err)
				}
			}
			if _, ok := <-q.Events; ok || q.Err() == nil {
				t.Fatal("queue not closed")
			}
			if err := c.End(ctx); err == nil {
				t.Fatal("command after disconnect")
			}
		})
	}
}

func TestClose(t *testing.T) {
	c, p, ctx := fake(t)
	result := make(chan error, 1)
	go func() { result <- c.End(ctx) }()
	p.command("session.end")
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
}

func TestLoopback(t *testing.T) {
	for _, address := range []string{"ws://example.org:80/session", "ws://0.0.0.0:88", "ws://localhost:99", "ws://127.0.0.1", "http://127.0.0.1:9999"} {
		if c, err := Dial(t.Context(), address); err == nil {
			c.Close()
			t.Fatal(address)
		}
	}
}
