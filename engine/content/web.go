package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/wasm"
	"github.com/AriT93/bobo/engine/web"
)

// This file connects package web to the broker and adds a small console and
// fetch, which the real ones replace later.

const (
	maxText      = 8 << 10  // of a console message
	maxValue     = 64 << 10 // of a result
	consoleBurst = 500
	consoleRate  = 100 // each second
	maxResponse  = 64 << 20
)

func (p *page) install() error {
	rl := p.realm
	g := rl.Global()
	stringify, err := rl.Eval("start", "JSON.stringify")
	if err != nil {
		return err
	}
	rl.SetCached("content.stringify", stringify)
	console, err := rl.NewObject()
	if err != nil {
		return err
	}
	for _, level := range []string{"debug", "error", "info", "log", "warn"} {
		f, err := rl.NewFunction(level, 0, func(c *js.Call) (js.Value, error) { return js.Undefined, p.console(level, c) })
		if err != nil {
			return err
		}
		if err := rl.Set(console, level, f); err != nil {
			return err
		}
	}
	if err := rl.Define(g, "console", console, js.Writable|js.Configurable); err != nil {
		return err
	}
	f, err := rl.NewFunction("fetch", 1, p.fetch)
	if err != nil {
		return err
	}
	if err := rl.Define(g, "fetch", f, js.AllFlags); err != nil {
		return err
	}
	return rl.Install(responseClass)
}

// text converts a value for people. It may run a script.
func (p *page) text(rl *js.Realm, v js.Value) (string, error) {
	switch v.Kind() {
	case js.KindSymbol:
		return "Symbol()", nil
	case js.KindObject:
		if stack, err := rl.Get(v, "stack"); err == nil && stack.Kind() == js.KindString {
			head, err := rl.ToString(v)
			if err != nil {
				return "", err
			}
			tail, err := rl.ToString(stack)
			return head + "\n" + tail, err
		}
	}
	return rl.ToString(v)
}

// show converts the result of a script.
func (p *page) show(rl *js.Realm, v js.Value) (ipc.Value, error) {
	r := ipc.Value{Type: [...]string{"undefined", "null", "boolean", "number", "string", "symbol", "bigint", "object"}[v.Kind()]}
	var err error
	if v.Kind() == js.KindObject {
		if p.rt.IsCallable(v) {
			r.Type = "function"
		} else if v, err = rl.Call(rl.Cached("content.stringify"), js.Undefined, v); err != nil {
			return ipc.Value{}, scriptError(err)
		}
	}
	if r.Text, err = p.text(rl, v); err != nil {
		return ipc.Value{}, scriptError(err)
	}
	if len(r.Text) > maxValue {
		return ipc.Value{}, &ipc.Error{Code: ipc.CodeTooLarge, Message: "the result is too large"}
	}
	r.Text = js.USVString(r.Text)
	return r, nil
}

