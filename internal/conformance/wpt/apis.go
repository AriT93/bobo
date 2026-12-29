package wpt

// What the tests of the web APIs need of the server of WPT: small versions of
// its most used Python handlers and an echoing WebSocket.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	engineURL "github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/engine/web"
)

type answer struct {
	status int
	text   string
	header map[string][]string // with names in lower case
	body   []byte
	parts  int           // of the body, sent one by one over a connection, or 0
	gap    time.Duration // after each part
}

func (a *answer) set(name, value string) {
	a.header[strings.ToLower(name)] = []string{value}
}

// activity is noted when something arrives from the server, as messages do not
// keep a page from being idle.
func (h *pageHost) activity() { h.touched.Store(time.Now().UnixNano()) }

type noted struct {
	io.Reader
	h *pageHost
}

func (n noted) Read(p []byte) (int, error) {
	n.h.activity()
	return n.Reader.Read(p)
}
func (n noted) Close() error { return nil }

// serve answers a request of a script of an API test.
func (h *pageHost) serve(u *url.URL, r web.Request, origin string) (*answer, error) {
	a := &answer{status: 200, header: map[string][]string{}}
	if path.Ext(u.Path) != ".py" {
		body, header, err := h.read(u)
		if errors.Is(err, fs.ErrNotExist) {
			a.status, err = 404, nil
		}
		a.body, a.header = body, header
		if a.header == nil {
			a.header = map[string][]string{}
		}
		return a, err
	}
	q := u.Query()
	in := http.Header{}
	for _, v := range r.Header {
		in.Add(v[0], v[1])
	}
	in.Set("Accept", orElse(in.Get("Accept"), "*/*"))
	if r.WorkerURL != "" {
		source, err := engineURL.Parse(r.WorkerURL, nil)
		target, err2 := engineURL.Parse(r.URL, nil)
		if err == nil && err2 == nil {
			policy := r.ReferrerPolicy
			if policy == "" {
				if address, err := url.Parse(r.WorkerURL); err == nil {
					_, header, _ := h.read(address)
					policy = string(fetch.ParseReferrerPolicy(header["referrer-policy"]))
				}
			}
			req := fetch.Request{Referrer: source, ReferrerPolicy: fetch.ReferrerPolicy(policy)}
			if referer := req.Referer(target); referer != "" {
				in.Set("Referer", referer)
			}
		}
	}
	if origin != "" {
		in.Set("Origin", origin)
	}
	method := orElse(r.Method, "GET")
	if len(r.Body) > 0 || method == "POST" || method == "PUT" {
		in.Set("Content-Length", strconv.Itoa(len(r.Body)))
	}
	pause := func(name string) {
		ms, _ := strconv.ParseFloat(q.Get(name), 64)
		time.Sleep(time.Duration(min(ms, 3000) * float64(time.Millisecond)))
	}
	allow := func(origin string) {
		a.set("access-control-allow-origin", origin)
		a.set("access-control-allow-credentials", "true")
	}
	switch path.Base(u.Path) {
	case "parse-headers.py":
		if q.Has("my-custom-header") {
			a.set("my-custom-header", q.Get("my-custom-header"))
		}
	case "content.py":
		a.set("content-type", "text/plain")
		if v := q.Get("response_charset_label"); v != "" {
			a.set("content-type", "text/plain;charset="+v)
		}
		a.set("x-request-method", method)
		a.set("x-request-query", orElse(u.RawQuery, "NO"))
		a.set("x-request-content-length", orElse(in.Get("Content-Length"), "NO"))
		a.set("x-request-content-type", orElse(in.Get("Content-Type"), "NO"))
		a.body = r.Body
		if q.Has("content") {
			a.body = []byte(q.Get("content"))
		}
	case "echo-content.py":
		a.set("content-type", "text/plain")
		a.set("x-request-method", method)
		a.set("x-request-content-length", orElse(in.Get("Content-Length"), "NO"))
		a.set("x-request-content-type", orElse(in.Get("Content-Type"), "NO"))
		a.body = r.Body
	case "method.py":
		if q.Has("cors") {
			allow("*")
			a.set("access-control-allow-methods", "GET, POST, PUT, FOO")
			a.set("access-control-allow-headers", "x-test, x-foo")
			a.set("access-control-expose-headers", "x-request-method")
		}
		a.set("x-request-method", method)
		for _, name := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Language", "Content-Location"} {
			a.set("x-request-"+name, orElse(in.Get(name), "NO"))
		}
		a.body = r.Body
	case "status.py":
		a.status, _ = strconv.Atoi(orElse(q.Get("code"), "200"))
		a.text = orElse(q.Get("text"), "OMG")
		a.set("content-type", q.Get("type"))
		a.set("x-request-method", method)
		a.body = []byte(q.Get("content"))
	case "requri.py":
		a.set("content-type", "text/plain")
		a.body = []byte(u.RequestURI())
		if q.Has("full") {
			a.body = []byte(u.String())
		}
	case "inspect-headers.py":
		a.set("content-type", "text/plain")
		checkedHeaders := strings.Split(q.Get("headers"), "|")
		if q.Has("cors") {
			allow(orElse(in.Get("Origin"), "*"))
			a.set("access-control-allow-methods", "GET, POST, HEAD")
			exposed := make([]string, 0, len(checkedHeaders))
			for _, header := range checkedHeaders {
				exposed = append(exposed, "x-request-"+header)
			}
			a.set("access-control-expose-headers", strings.Join(exposed, ", "))
			if q.Has("allow_headers") {
				a.set("access-control-allow-headers", q.Get("allow_headers"))
			} else {
				names := make([]string, 0, len(in))
				for name := range in {
					names = append(names, strings.ToLower(name))
				}
				a.set("access-control-allow-headers", strings.Join(names, ", "))
			}
		}
		for _, name := range checkedHeaders {
			if v := in.Values(name); len(v) > 0 {
				a.set("x-request-"+name, strings.Join(v, ", "))
			}
		}
		name, value := strings.ToLower(q.Get("filter_name")), q.Get("filter_value")
		if value == "" && (name == "referer" || name == "origin") && in.Get(name) != "" {
			a.body = []byte(http.CanonicalHeaderKey(name) + ": " + in.Get(name) + "\n")
			break
		}
		for _, v := range r.Header {
			if value != "" && v[1] == value {
				a.body = append(a.body, v[0]+","...)
			} else if value == "" && strings.ToLower(v[0]) == name {
				a.body = append(a.body, v[0]+": "+v[1]+"\n"...)
			}
		}
	case "redirect.py":
		if strings.HasPrefix(u.Path, "/common/") {
			a.status = http.StatusFound
			if status, err := strconv.Atoi(q.Get("status")); q.Has("status") && err == nil {
				a.status = status
			}
			a.set("location", q.Get("location"))
			if q.Has("enable-cors") && origin != "" {
				a.set("content-type", "text/plain")
				a.set("access-control-allow-origin", origin)
				a.set("access-control-allow-credentials", "true")
			}
			return a, nil
		}
		return h.redirect(u, r, in)
	case "redirect-empty-location.py":
		a.status, _ = strconv.Atoi(orElse(q.Get("status"), "302"))
		a.set("location", "")
	case "clean-stash.py":
		if h.takeTokenStash(q.Get("token")) {
			a.body = []byte("1")
		} else {
			a.body = []byte("0")
		}
	case "preflight.py":
		return h.preflight(u, in)
	case "cache.py":
		if strings.Contains(u.Path, "/request/resources/") {
			return nil, errors.New("request cache requires an HTTP cache")
		}
		if in.Get("If-None-Match") == `"123abc"` {
			a.status, a.text = http.StatusNotModified, "Not Modified"
			a.set("x-http-status", "304")
		} else {
			a.set("etag", `"123abc"`)
			a.set("content-type", "text/plain")
			a.body = []byte("lorem ipsum dolor sit amet")
		}
	case "authentication.py":
		return authentication(u, in)
	case "dump-authorization-header.py":
		return dumpAuthorization(in)
	case "stash-put.py":
		if r.Method == "OPTIONS" {
			allow("*")
			a.set("access-control-allow-methods", "*")
			a.set("access-control-allow-headers", "*")
		} else {
			allow("*")
			if q.Get("disallow_cross_origin") == "" || q.Get("frame_origin") == u.Scheme+"://"+u.Host {
				h.putStash(u.Path, q.Get("key"), q.Get("value"))
			}
		}
		a.body = []byte("done")
	case "stash-take.py":
		allow("*")
		if value, ok := h.takeStashValue(u.Path, q.Get("key")); ok {
			a.body = []byte(strconv.Quote(value))
		} else {
			a.body = []byte("null")
		}
	case "delay.py":
		pause("ms")
		allow("*")
		a.set("content-type", "text/plain")
		a.body = []byte("TEST_DELAY")
	case "trickle.py":
		// The handler waits before sending headers, even for the first chunk.
		if !q.Has("ms") {
			q.Set("ms", "500")
		}
		pause("ms")
		count, _ := strconv.Atoi(orElse(q.Get("count"), "50"))
		if !q.Has("notype") {
			a.set("content-type", "text/plain")
		}
		a.parts = min(max(count, 0), 1000)
		a.body = bytes.Repeat([]byte("TEST_TRICKLE\n"), a.parts)
		ms, _ := strconv.Atoi(q.Get("ms"))
		a.gap = time.Duration(min(max(ms, 0), 500)) * time.Millisecond
	case "message.py":
		pause("sleep")
		a.set("content-type", orElse(q.Get("mime"), "text/event-stream"))
		a.body = []byte(orElse(q.Get("message"), "data: data"))
		if q.Get("newline") != "none" {
			a.body = append(a.body, "\n\n"...)
		}
		a.body = append(a.body, '\n')
	default:
		return nil, errors.New("no Python here")
	}
	return a, nil
}

