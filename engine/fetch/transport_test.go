package fetch

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestPinnedProxy(t *testing.T) {
	proxy := server(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.RequestURI, "http://") || !netip.MustParseAddr(r.URL.Hostname()).IsLoopback() || r.URL.RequestURI() != "/path?q=1" {
			t.Error("proxy request")
		}
		io.WriteString(w, "ok")
	})
	p, _ := url.Parse(proxy.URL)
	var target, via bool
	c := New(Config{Policy: func(_ context.Context, conn Connection) error {
		if !conn.IP.IsLoopback() {
			t.Error("expected loopback")
		}
		if conn.Proxy {
			via = true
		} else {
			target = true
		}
		return nil
	}})
	req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://localhost:8080/path?q=1", nil)
	tr, err := c.pinnedTransport(req, "", p)
	if err != nil {
		t.Fatal(err)
	}
	if req.Host != "localhost:8080" || !target || !via {
		t.Fatal("policy")
	}
	res, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

func TestRedirectPolicy(t *testing.T) {
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/next", http.StatusFound)
			return
		}
		t.Error("blocked target contacted")
	})
	calls := 0
	c := New(Config{Policy: func(_ context.Context, conn Connection) error {
		calls++
		if calls > 1 {
			return ErrBlocked
		}
		return nil
	}})
	reject(t, c, Request{URL: parse(t, s.URL)}, ErrBlocked)
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestLocal(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "169.254.1.2", "::1", "fc00::1", "fe80::1"} {
		if !local("example.com", netip.MustParseAddr(ip)) {
			t.Fatal(ip)
		}
	}
	for _, host := range []string{"localhost", "a.localhost", "host.local"} {
		if !local(host, netip.MustParseAddr("192.0.2.1")) {
			t.Fatal(host)
		}
	}
}
