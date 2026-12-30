package web

import (
	"context"
	"io"
	"testing"
	"time"
)

type socketHost struct {
	Host
	s Socket
}

func (h *socketHost) OpenSocket(context.Context, string, []string) (Socket, error) { return h.s, nil }

// echo answers a message before Send returns, as a fast server can.
type echo struct {
	answer chan string
	read   chan struct{}
}

func (e *echo) Protocol() string { return "" }
func (e *echo) Close() error     { return nil }
func (e *echo) Receive() (byte, int, []byte, error) {
	s, ok := <-e.answer
	if !ok {
		return 0, 0, nil, io.EOF
	}
	return SocketText, 0, []byte(s), nil
}
func (e *echo) Send(_ context.Context, _ byte, _ int, data []byte) error {
	e.answer <- string(data)
	<-e.read
	return nil
}

func TestSocketSentBeforeAnswer(t *testing.T) {
	e := &echo{make(chan string), make(chan struct{})}
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	p.w.host = &socketHost{p.w.host, e}
	p.eval(`var got = "", ws = new WebSocket("ws://a.test/"); ws.onopen = () => ws.send("x"); ws.onmessage = e => got = e.data + ws.bufferedAmount`)
	for end := time.Now().Add(30 * time.Second); p.eval(`got`) == "" && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	close(e.read)
	if got := p.eval(`got`); got != "x0" {
		t.Fatalf("message and unsent bytes: %q", got)
	}
}
