package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/url"
)

func server(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func read(t *testing.T, c *Client, r Request) (*Response, string) {
	t.Helper()
	res, err := c.Do(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

func reject(t *testing.T, c *Client, r Request, want error) {
	t.Helper()
	res, err := c.Do(t.Context(), r)
	if res != nil {
		res.Body.Close()
	}
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

type blobs struct{}

func (blobs) OpenBlob(_ context.Context, _ *url.URL, _ string) (io.ReadCloser, string, error) {
	return io.NopCloser(strings.NewReader("blob")), "text/plain", nil
}

func TestSchemes(t *testing.T) {
	c := New(Config{Blobs: blobs{}, MaxBody: 32})
	for _, test := range []struct{ raw, want, mime string }{
		{"about:blank", "", "text/html"},
		{"data:,a+b%20c%xx#fragment", "a+b c%xx", "text/plain"},
		{"data:;charset=utf-8;BASE64,SGV%20sbG8", "Hello", "text/plain"},
		{"data:bad,hi", "hi", "text/plain"},
		{"data:text/html,%3Cb%3E", "<b>", "text/html"},
		{"blob:https://example.org/id", "blob", "text/plain"},
	} {
		res, body := read(t, c, Request{URL: parse(t, test.raw), Origin: "https://example.org"})
		if body != test.want || res.MIME != test.mime {
			t.Fatalf("%s: %q %s", test.raw, body, res.MIME)
		}
	}
	reject(t, c, Request{URL: parse(t, "data:;base64,???")}, ErrRequest)
	reject(t, c, Request{URL: parse(t, "data:,"+strings.Repeat("a", 33))}, ErrTooLarge)
	reject(t, c, Request{URL: parse(t, "blob:https://other.org/id"), Origin: "https://example.org"}, ErrBlocked)
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	r := Request{URL: parse(t, "file:///"+strings.TrimLeft(filepath.ToSlash(path), "/"))}
	reject(t, c, r, ErrBlocked)
	r.AllowFile = true
	if _, body := read(t, c, r); body != "file" {
		t.Fatal(body)
	}
	r.Origin = "https://example.org"
	reject(t, c, r, ErrBlocked)
}

func TestRedirects(t *testing.T) {
	other := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credential leak")
		}
		io.WriteString(w, r.Method)
	})
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/loop":
			w.Header().Set("Location", "/loop")
			w.WriteHeader(302)
		case "/other":
			w.Header().Set("Location", other.URL)
			w.WriteHeader(302)
		case "/rewrite":
			w.Header().Set("Location", "/end")
			w.WriteHeader(301)
		case "/see":
			w.Header().Set("Location", "/end#next")
			w.WriteHeader(303)
		case "/replay":
			w.Header().Set("Location", "/end")
			w.WriteHeader(307)
		case "/end":
			if r.Method == "GET" && r.Header.Get("Content-Type") != "" {
				t.Error("body header retained")
			}
			io.WriteString(w, r.Method)
			io.Copy(w, r.Body)
		}
	})
	c := New(Config{})
	r := Request{URL: parse(t, s.URL+"/rewrite#original"), Method: "POST", Header: http.Header{"Content-Type": {"text/plain"}}, Body: strings.NewReader("payload")}
	res, body := read(t, c, r)
	if body != "GET" || !res.Redirected || res.URL.Hash() != "#original" {
		t.Fatal(body, res.URL)
	}
	r.URL = parse(t, s.URL+"/see")
	r.Method = "PUT"
	res, body = read(t, c, r)
	if body != "GET" || res.URL.Hash() != "#next" {
		t.Fatal(body)
	}
	r.URL = parse(t, s.URL+"/replay")
	reject(t, c, r, ErrRedirect)
	r.Body = strings.NewReader("payload")
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("payload")), nil }
	if _, body := read(t, c, r); body != "PUTpayload" {
		t.Fatal(body)
	}
	r = Request{URL: parse(t, s.URL+"/other"), Header: http.Header{"Authorization": {"Basic example"}}}
	if _, body := read(t, c, r); body != "GET" {
		t.Fatal(body)
	}
	r.Redirect = Manual
	res, body = read(t, c, r)
	if res.Type != OpaqueRedirect || body != "" || res.Status != 0 || res.URL.Href() != s.URL+"/other" {
		t.Fatal("manual")
	}
	r.Redirect = RedirectError
	reject(t, c, r, ErrRedirect)
	calls.Store(0)
	reject(t, c, Request{URL: parse(t, s.URL+"/loop")}, ErrRedirect)
	if calls.Load() != 21 {
		t.Fatal(calls.Load())
	}
}

