package broker

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

// echo is a server that answers each message, and obeys some.
func echo(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); !strings.HasPrefix(o, "http://127.0.0.1:") {
		http.Error(w, "bad origin "+o, http.StatusForbidden)
		return
	}
	upgrade := ws.HTTPUpgrader{Protocol: func(p string) bool { return p == "b" }}
	conn, _, _, err := upgrade.Upgrade(r, w)
	if err != nil {
		return
	}
	defer conn.Close()
	for {
		data, op, err := wsutil.ReadClientData(conn)
		if err != nil {
			return
		}
		switch string(data) {
		case "bye":
			wsutil.WriteServerMessage(conn, ws.OpClose, ws.NewCloseFrameBody(4001, "later"))
		case "drop":
			return
		case "big":
			wsutil.WriteServerMessage(conn, ws.OpBinary, make([]byte, 5<<20))
		case "parts":
			ws.WriteFrame(conn, ws.NewFrame(ws.OpText, false, []byte("one ")))
			ws.WriteFrame(conn, ws.NewPingFrame([]byte("p")))
			ws.WriteFrame(conn, ws.NewFrame(ws.OpContinuation, true, []byte("two")))
		default:
			wsutil.WriteServerMessage(conn, op, data)
		}
	}
}

const socketHelpers = `globalThis.run = (url, ...send) => new Promise(done => {
	const got = [], s = new WebSocket(url, ["a", "b"])
	s.binaryType = "arraybuffer"
	s.onopen = () => { got.push("open " + s.protocol); for (const m of send) s.send(m) }
	s.onmessage = e => {
		got.push(typeof e.data === "string" ? e.data : "bytes " + new Uint8Array(e.data).join())
		if (got.length > send.length) s.close(1000, "done")
	}
	s.onerror = () => got.push("error")
	s.onclose = e => done(got.concat(["close " + e.code + " " + e.reason + " " + e.wasClean]).join("|"))
}); 0`

func TestWebSocket(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws":
			echo(w, r)
		case "/strict":
			w.Header().Set("Content-Security-Policy", "connect-src 'none'")
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			if r.Header.Get("Last-Event-ID") == "7" {
				io.WriteString(w, "event: end\ndata: again\n\n")
			} else {
				io.WriteString(w, "\ufeffretry: 1\r\n: comment\ndata: a\ndata:b\r\rid: 7\ndata: c\n\ndata: lost")
			}
		default:
			io.WriteString(w, "<!doctype html>")
		}
	}))
	defer s.Close()
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL)
	want(t, p, socketHelpers, "0")
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/ws"
	want(t, p, `run("/ws", "hi", new Uint8Array([1,2]), "parts")`, "open b|hi|bytes 1,2|one two|close 1000  true")
	want(t, p, `run("`+url+`", "bye")`, "open b|close 4001 later true")
	want(t, p, `run("/ws", "drop")`, "open b|error|close 1006  false")
	want(t, p, `run("/ws", "big")`, "open b|error|close 1006  false")
	want(t, p, `run("/nothing")`, "error|close 1006  false")
	want(t, p, `new Promise(done => {
		const got = [], e = new EventSource("/events")
		e.onopen = () => got.push("open")
		e.onmessage = m => got.push(m.data + "@" + m.lastEventId)
		e.onerror = () => got.push("error " + e.readyState)
		e.addEventListener("end", m => { got.push(m.data); e.close(); done(got.join("|")) })
	})`, "open|a\nb@|c@7|error 0|open|again")
	// The policy of the document holds for both.
	q := open(t, b, s.URL+"/strict")
	want(t, q, socketHelpers, "0")
	want(t, q, `run("/ws")`, "error|close 1006  false")
	want(t, q, `new Promise(done => { const e = new EventSource("/events"); e.onerror = () => { e.close(); done("error") } })`, "error")
}

// wire is a connection to a server that says what it likes.
type wire struct{ r *bytes.Reader }

func (w wire) Read(p []byte) (int, error)  { return w.r.Read(p) }
func (w wire) Write(p []byte) (int, error) { return len(p), nil }
func (w wire) Close() error                { return nil }

// FuzzServer checks that whatever a server sends gives records that are within
// bounds and end with one close.
func FuzzServer(f *testing.F) {
	f.Add([]byte("\x81\x02hi\x89\x00\x01\x01a\x8a\x00\x80\x01b\x88\x02\x03\xe8"))
	f.Add([]byte("\x82\x7f\xff\xff\xff\xff\xff\xff\xff\xff"))
	f.Add([]byte("\x88\x01x"))
	f.Fuzz(func(t *testing.T, data []byte) {
		conn := wire{bytes.NewReader(data)}
		m := &messages{s: &socket{conn: conn}, done: func() {}}
		m.r = &wsutil.Reader{Source: conn, State: ws.StateClientSide, CheckUTF8: true,
			MaxFrameSize: ipc.MaxSocketMessage, OnIntermediate: m.control}
		out, err := io.ReadAll(m)
		if err != nil {
			t.Fatal(err)
		}
		last := byte(0)
		for len(out) > 0 {
			if last == ipc.SocketClose || len(out) < ipc.SocketFrame {
				t.Fatal("bytes after the end")
			}
			last = out[0]
			size := int(binary.BigEndian.Uint32(out[3:]))
			if last < ipc.SocketText || last > ipc.SocketClose || size > ipc.MaxSocketMessage || len(out) < ipc.SocketFrame+size {
				t.Fatal("bad record", last, size)
			}
			out = out[ipc.SocketFrame+size:]
		}
		if last != ipc.SocketClose {
			t.Fatal("no close")
		}
	})
}

// FuzzSocketMessage checks what a process sends for a socket that it has not.
func FuzzSocketMessage(f *testing.F) {
	f.Add([]byte(`{"id":1,"kind":1}`), []byte("a"))
	f.Add([]byte(`{"id":1,"kind":3,"code":4000}`), []byte("why"))
	f.Fuzz(func(t *testing.T, params, body []byte) {
		if _, _, err := new(Page).sendSocket(params, bytes.NewReader(body)); err == nil {
			t.Error("sent without a socket")
		}
	})
}
