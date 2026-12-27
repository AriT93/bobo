package content

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/wasm"
	"github.com/AriT93/bobo/engine/web"
)

// This file connects package web to the broker and adds a small console, which
// the real one replaces later.

const (
	maxText      = 8 << 10  // of a console message
	maxValue     = 64 << 10 // of a result
	consoleBurst = 500
	consoleRate  = 100 // each second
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
	return rl.Define(g, "console", console, js.Writable|js.Configurable)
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

// Fetch gets a resource for a script element or for a script.
func (p *page) Fetch(ctx context.Context, r web.Request) (*web.Response, error) {
	a := ipc.FetchParams{URL: r.URL, Method: r.Method, Headers: r.Header, Mode: r.Mode, Credentials: r.Credentials, Cache: r.Cache,
		Redirect: r.Redirect, Integrity: r.Integrity, Nonce: r.Nonce, ReferrerPolicy: r.ReferrerPolicy, Destination: r.Destination,
		ParserInserted: r.ParserInserted, Keepalive: r.Keepalive}
	var in io.Reader // stays nil without a body
	if r.Body != nil {
		in = bytes.NewReader(r.Body)
	}
	var out ipc.FetchResult
	body, err := p.conn.Call(ctx, ipc.Fetch, a, in, &out)
	if err != nil {
		return nil, err
	}
	res := &web.Response{URL: out.URL, Status: out.Status, CrossOrigin: out.Type == "opaque",
		Type: out.Type, StatusText: out.StatusText, Redirected: out.Redirected, Header: out.Headers}
	if res.Header == nil {
		res.Header = [][2]string{}
	}
	res.ContentType = header(out.Headers, "Content-Type")
	if body != nil { // not an interface with a nil pointer
		res.Body = body
	}
	return res, nil
}

func header(list [][2]string, name string) string {
	var vs []string
	for _, h := range list {
		if strings.EqualFold(h[0], name) {
			vs = append(vs, h[1])
		}
	}
	return strings.Join(vs, ", ")
}

const brokerTime = 10 * time.Second

// formTime bounds the handover of a large form to the broker.
const formTime = time.Minute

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
	if len(n.URL) > ipc.MaxNavigationURL {
		p.say("error", "a navigation with too much data was ignored")
		return
	}
	if p.allowed() {
		var body []byte // nil without one
		kind := n.ContentType
		if n.Method == "POST" {
			body = []byte(n.Body)
			if kind == "" {
				kind = "application/x-www-form-urlencoded"
			}
		}
		m := ipc.Navigation{URL: n.URL, Method: n.Method, ContentType: kind, Replace: n.Replace}
		switch {
		case len(body) > ipc.MaxFormBody:
			p.say("error", "a form with more than 16 MiB of data cannot be sent")
			m.TooLarge = true
		case len(body) > ipc.MaxNavigationBody:
			ctx, cancel := context.WithTimeout(context.Background(), formTime)
			defer cancel()
			if _, err := p.conn.Call(ctx, ipc.NavigatePost, m, bytes.NewReader(body), nil); err != nil {
				p.say("error", "the form was not sent: "+err.Error())
			}
			return
		default:
			m.Body = body
		}
		p.conn.Emit(ipc.Navigate, m)
	}
}

// wasmResponse lets WebAssembly read the body of a Response.
func (p *page) wasmResponse(_ *js.Realm, v js.Value) (*wasm.Response, error) {
	b, err := p.web.TakeBody(v)
	if err != nil {
		return nil, err
	}
	return &wasm.Response{ContentType: b.ContentType, OK: b.OK, Body: b.Body}, nil
}
