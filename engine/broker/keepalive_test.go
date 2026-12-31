package broker

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestKeepaliveSlots checks that requests which outlive their page reach the
// server, and give back what they hold.
func TestKeepaliveSlots(t *testing.T) {
	var arrived atomic.Int32
	// The server holds the late requests until the round lets them go. With a
	// fixed time, the first can end before the last starts.
	var round atomic.Pointer[chan struct{}]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			return
		}
		io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/late" {
			select {
			case <-*round.Load():
			case <-r.Context().Done():
			}
		}
		if r.Context().Err() == nil {
			arrived.Add(1)
		}
		if r.URL.Path == "/hold" { // a body without an end
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, strings.Repeat("x", 4096))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	b, _ := newBroker(t, "content", Limits{})
	for _, path := range []string{"/hold", "/late"} {
		for range 6 { // more than allKeepalives in all
			arrived.Store(0)
			late := make(chan struct{})
			round.Store(&late)
			p := open(t, b, srv.URL)
			want(t, p, `for (let i = 0; i < 16; i++) fetch("`+path+`", {method: "POST", body: "x", keepalive: true}).catch(() => {}); 1`, "1")
			wait(t, "the requests to start", func() bool { return p.kept.Load() == maxKeepalives })
			if path == "/hold" {
				wait(t, "the requests to arrive", func() bool { return arrived.Load() == maxKeepalives })
			} else {
				time.AfterFunc(400*time.Millisecond, func() { close(late) })
			}
			p.Close()
			wait(t, "the slots of "+path, func() bool { return p.kept.Load() == 0 && len(b.keep) == 0 })
			if arrived.Load() != maxKeepalives {
				t.Fatalf("%s: %d requests arrived", path, arrived.Load())
			}
		}
	}
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no end of waiting for", what)
		}
	}
}
