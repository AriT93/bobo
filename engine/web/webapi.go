package web

// This file runs the web APIs that are written in JavaScript, in jsapi/. A
// module is compiled when a script first names one of its globals, so a page
// pays only for what it uses. The natives here and in the files next to this
// one are all that the modules can reach of the host.

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/AriT93/bobo/engine/encoding"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

//go:embed jsapi/*.js
var apiFiles embed.FS

// maxResponse bounds what a script reads of one response.
const maxResponse = 64 << 20

// natives are the host functions of the modules.
type natives struct {
	w   *Window
	all js.Value // while installing
	err error
}

func (n *natives) add(name string, args int, f func(c *js.Call) (js.Value, error)) {
	if n.err != nil {
		return
	}
	v, err := n.w.rl.NewFunction(name, args, f)
	if err == nil {
		err = n.w.rl.Set(n.all, name, v)
	}
	n.err = err
}

// installAPI adds the globals of the modules.
func (w *Window) installAPI() error {
	rl := w.rl
	all, err := rl.NewObject()
	if err != nil {
		return err
	}
	n := &natives{w: w, all: all}
	n.core()
	n.workers()
	n.fetching()
	n.text()
	if w.scope == nil {
		n.forms()
	}
	n.sockets()
	n.indexedDB()
	n.crypto()
	n.intl()
	n.collation()
	n.framing()
	n.codecs()
	if n.err != nil {
		return n.err
	}
	src, err := apiFiles.ReadFile("jsapi/boot.js")
	if err != nil {
		return err
	}
	boot, err := rl.Eval("bobo:boot", string(src))
	if err != nil {
		return err
	}
	load, err := rl.Call(boot, js.Undefined, all)
	if err != nil {
		return err
	}
	rl.SetCached("web.load", load)
	return nil
}

// module gives what a module in jsapi shares, loading it first.
func (w *Window) module(name string) (js.Value, error) {
	v, err := w.rl.NewString(name)
	if err != nil {
		return js.Undefined, err
	}
	return w.rl.Call(w.rl.Cached("web.load"), js.Undefined, v)
}

// call calls a function that a module shares.
func (w *Window) call(module, name string, args ...js.Value) (js.Value, error) {
	m, err := w.module(module)
	if err != nil {
		return js.Undefined, err
	}
	f, err := w.rl.Get(m, name)
	if err != nil {
		return js.Undefined, err
	}
	return w.rl.Call(f, js.Undefined, args...)
}

// Body is the body of a Response that a script gave to the host.
type Body struct {
	ContentType string
	OK          bool
	Body        io.ReadCloser
}

// TakeBody uses up the body of a Response. A body that a script made a stream
// of cannot be taken.
func (p *Page) TakeBody(v js.Value) (*Body, error) {
	w := p.w
	r, err := w.call("fetch", "take", v)
	if err != nil {
		return nil, err
	}
	var parts [3]js.Value
	for i := range parts {
		if parts[i], err = w.rl.Get(r, i); err != nil {
			return nil, err
		}
	}
	out := &Body{OK: w.rt.ToBool(parts[1]), Body: io.NopCloser(strings.NewReader(""))}
	if out.ContentType, err = w.rl.ToString(parts[0]); err != nil {
		return nil, err
	}
	if o, _ := w.rt.Unwrap(parts[2]); o != nil {
		if x, ok := o.(*exchange); ok && x.body != nil {
			out.Body = held{x.body, x}
		}
	} else if !parts[2].IsNullish() {
		b, err := w.rl.Bytes(parts[2])
		if err != nil {
			return nil, err
		}
		out.Body = io.NopCloser(bytes.NewReader(b))
	}
	return out, nil
}

// held keeps the exchange alive while something reads its body.
type held struct {
	io.ReadCloser
	x *exchange
}

func str0(c *js.Call, i int) (string, error) { return c.Realm.ToString(c.Arg(i)) }

// bytesArg copies an ArrayBuffer or a view. Undefined and null give nil.
func bytesArg(c *js.Call, i int) ([]byte, error) {
	v := c.Arg(i)
	if v.IsNullish() {
		return nil, nil
	}
	return c.Realm.Bytes(v)
}