func orElse(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// api does the request of a script, with redirects and as much of CORS as the
// tests of the API need. The rules themselves are tests of engine/fetch.
func (h *pageHost) api(r web.Request) (*web.Response, error) {
	u, err := url.Parse(r.URL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("not to be had")
	}
	redirected := false
	for range 10 {
		cross := u.Scheme+"://"+u.Host != h.origin
		origin := ""
		if cross || r.Method != "" && r.Method != "GET" && r.Method != "HEAD" {
			origin = h.origin
		}
		a, err := h.serve(u, r, origin)
		if err != nil {
			return nil, err
		}
		if cross && r.Mode != "no-cors" {
			allow := a.header["access-control-allow-origin"]
			if len(allow) != 1 || allow[0] != h.origin && (allow[0] != "*" || r.Credentials == "include") {
				return nil, errors.New("no access")
			}
		}
		location := a.header["location"]
		if len(location) == 1 && (a.status == 301 || a.status == 302 || a.status == 303 || a.status == 307 || a.status == 308) {
			switch r.Redirect {
			case "manual":
				return &web.Response{URL: r.URL, Type: "opaqueredirect", Header: [][2]string{}}, nil
			case "error":
				return nil, errors.New("redirected")
			}
			next, err := u.Parse(location[0])
			if err != nil || next.Scheme != "http" && next.Scheme != "https" {
				return nil, errors.New("a bad redirect")
			}
			if a.status == 303 && r.Method != "HEAD" || r.Method == "POST" && a.status < 303 {
				r.Method, r.Body = "GET", nil
			}
			u, redirected = next, true
			continue
		}
		res := &web.Response{URL: u.String(), Status: a.status, StatusText: orElse(a.text, http.StatusText(a.status)),
			Type: "basic", Redirected: redirected, Header: [][2]string{}}
		if cross {
			res.Type = "cors"
		}
		for name, values := range a.header {
			for _, v := range values {
				res.Header = append(res.Header, [2]string{name, v})
			}
		}
		if t := a.header["content-type"]; len(t) > 0 {
			res.ContentType = t[0]
		}
		if r.Method != "HEAD" {
			h.activity()
			res.Body = noted{bytes.NewReader(a.body), h}
		}
		return res, nil
	}
	return nil, errors.New("too many redirects")
}

// OpenSocket connects to /echo, the handler that most tests use.
func (h *pageHost) OpenSocket(ctx context.Context, address string, protocols []string) (web.Socket, error) {
	u, err := url.Parse(address)
	if err != nil || !h.apis || u.Path != "/echo" && u.Path != "/echo_raw" {
		return nil, errors.New("no such server")
	}
	s := &echoSocket{h: h, ctx: ctx, in: make(chan echoed, 16)}
	if len(protocols) > 0 {
		s.protocol = protocols[0]
	}
	h.activity()
	return s, nil
}

type echoed struct {
	kind byte
	code int
	data []byte
}

type echoSocket struct {
	h        *pageHost
	protocol string

	ctx context.Context
	in  chan echoed
}

func (s *echoSocket) Protocol() string { return s.protocol }
func (s *echoSocket) Close() error     { return nil }

func (s *echoSocket) Receive() (byte, int, []byte, error) {
	select {
	case m := <-s.in:
		s.h.activity()
		return m.kind, m.code, m.data, nil
	case <-s.ctx.Done():
		return 0, 0, nil, s.ctx.Err()
	}
}

func (s *echoSocket) Send(ctx context.Context, kind byte, code int, data []byte) error {
	s.h.activity()
	m := echoed{kind, code, data}
	switch {
	case kind == web.SocketClose && code == 0:
		m.code = 1005
	case kind == web.SocketText && string(data) == "Goodbye":
		m = echoed{web.SocketClose, 1000, data}
	}
	select {
	case s.in <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