func TestRedirectModesForNoCORS(t *testing.T) {
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		io.WriteString(w, "end")
	})
	c := New(Config{LocalAccess: []string{s.URL}})
	start := s.URL + "/start"
	res, body := read(t, c, Request{URL: parse(t, start), Origin: s.URL, Mode: NoCORS, Redirect: Manual})
	if res.Type != OpaqueRedirect || res.Status != 0 || res.URL.Href() != start || body != "" {
		t.Fatalf("same-origin no-cors manual response = %#v, %q", res, body)
	}
	reject(t, c, Request{URL: parse(t, "http://other.example.test/start"), Origin: s.URL, Mode: NoCORS, Redirect: Manual}, ErrRequest)
}

func TestRejectsNullInResponseHeader(t *testing.T) {
	s := server(t, func(w http.ResponseWriter, _ *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(buf, "HTTP/1.1 200 OK\r\nX-Invalid: x\x00x\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		_ = buf.Flush()
	})
	reject(t, New(Config{LocalAccess: []string{s.URL}}), Request{URL: parse(t, s.URL)}, ErrNetwork)
}

func TestRedirectReferrerPolicyCannotIncreaseDisclosure(t *testing.T) {
	var got []string
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			w.Header().Set("Location", "/end")
			w.Header().Set("Referrer-Policy", "unsafe-url")
			w.WriteHeader(http.StatusFound)
			return
		}
		got = append(got, r.Header.Get("Referer"))
	})
	c := New(Config{LocalAccess: []string{s.URL}})
	want := make([]string, 0, 2)
	for _, test := range []struct {
		policy ReferrerPolicy
		want   string
	}{
		{"no-referrer", ""},
		{"origin", strings.TrimSuffix(s.URL, "/") + "/"},
	} {
		_, _ = read(t, c, Request{URL: parse(t, s.URL+"/start"), Origin: s.URL,
			Referrer: parse(t, s.URL+"/source?q=private"), ReferrerPolicy: test.policy})
		want = append(want, test.want)
	}
	if len(got) != len(want) {
		t.Fatalf("redirect referrers: %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("redirect referrer %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMixedAndReferrer(t *testing.T) {
	target := parse(t, "http://example.org/path")
	for _, d := range []Destination{"image", "audio", "video", "script", "style"} {
		r := Request{URL: parse(t, target.Href()), Destination: d, SecureContext: true}
		err := mixed(&r)
		if d == "script" || d == "style" {
			if err != ErrBlocked {
				t.Fatal(d)
			}
		} else if err != nil || r.URL.Protocol() != "https:" {
			t.Fatal(d)
		}
	}
	r := Request{URL: parse(t, "http://192.168.0.1/"), Destination: "image", SecureContext: true}
	if mixed(&r) != ErrBlocked {
		t.Fatal("literal IP")
	}
	r.UpgradeInsecure = true
	if mixed(&r) != nil || r.URL.Protocol() != "https:" {
		t.Fatal("upgrade")
	}
	r = Request{URL: target, Referrer: parse(t, "https://user:pass@source.org/path?q#secret")}
	if r.referer() != "" {
		t.Fatal("downgrade")
	}
	r.ReferrerPolicy = "unsafe-url"
	if r.referer() != "https://source.org/path?q" {
		t.Fatal("referrer")
	}
	r.URL = parse(t, "https://target.org/")
	r.ReferrerPolicy = ""
	if r.referer() != "https://source.org/" {
		t.Fatal("origin")
	}
	r.ReferrerPolicy = "same-origin"
	if r.referer() != "" {
		t.Fatal("cross origin")
	}
}

func TestHeadersAndPolicy(t *testing.T) {
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "test-agent" || r.Header.Get("X-Default") != "ok" {
			t.Error("defaults")
		}
		w.Header().Set("Set-Cookie", "a=1; Path=/")
		io.WriteString(w, r.Header.Get("Cookie"))
	})
	r := Request{URL: parse(t, s.URL), Origin: "https://app.example.org", Mode: Navigate, Destination: "document"}
	reject(t, New(Config{}), r, ErrBlocked)
	cfg := Config{LocalAccess: []string{"https://*.example.org"}, UserAgent: "test-agent", Headers: http.Header{"X-Default": {"ok"}}}
	var checks atomic.Int32
	cfg.Policy = func(_ context.Context, conn Connection) error {
		if !conn.IP.IsLoopback() || conn.Origin != r.Origin {
			t.Error("policy input")
		}
		if checks.Add(1) > 1 {
			return ErrBlocked
		}
		return nil
	}
	c := New(cfg)
	res, _ := read(t, c, r)
	if res.Header.Get("Set-Cookie") != "" {
		t.Fatal("cookie exposed")
	}
	reject(t, c, r, ErrBlocked)
	for _, name := range []string{"Cookie", "Host", "Referer", "origin", "Sec-Test", "Proxy-Authorization", "Set-Cookie", "Transfer-Encoding", "Connection", "Content-Length", "Accept-Encoding"} {
		bad := r
		bad.Header = http.Header{name: {"x"}}
		reject(t, c, bad, ErrRequest)
	}
	if matches("https://*.example.org", "https://example.org") {
		t.Fatal("wildcard apex")
	}
}