func newBytes(rl *js.Realm, b []byte) (js.Value, error) { return rl.NewView("Uint8Array", b) }

func newJSON(rl *js.Realm, v any) (js.Value, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return js.Undefined, err
	}
	return rl.ParseJSON(string(b))
}

func (n *natives) core() {
	w := n.w
	n.add("module", 1, func(c *js.Call) (js.Value, error) {
		name, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		src, err := apiFiles.ReadFile("jsapi/" + name + ".js")
		if err != nil {
			return js.Undefined, err
		}
		return c.Realm.Eval("bobo:"+name, string(src))
	})
	n.add("post", 1, func(c *js.Call) (js.Value, error) {
		ref, err := w.rt.NewRef(nil, c.Arg(0))
		if err != nil {
			return js.Undefined, err
		}
		w.post(func() error { w.run(ref); return nil })
		return js.Undefined, nil
	})
	n.add("report", 1, func(c *js.Call) (js.Value, error) {
		return js.Undefined, w.ReportValue(c.Arg(0))
	})
	// fire dispatches an event as trusted and tells whether it was not canceled.
	n.add("fire", 2, func(c *js.Call) (js.Value, error) {
		t, _ := w.rt.Unwrap(c.Arg(0))
		e, _ := w.rt.Unwrap(c.Arg(1))
		at, ok := t.(targeter)
		ev, ok2 := e.(interface{ ev() *event })
		if !ok || !ok2 || ev.ev().Dispatching {
			return js.Undefined, js.TypeErrorf("not an event and its target")
		}
		d := &ev.ev().Event
		d.Trusted, d.Host = true, e
		done, err := w.dispatch(d, at.events().t, at.events().t)
		return js.Bool(done), err
	})
	n.add("listens", 2, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		t, ok := o.(targeter)
		typ, err := str0(c, 1)
		if !ok || err != nil {
			return js.False, err
		}
		l := t.events().t.Events(false)
		return js.Bool(l != nil && l.Has(typ)), nil
	})
	n.add("isHost", 1, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		return js.Bool(o != nil), nil
	})
	n.add("now", 0, func(c *js.Call) (js.Value, error) { return js.Number(w.now()), nil })
	n.add("base", 0, func(c *js.Call) (js.Value, error) { return c.Realm.NewString(w.base(w.doc.n).Href()) })
	n.add("origin", 0, func(c *js.Call) (js.Value, error) { return c.Realm.NewString(w.Origin()) })
	n.add("secure", 0, func(c *js.Call) (js.Value, error) { return js.Bool(w.IsSecureContext()), nil })
	n.add("random", 1, func(c *js.Call) (js.Value, error) {
		size, err := c.Realm.ToNumber(c.Arg(0))
		if err != nil || size < 0 || size > 65536 {
			return js.Undefined, errors.Join(err, js.TypeErrorf("a bad size"))
		}
		b := make([]byte, int(size))
		rand.Read(b)
		return newBytes(c.Realm, b)
	})
}

// run calls a function that was kept for later.
func (w *Window) run(ref *js.Ref, args ...js.Value) {
	v, ok := ref.Value()
	if !ok {
		return
	}
	ref.Release()
	_, err := w.rl.Call(v, js.Undefined, args...)
	if cerr := w.rt.Checkpoint(); err == nil {
		err = cerr
	}
	w.report(err)
}

// ReportValue is reportError for a module.
func (w *Window) ReportValue(v js.Value) error {
	if e, _ := w.rt.Unwrap(v); e != nil {
		return nil
	}
	x, err := bind.Any(&bind.Ctx{Realm: w.rl}, v)
	if err != nil {
		return err
	}
	return w.ReportError(x)
}

// exception gives an error of a native its JavaScript form.
func (w *Window) exception(rl *js.Realm, err error) error {
	var d *idl.DOMException
	if !errors.As(err, &d) {
		return err
	}
	return thrown{w, d}
}

// answer calls the arguments of a callback that waited for other goroutines.
type answer func(rl *js.Realm) ([]js.Value, error)