func (p *page) console(level string, c *js.Call) error {
	var b strings.Builder
	for i := range c.Len() {
		if b.Len() > maxText {
			break
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		s, err := p.text(c.Realm, c.Arg(i))
		if err != nil {
			return err
		}
		b.WriteString(s[:min(len(s), maxText+1)])
	}
	p.say(level, b.String())
	return nil
}

// say sends a console message. It drops those of a page that writes too many,
// since the broker takes a flood for an attack.
func (p *page) say(level, text string) {
	if p.conn == nil {
		fmt.Fprintln(os.Stderr, text) // while starting
		return
	}
	if !p.allowed() {
		p.missed++
		return
	}
	if p.missed > 0 {
		p.conn.Emit(ipc.Console, ipc.ConsoleMessage{Level: "warn", Text: fmt.Sprintf("%d messages were dropped", p.missed)})
		p.missed = 0
	}
	p.conn.Emit(ipc.Console, ipc.ConsoleMessage{Level: level, Text: js.USVString(cut(text, maxText))})
}

// allowed counts an event against what the page may send.
func (p *page) allowed() bool {
	now := time.Now()
	p.quota = min(p.quota+now.Sub(p.quotaT).Seconds()*consoleRate, consoleBurst)
	p.quotaT = now
	if p.quota < 1 {
		return false
	}
	p.quota--
	return true
}

func cut(s string, size int) string {
	if len(s) > size {
		return strings.ToValidUTF8(s[:size], "") + "…"
	}
	return s
}

// The methods of web.Host.

// Fetch gets a script or a module.
func (p *page) Fetch(ctx context.Context, r web.Request) (*web.Response, error) {
	a := ipc.FetchParams{URL: r.URL, Mode: r.Mode, Credentials: r.Credentials, Integrity: r.Integrity, Nonce: r.Nonce,
		ReferrerPolicy: r.ReferrerPolicy, Destination: r.Destination, ParserInserted: r.ParserInserted}
	var out ipc.FetchResult
	body, err := p.conn.Call(ctx, ipc.Fetch, a, nil, &out)
	if err != nil {
		return nil, err
	}
	res := &web.Response{URL: out.URL, Status: out.Status, CrossOrigin: out.Type == "opaque"}
	res.ContentType, _ = (&response{FetchResult: out}).header("Content-Type")
	if body != nil { // not an interface with a nil pointer
		res.Body = body
	}
	return res, nil
}

const brokerTime = 10 * time.Second

func (p *page) Cookie() string {
	ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
	defer cancel()
	var c ipc.CookieText
	if _, err := p.conn.Call(ctx, ipc.Cookie, nil, nil, &c); err != nil {
		return ""
	}
	return c.Text
}

func (p *page) SetCookie(line string) {
	if len(line) > maxText {
		return // no browser takes one of that size
	}
	ctx, cancel := context.WithTimeout(context.Background(), brokerTime)
	defer cancel()
	p.conn.Call(ctx, ipc.SetCookie, ipc.CookieText{Text: line}, nil, nil)
}

func (p *page) Console(level, text string) { p.say(level, text) }

func (p *page) Navigate(n web.Navigation) {
	if len(n.URL) > maxText || len(n.Body) > maxValue {
		p.say("error", "a navigation with too much data was ignored")
		return
	}
	if p.allowed() {
		msg := ipc.Navigation{URL: n.URL, Method: n.Method, Body: n.Body, Replace: n.Replace}
		if n.Method == "POST" {
			msg.ContentType = "application/x-www-form-urlencoded"
		}
		p.conn.Emit(ipc.Navigate, msg)
	}
}

// response is the Go side of a Response.
type response struct {
	ipc.FetchResult
	p    *page
	body *ipc.Body
	used bool
}

func (r *response) header(name string) (string, bool) {
	var vs []string
	for _, h := range r.Headers {
		if strings.EqualFold(h[0], name) {
			vs = append(vs, h[1])
		}
	}
	return strings.Join(vs, ", "), len(vs) > 0
}

// take gives the body to its only reader.
func (r *response) take() (io.ReadCloser, error) {
	if r.used {
		return nil, js.TypeErrorf("the body was already used")
	}
	r.used = true
	if r.body == nil {
		return io.NopCloser(strings.NewReader("")), nil
	}
	return held{r.body, r}, nil
}

// held keeps the response alive while something reads its body, since the
// cleanup in fetch closes it.
type held struct {
	*ipc.Body
	r *response
}

var responseClass = &js.Class{Name: "Response", Members: []*js.Member{
	{Name: "status", Get: getter(func(c *js.Call, r *response) (js.Value, error) { return js.Int(int32(r.Status)), nil })},
	{Name: "ok", Get: getter(func(c *js.Call, r *response) (js.Value, error) { return js.Bool(r.Status/100 == 2), nil })},
	{Name: "url", Get: getter(func(c *js.Call, r *response) (js.Value, error) { return c.Realm.NewString(r.URL) })},
	{Name: "type", Get: getter(func(c *js.Call, r *response) (js.Value, error) { return c.Realm.NewString(r.Type) })},
	{Name: "redirected", Get: getter(func(c *js.Call, r *response) (js.Value, error) { return js.Bool(r.Redirected), nil })},
	{Name: "bodyUsed", Get: getter(func(c *js.Call, r *response) (js.Value, error) { return js.Bool(r.used), nil })},
	// header stands in for the Headers object.
	{Name: "header", Length: 1, Call: getter(func(c *js.Call, r *response) (js.Value, error) {
		name, err := c.Realm.ToString(c.Arg(0))
		if err != nil {
			return js.Undefined, err
		}
		if v, ok := r.header(name); ok {
			return c.Realm.NewString(v)
		}
		return js.Null, nil
	})},
	{Name: "text", Call: reader(func(rl *js.Realm, b []byte) (js.Value, error) {
		return rl.NewString(strings.ToValidUTF8(string(b), "\ufffd"))
	})},
	{Name: "json", Call: reader(func(rl *js.Realm, b []byte) (js.Value, error) {
		return rl.ParseJSON(strings.ToValidUTF8(string(b), "\ufffd"))
	})},
	{Name: "arrayBuffer", Call: reader(func(rl *js.Realm, b []byte) (js.Value, error) { return rl.NewArrayBuffer(b) })},
}}

func getter(f func(*js.Call, *response) (js.Value, error)) js.HostFunc {
	return func(c *js.Call) (js.Value, error) {
		o, _ := c.Realm.Runtime().Unwrap(c.This())
		r, ok := o.(*response)
		if !ok {
			return js.Undefined, js.TypeErrorf("the receiver is not a Response")
		}
		return f(c, r)
	}
}

func reader(convert func(*js.Realm, []byte) (js.Value, error)) js.HostFunc {
	return getter(func(c *js.Call, r *response) (js.Value, error) {
		body, err := r.take()
		return r.p.async(c.Realm, err, func() (func(*js.Realm) (js.Value, error), error) {
			defer body.Close()
			b, err := io.ReadAll(io.LimitReader(body, maxResponse+1))
			if err == nil && len(b) > maxResponse {
				err = errors.New("too large")
			}
			if err != nil {
				return nil, js.TypeErrorf("reading the body failed: %v", err)
			}
			return func(rl *js.Realm) (js.Value, error) { return convert(rl, b) }, nil
		})
	})
}

func wasmResponse(rl *js.Realm, v js.Value) (*wasm.Response, error) {
	o, _ := rl.Runtime().Unwrap(v)
	r, ok := o.(*response)
	if !ok {
		return nil, js.TypeErrorf("not a Response")
	}
	body, err := r.take()
	if err != nil {
		return nil, err
	}
	kind, _ := r.header("Content-Type")
	return &wasm.Response{ContentType: kind, OK: r.Status/100 == 2, Body: body}, nil
}

// async returns a promise and settles it with what work gives. work runs on a
// goroutine, the function that it returns runs as a task.
func (p *page) async(rl *js.Realm, err error, work func() (func(*js.Realm) (js.Value, error), error)) (js.Value, error) {
	pr, perr := rl.NewPromise()
	if perr != nil {
		return js.Undefined, perr
	}
	if err != nil {
		return pr.Value(), pr.Reject(err)
	}
	v := pr.Value()
	end := p.loop.Begin()
	go func() {
		defer end()
		value, err := work()
		p.loop.Post(js.SourceNetwork, func() error {
			var v js.Value
			if err == nil {
				v, err = value(rl)
			}
			if err != nil {
				return pr.Reject(err)
			}
			return pr.Resolve(v)
		})
	}()
	return v, nil
}

func (p *page) fetch(c *js.Call) (js.Value, error) {
	a, body, err := p.request(c)
	return p.async(c.Realm, err, func() (func(*js.Realm) (js.Value, error), error) {
		r := &response{p: p}
		var in io.Reader // stays nil without a body
		if body != nil {
			in = bytes.NewReader(body)
		}
		var err error
		if r.body, err = p.conn.Call(context.Background(), ipc.Fetch, a, in, &r.FetchResult); err != nil {
			return nil, js.TypeErrorf("fetch failed: %v", err)
		}
		if r.body != nil {
			// A response that nobody reads must not keep its request open.
			runtime.AddCleanup(r, func(b *ipc.Body) { go b.Close() }, r.body)
		}
		return func(rl *js.Realm) (js.Value, error) { return rl.Wrap(responseClass, r) }, nil
	})
}

func (p *page) request(c *js.Call) (a ipc.FetchParams, body []byte, err error) {
	rl := c.Realm
	str := func(v js.Value) string {
		if err != nil {
			return ""
		}
		var s string
		s, err = rl.ToString(v)
		return js.USVString(s)
	}
	a.URL = str(c.Arg(0))
	o := c.Arg(1)
	if err != nil || o.IsNullish() {
		return a, nil, err
	}
	for name, to := range map[string]*string{"method": &a.Method, "mode": &a.Mode, "credentials": &a.Credentials, "cache": &a.Cache,
		"redirect": &a.Redirect, "referrerPolicy": &a.ReferrerPolicy, "integrity": &a.Integrity} {
		v, gerr := rl.Get(o, name)
		if gerr != nil {
			return a, nil, gerr
		}
		if !v.IsUndefined() {
			*to = str(v)
		}
	}
	h, gerr := rl.Get(o, "headers")
	if gerr != nil {
		return a, nil, gerr
	}
	if h.IsObject() {
		keys, kerr := rl.OwnKeys(h, false, true)
		if kerr != nil {
			return a, nil, kerr
		}
		for _, k := range keys {
			v, gerr := rl.Get(h, k)
			if gerr != nil {
				return a, nil, gerr
			}
			a.Headers = append(a.Headers, [2]string{str(k), str(v)})
		}
	}
	b, gerr := rl.Get(o, "body")
	if gerr != nil {
		return a, nil, gerr
	}
	switch {
	case b.IsNullish():
	case p.rt.BufferKind(b) != "":
		if body, gerr = rl.Bytes(b); gerr != nil {
			return a, nil, gerr
		}
		if body == nil {
			body = []byte{}
		}
	default:
		body = []byte(str(b))
	}
	return a, body, err
}