func TestIntegrityAndMIME(t *testing.T) {
	c := New(Config{})
	sum := sha256.Sum256([]byte("hello"))
	r := Request{URL: parse(t, "data:,hello"), Integrity: "sha256-" + base64.StdEncoding.EncodeToString(sum[:])}
	read(t, c, r)
	r.Integrity += " sha512-AQID"
	reject(t, c, r, ErrIntegrity)
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/strict" {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Type", "text/plain")
		} else {
			w.Header()["Content-Type"] = nil
		}
		io.WriteString(w, "<!DOCTYPE html>")
	})
	r = Request{URL: parse(t, s.URL)}
	res, body := read(t, c, r)
	if res.MIME != "text/html" || body != "<!DOCTYPE html>" {
		t.Fatal(res.MIME)
	}
	r.URL = parse(t, s.URL+"/strict")
	for _, d := range []Destination{"script", "style"} {
		r.Destination = d
		reject(t, c, r, ErrMIME)
	}
}

func TestHostile(t *testing.T) {
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		for {
			if _, err := w.Write(bytes.Repeat([]byte("a"), 1024)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			if r.URL.Path == "/pause" {
				<-r.Context().Done()
				return
			}
		}
	})
	c := New(Config{MaxBody: 2048, HeaderTimeout: 50 * time.Millisecond})
	reject(t, c, Request{URL: parse(t, s.URL+"/slow")}, ErrNetwork)
	res, err := c.Do(t.Context(), Request{URL: parse(t, s.URL)})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if len(data) != 2048 || err != ErrTooLarge {
		t.Fatal(len(data), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	res, err = c.Do(ctx, Request{URL: parse(t, s.URL+"/pause")})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := io.ReadAll(res.Body); err != context.Canceled {
		t.Fatal(err)
	}
}

func FuzzMIME(f *testing.F) {
	f.Add("text/plain;charset=utf-8", []byte("hello"))
	f.Fuzz(func(t *testing.T, m string, data []byte) {
		res := &Response{Header: http.Header{"Content-Type": {m}}, Body: io.NopCloser(bytes.NewReader(data))}
		sniff(&Request{}, res)
	})
}

func FuzzData(f *testing.F) {
	f.Add("data:;base64,aGVsbG8=")
	f.Fuzz(func(t *testing.T, s string) { parseData(s, 4096) })
}