// background runs work on a goroutine and then calls cb with what it gives.
// Unless long is set, the page is not idle before that.
func (w *Window) background(cb js.Value, long bool, work func() answer) error {
	ref, err := w.rt.NewRef(nil, cb)
	if err != nil {
		return err
	}
	end := func() {}
	if !long {
		end = w.loop.Begin()
	}
	go func() {
		defer end()
		a := work()
		w.loop.Post(js.SourceNetwork, func() error {
			if w.gone {
				ref.Release()
				return nil
			}
			args, err := a(w.rl)
			if err != nil {
				ref.Release()
				w.report(err)
				return nil
			}
			w.run(ref, args...)
			return nil
		})
	}()
	return nil
}

// failure is the arguments of a callback after an error.
func failure(message string) answer {
	return func(rl *js.Realm) ([]js.Value, error) {
		v, err := rl.NewString(message)
		return []js.Value{v}, err
	}
}

// exchange is a request of a script and its response.
type exchange struct {
	ctx    context.Context
	cancel context.CancelFunc
	body   io.ReadCloser // set before the script hears of the response
	busy   bool

	// See rest.
	idle    *time.Timer
	expired *atomic.Bool
}

var exchangeClass = &js.Class{Name: "FetchHandle"}

// scriptRequest is what a module sends as JSON.
type scriptRequest struct {
	URL, Method, Mode, Credentials, Cache, Redirect, ReferrerPolicy, Integrity string
	Referrer                                                                   *string
	Headers                                                                    [][2]string
	Keepalive                                                                  bool
	Timeout                                                                    float64 // of a synchronous one, in ms
}

// responseHead is what a module gets of a response.
type responseHead struct {
	URL        string      `json:"url"`
	Status     int         `json:"status"`
	StatusText string      `json:"statusText"`
	Type       string      `json:"type"`
	Redirected bool        `json:"redirected"`
	Headers    [][2]string `json:"headers"`
}

const failedToFetch = "Failed to fetch"

func (w *Window) request(c *js.Call) (r Request, timeout time.Duration, err error) {
	text, err := str0(c, 0)
	if err != nil {
		return r, 0, err
	}
	var a scriptRequest
	if err := json.Unmarshal([]byte(text), &a); err != nil {
		return r, 0, js.TypeErrorf("a bad request")
	}
	body, err := bytesArg(c, 1)
	if err != nil {
		return r, 0, err
	}
	r = Request{URL: a.URL, Method: a.Method, Header: a.Headers, Body: body, Mode: a.Mode, Credentials: a.Credentials,
		Cache: a.Cache, Redirect: a.Redirect, ReferrerPolicy: a.ReferrerPolicy, Integrity: a.Integrity, Keepalive: a.Keepalive}
	r.Referrer = a.Referrer
	if w.scope != nil {
		r.WorkerURL = w.page.worker.address
	}
	if !w.allows(r) {
		w.host.Console("error", "the content security policy forbids a request to "+a.URL)
		return r, 0, js.TypeErrorf(failedToFetch)
	}
	return r, time.Duration(a.Timeout * float64(time.Millisecond)), nil
}

func headOf(res *Response) responseHead {
	h := res.Header
	if h == nil {
		h = [][2]string{}
		if res.ContentType != "" {
			h = append(h, [2]string{"content-type", res.ContentType})
		}
	}
	kind := res.Type
	if kind == "" {
		kind = "basic"
	}
	return responseHead{res.URL, res.Status, res.StatusText, kind, res.Redirected, h}
}

