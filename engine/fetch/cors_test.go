package fetch

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestCORS(t *testing.T) {
	const origin = "https://app.test"
	var preflight, actual atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if r.URL.Path != "/missing" && r.Header.Get("Origin") != origin {
			t.Error("origin")
		}
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		if r.URL.Path == "/star" {
			h.Set("Access-Control-Allow-Origin", "*")
		}
		if r.Method == "OPTIONS" {
			preflight.Add(1)
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Error("preflight credentials")
			}
			if r.Header.Get("Access-Control-Request-Method") != "PUT" || r.Header.Get("Access-Control-Request-Headers") != "authorization,x-test" {
				t.Error("preflight request")
			}
			h.Set("Access-Control-Allow-Methods", "PUT")
			h.Set("Access-Control-Allow-Headers", "Authorization, X-Test")
			if r.URL.Path == "/deny" {
				h.Set("Access-Control-Allow-Headers", "*")
			}
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(204)
			return
		}
		actual.Add(1)
		h.Set("Access-Control-Expose-Headers", "X-Public, Set-Cookie")
		h.Set("X-Public", "ok")
		h.Set("X-Secret", "no")
		h.Set("Set-Cookie", "session=1; Secure; SameSite=None")
		if r.URL.Path == "/missing" {
			h.Del("Access-Control-Allow-Origin")
		}
		io.WriteString(w, "ok")
	})
	c := New(Config{LocalAccess: []string{origin}})
	r := Request{URL: parse(t, s.URL), Origin: origin, Method: "PUT", Credentials: Include, Header: http.Header{"X-Test": {"yes"}, "Authorization": {"test"}}}
	for range 2 {
		res, body := read(t, c, r)
		if body != "ok" || res.Type != CORSResponse || res.Header.Get("X-Public") != "ok" || res.Header.Get("X-Secret") != "" || res.Header.Get("Set-Cookie") != "" {
			t.Fatal("exposure")
		}
	}
	if preflight.Load() != 1 || actual.Load() != 2 {
		t.Fatal("preflight cache")
	}
	r.TopLevelSite = "https://other.test"
	read(t, c, r)
	if preflight.Load() != 2 {
		t.Fatal("partition")
	}
	r.URL = parse(t, s.URL+"/deny")
	reject(t, c, r, ErrCORS)
	r.Credentials = Omit
	reject(t, c, r, ErrCORS)
	r.Header = nil
	r.Method = "GET"
	r.URL = parse(t, s.URL+"/star")
	read(t, c, r)
	r.Credentials = Include
	reject(t, c, r, ErrCORS)
	r.URL = parse(t, s.URL+"/missing")
	reject(t, c, r, ErrCORS)
	r.Mode = SameOrigin
	reject(t, c, r, ErrBlocked)
	r.Mode = NoCORS
	res, body := read(t, c, r)
	if res.Type != Opaque || res.Status != 0 || res.URL != nil || len(res.Header) != 0 || body != "" {
		t.Fatal("opaque")
	}
	r.Integrity = "sha256-AAAA"
	reject(t, c, r, ErrIntegrity)
}