func (n *natives) fetching() {
	w := n.w
	// fetch(request, body, done(error, head, hasBody)) gives a handle.
	n.add("fetch", 3, func(c *js.Call) (js.Value, error) {
		r, _, err := w.request(c)
		if err != nil {
			return js.Undefined, err
		}
		x := &exchange{expired: new(atomic.Bool)}
		parent := w.ctx
		if r.Keepalive && w.scope == nil {
			parent = context.WithoutCancel(parent)
		}
		x.ctx, x.cancel = context.WithCancel(parent)
		handle, err := c.Realm.Wrap(exchangeClass, x)
		if err != nil {
			return js.Undefined, err
		}
		host := w.host
		err = w.background(c.Arg(2), false, func() answer {
			res, err := host.Fetch(x.ctx, r)
			if err != nil {
				return failure(failedToFetch)
			}
			if w.scope != nil && res.Body != nil {
				context.AfterFunc(x.ctx, func() { res.Body.Close() })
			}
			return func(rl *js.Realm) ([]js.Value, error) {
				if res.Body != nil {
					x.body = res.Body
					// A response that nobody reads must not keep its request open.
					runtime.AddCleanup(x, func(b io.ReadCloser) { go b.Close() }, res.Body)
					x.rest()
				}
				head, err := newJSON(rl, headOf(res))
				return []js.Value{js.Null, head, js.Bool(res.Body != nil)}, err
			}
		})
		return handle, err
	})
	// fetchSync(request, body) gives the head and the body.
	n.add("fetchSync", 2, func(c *js.Call) (js.Value, error) {
		r, timeout, err := w.request(c)
		if err != nil {
			return js.Undefined, err
		}
		// The context of the task ends at its deadline.
		ctx := w.rt.Context()
		cancel := context.CancelFunc(func() {})
		if timeout > 0 {
			ctx, cancel = context.WithTimeout(ctx, timeout)
		}
		defer cancel()
		fail := func() (js.Value, error) {
			kind := "NetworkError"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				kind = "TimeoutError"
			}
			return c.Realm.NewString(kind)
		}
		res, err := w.host.Fetch(ctx, r)
		if err != nil {
			return fail()
		}
		var body []byte
		if res.Body != nil {
			stop := context.AfterFunc(ctx, func() { res.Body.Close() })
			body, err = io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
			stop()
			res.Body.Close()
			if err != nil || len(body) > maxResponse || ctx.Err() != nil {
				return fail()
			}
		}
		head, err := newJSON(c.Realm, headOf(res))
		if err != nil {
			return js.Undefined, err
		}
		data, err := newBytes(c.Realm, body)
		if err != nil {
			return js.Undefined, err
		}
		return c.Realm.NewArray(head, data)
	})
	handle := func(c *js.Call) (*exchange, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		x, ok := o.(*exchange)
		if !ok {
			return nil, js.TypeErrorf("not a handle")
		}
		return x, nil
	}
	// read(handle, all, long, done(error, bytes)) reads a part of the body, or
	// all of it. Null is its end.
	n.add("read", 4, func(c *js.Call) (js.Value, error) {
		x, err := handle(c)
		if err != nil {
			return js.Undefined, err
		}
		if x.busy {
			return js.Undefined, js.TypeErrorf("the body is being read")
		}
		x.busy = true
		x.wake()
		all, long := w.rt.ToBool(c.Arg(1)), w.rt.ToBool(c.Arg(2))
		body, expired := x.body, x.expired.Load()
		return js.Undefined, w.background(c.Arg(3), long, func() answer {
			var b []byte
			var err error
			switch {
			case expired:
				err = errIdle
			case body == nil:
				err = io.EOF
			case all:
				if b, err = io.ReadAll(io.LimitReader(body, maxResponse+1)); len(b) > maxResponse {
					err = errors.New("too large")
				}
			default:
				b = make([]byte, 32<<10)
				var size int
				for size == 0 && err == nil {
					size, err = body.Read(b)
				}
				if b = b[:size]; size > 0 {
					err = nil
				}
			}
			return func(rl *js.Realm) ([]js.Value, error) {
				x.busy = false
				if err != nil && err != io.EOF {
					x.cancel()
					return failure("network error")(rl)
				}
				if err == io.EOF || all && body == nil {
					body.Close()
					x.cancel()
					return []js.Value{js.Null, js.Null}, nil
				}
				if all {
					body.Close()
					x.cancel()
				} else {
					x.rest()
				}
				v, err := newBytes(rl, b)
				return []js.Value{js.Null, v}, err
			}
		})
	})
	n.add("abort", 1, func(c *js.Call) (js.Value, error) {
		x, err := handle(c)
		if err != nil {
			return js.Undefined, err
		}
		x.wake()
		x.cancel()
		if x.body != nil {
			x.body.Close()
		}
		return js.Undefined, nil
	})
	n.add("allowed", 1, func(c *js.Call) (js.Value, error) {
		u, err := str0(c, 0)
		return js.Bool(w.allows(Request{URL: u})), err
	})
}

// decoder is the state of a TextDecoder.
type decoder struct{ d *encoding.Decoder }

var decoderClass = &js.Class{Name: "DecoderHandle"}

func (n *natives) text() {
	w := n.w
	n.add("utf8", 1, func(c *js.Call) (js.Value, error) {
		s, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		s = js.USVString(s)
		return newBytes(c.Realm, unsafe.Slice(unsafe.StringData(s), len(s)))
	})
	n.add("string", 1, func(c *js.Call) (js.Value, error) {
		b, err := bytesArg(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		b = bytes.TrimPrefix(b, []byte("\ufeff"))
		return c.Realm.NewString(strings.ToValidUTF8(string(b), "\ufffd"))
	})
	// decoder(label, fatal, ignoreBOM) gives [handle, name], or null.
	n.add("decoder", 3, func(c *js.Call) (js.Value, error) {
		label, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		d, err := encoding.NewTextDecoder(label, encoding.DecoderOptions{Fatal: w.rt.ToBool(c.Arg(1)), IgnoreBOM: w.rt.ToBool(c.Arg(2))})
		if err != nil {
			return js.Null, nil
		}
		h, err := c.Realm.Wrap(decoderClass, &decoder{d})
		if err != nil {
			return js.Undefined, err
		}
		name, err := c.Realm.NewString(lower(d.Encoding().Name()))
		if err != nil {
			return js.Undefined, err
		}
		return c.Realm.NewArray(h, name)
	})
	n.add("decode", 3, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		d, ok := o.(*decoder)
		if !ok {
			return js.Undefined, js.TypeErrorf("not a decoder")
		}
		b, err := bytesArg(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		out, err := d.d.Decode(nil, b, w.rt.ToBool(c.Arg(2)))
		if err != nil {
			return js.Undefined, js.TypeErrorf("the encoded data was not valid")
		}
		return c.Realm.NewString(string(out))
	})
	// multipart(bytes, boundary) gives [name, value, filename, type] for each part.
	n.add("multipart", 2, func(c *js.Call) (js.Value, error) {
		b, err := bytesArg(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		boundary, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		if len(b) == 0 {
			return js.Undefined, js.TypeErrorf("the body is not a form")
		}
		r := multipart.NewReader(bytes.NewReader(b), boundary)
		parts, err := c.Realm.NewArray()
		if err != nil {
			return js.Undefined, err
		}
		for i := 0; ; i++ {
			p, err := r.NextRawPart()
			if err == io.EOF {
				return parts, nil
			}
			if err != nil || i >= 10000 || p.FormName() == "" {
				return js.Undefined, js.TypeErrorf("the body is not a form")
			}
			data, err := io.ReadAll(p)
			if err != nil {
				return js.Undefined, js.TypeErrorf("the body is not a form")
			}
			var vs [4]js.Value
			vs[1], err = newBytes(c.Realm, data)
			for j, s := range [4]string{p.FormName(), "", p.FileName(), p.Header.Get("Content-Type")} {
				if err == nil && j != 1 {
					vs[j], err = c.Realm.NewString(strings.ToValidUTF8(s, "\ufffd"))
				}
			}
			if _, isFile := p.Header["Content-Disposition"]; isFile && !strings.Contains(p.Header.Get("Content-Disposition"), "filename=") {
				vs[2] = js.Null
			}
			if err != nil {
				return js.Undefined, err
			}
			part, err := c.Realm.NewArray(vs[:]...)
			if err != nil {
				return js.Undefined, err
			}
			if err := c.Realm.Set(parts, i, part); err != nil {
				return js.Undefined, err
			}
		}
	})
}
