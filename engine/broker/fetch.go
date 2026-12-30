package broker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/httpengine"
)

// maxReplay is the size of a request body that can be sent again after a
// redirect.
const maxReplay = 1 << 20

// load gets the head of the document and records what later requests depend on.
// The body arrives until the page ends.
func (p *Page) load(ctx context.Context, u *url.URL, w wish) error {
	p.content = ipc.LoadParams{URL: u.Href(), ContentType: "text/html"}
	p.url = u
	switch u.Protocol() {
	case "about:":
		return nil
	case "http:", "https:":
	default:
		return &ipc.Error{Code: ipc.CodeBadURL, Message: "only http, https and about pages"}
	}
	fresh, _ := ctx.Value(freshKey{}).(bool)
	stop := context.AfterFunc(ctx, p.cancel)
	p.tab, _ = ctx.Value(tabKey{}).(uint64)
	ctx = context.WithValue(p.ctx, tabKey{}, ctx.Value(tabKey{}))
	req := documentRequest(w.source, u, w.nav, w.policy)
	if fresh {
		req.Cache = fetch.Reload
	}
	r, err := p.b.config.Client.Do(ctx, req)
	defer stop()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if err := p.received(r, req); err != nil {
		return err
	}
	if p.b.config.capture {
		p.headers = httpengine.SafeHeaders(r.Header)
		p.noStore = httpengine.NoStore(r.Header)
		media, _, _ := mime.ParseMediaType(p.content.ContentType)
		kind := docs.Detect(p.URL(), media)
		p.static = kind != docs.HTML || media != "" && media != "text/html" && media != "application/xhtml+xml"
		defer r.Body.Close()
		limit := int64(32 << 20)
		if p.static {
			limit = max(limit, docs.MaxSize(kind))
		}
		p.source, err = io.ReadAll(io.LimitReader(r.Body, limit+1))
		if int64(len(p.source)) > limit {
			return &ipc.Error{Code: ipc.CodeTooLarge, Message: "the document is too large"}
		}
		if err != nil {
			return err
		}
		if p.static {
			return nil
		}
		p.body = io.NopCloser(bytes.NewReader(p.source))
	}
	p.flags = p.policies.Sandbox()
	if p.flags&csp.SandboxOrigin != 0 {
		p.origin = "null"
	}
	p.topSite, p.tls = fetch.Site(p.url), p.url.Protocol() == "https:"
	p.describe()
	return nil
}

// documentRequest asks for a document. source is the one that wants it, or nil
// for bobo. policy replaces its referrer policy unless it is empty.
func documentRequest(source *Page, u *url.URL, n ipc.Navigation, policy fetch.ReferrerPolicy) fetch.Request {
	r := fetch.Request{URL: u, Mode: fetch.Navigate, Destination: "document", GuardRedirects: true,
		Header: http.Header{"Accept": {"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"}}}
	if source == nil {
		return r
	}
	r.Origin = source.origin
	r.InitiatorAddressSpace = source.space
	r.Referrer = source.base()
	r.ReferrerPolicy = cmp.Or(policy, source.policy)
	r.TopLevelSite = fetch.Site(u)
	r.CrossSite = fetch.Site(source.base()) != r.TopLevelSite
	r.Method = n.Method
	if n.Method == "POST" {
		r.Header.Set("Content-Type", n.ContentType)
		r.Body = bytes.NewReader(n.Body)
		r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(n.Body)), nil }
	}
	return r
}

// received records the head of a document.
func (p *Page) received(r *fetch.Response, req fetch.Request) error {
	p.policy = fetch.ParseReferrerPolicy(r.Header.Values("Referrer-Policy"))
	p.body, p.status = r.Body, r.Status
	p.url, p.origin, p.space = r.URL, r.URL.Origin(), r.AddressSpace
	p.opened = parseOpenerPolicy(r.Header.Get("Cross-Origin-Opener-Policy"))
	p.content = ipc.LoadParams{URL: p.url.Href(), ContentType: r.Header.Get("Content-Type")}
	p.content.Referrer = req.Referer(r.URL)
	if len(p.content.ContentType) > maxField {
		p.content.ContentType = ""
	}
	size := 0
	for _, v := range r.Header.Values("Content-Security-Policy") {
		if size += len(v); size > maxPolicy {
			return &ipc.Error{Code: ipc.CodeBadURL, Message: "the content security policy is too long"}
		}
		p.policies = append(p.policies, csp.Parse(v)...)
		p.content.Policies = append(p.content.Policies, v)
	}
	return nil
}

const (
	maxField  = 1 << 10
	maxPolicy = 64 << 10
	maxHTML   = 128 << 20 // of a serialized document
)

// send gives the document to the process. It must not wait for what the process
// says about that.
func (p *Page) send() {
	var body io.Reader
	if p.body != nil {
		body = p.body
	}
	b, err := p.conn.Call(p.ctx, ipc.Load, p.content, body, nil)
	if b != nil {
		b.Close()
	}
	if p.body != nil {
		p.body.Close()
	}
	var e *ipc.Error
	// The page may have removed the frame in the meantime.
	if errors.As(err, &e) && p.process.has(p) {
		p.fail(ipc.CodeProtocol, "it did not take the document")
	}
}

// Settle waits until the document has loaded and did not change for a time, or
// until ctx ends. Its answer comes from the page.
func (p *Page) Settle(ctx context.Context, quiet time.Duration) (ipc.Settled, error) {
	timeout := p.b.config.Limits.Eval
	if at, ok := ctx.Deadline(); ok {
		timeout = max(time.Until(at), time.Millisecond)
	}
	var s ipc.Settled
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout+p.b.config.Limits.Answer)
	defer cancel()
	_, err := p.ask(call, ipc.Settle, ipc.SettleParams{Quiet: quiet.Milliseconds(), Timeout: max(timeout.Milliseconds(), 1)}, &s)
	return s, err
}

// Document is a serialized document.
type Document struct {
	URL, Title, ContentType, HTML string
	Status                        int // 0 for about:blank
}

// Document returns the document as it is now.
func (p *Page) Document(ctx context.Context, o ipc.DocumentParams) (*Document, error) {
	call, cancel := context.WithTimeout(ctx, p.b.config.Limits.Eval)
	defer cancel()
	var info ipc.DocumentInfo
	body, err := p.ask(call, ipc.Document, o, &info)
	if err != nil {
		return nil, err
	}
	d := &Document{URL: p.url.Href(), Title: clean(info.Title), ContentType: clean(info.ContentType), Status: p.status}
	// The process may name another address of its origin only.
	if u, err := url.Parse(info.URL, nil); err == nil && p.origin != "null" && u.Origin() == p.origin {
		d.URL = u.Href()
	}
	if body != nil {
		defer body.Close()
		b, err := io.ReadAll(io.LimitReader(body, maxHTML+1))
		if err != nil {
			return nil, p.why(err)
		}
		if len(b) > maxHTML {
			return nil, &ipc.Error{Code: ipc.CodeTooLarge, Message: "the document is too large"}
		}
		d.HTML = strings.ToValidUTF8(string(b), "\ufffd")
	}
	return d, nil
}

func (p *Page) ask(ctx context.Context, method string, params, result any) (*ipc.Body, error) {
	body, err := p.conn.Call(ctx, method, params, nil, result)
	return body, p.why(err)
}

// why replaces an error of the connection by why the page is gone.
func (p *Page) why(err error) error {
	if err == nil {
		return nil
	}
	select {
	case <-p.done:
	case <-p.conn.Done():
		<-p.done
	default:
		return err
	}
	return p.reason
}

// cookies is the context of document.cookie.
func (p *Page) cookies() fetch.CookieContext {
	return fetch.CookieContext{TopLevelSite: p.topSite, CrossSite: p.foreign, Method: "GET"}
}

// secure tells whether the page is a secure context.
func (p *Page) secure() bool {
	return !p.insecure && (p.base().Protocol() == "https:" || p.space == fetch.AddressLoopback)
}

var errRequest = &ipc.Error{Code: "fetch", Message: "the request is not valid"}

// request makes a request from what the process chose, which is what a script
// may choose. All that says who asks comes from p.
func (p *Page) request(params json.RawMessage) (fetch.Request, bool, error) {
	var a ipc.FetchParams
	if err := ipc.Decode(params, &a); err != nil {
		return fetch.Request{}, false, err // also for a field like "origin"
	}
	if !slices.Contains([]string{"", "cors", "same-origin", "no-cors"}, a.Mode) {
		return fetch.Request{}, false, ipc.Violationf("fetch with the mode %.40q", a.Mode)
	}
	if !slices.Contains([]string{"", "script", "json", "style", "image", "font", "video"}, a.Destination) {
		return fetch.Request{}, false, ipc.Violationf("fetch for %.40q", a.Destination)
	}
	if a.Destination == "image" || a.Destination == "font" || a.Destination == "video" {
		if !p.b.config.AllowHeavyResources || a.Method != "" || a.Keepalive || a.Integrity != "" || len(a.Headers) > 0 {
			return fetch.Request{}, false, errRequest
		}
	}
	u, err := url.Parse(a.URL, p.base())
	if err != nil {
		return fetch.Request{}, false, errRequest
	}
	r := fetch.Request{
		URL: u, Method: a.Method, Header: map[string][]string{},
		Mode: fetch.Mode(a.Mode), Credentials: fetch.Credentials(a.Credentials), Cache: fetch.CacheMode(a.Cache),
		Redirect: fetch.Redirect(a.Redirect), ReferrerPolicy: cmp.Or(fetch.ReferrerPolicy(a.ReferrerPolicy), p.policy), Integrity: a.Integrity,
		Initiator: "fetch", Destination: fetch.Destination(a.Destination), OpaqueBody: a.Destination == "script" || a.Destination == "style" || a.Destination == "image",
		Allow: func(u *url.URL, redirected bool) bool {
			destination := a.Destination
			if p.worker != nil && (destination == "script" || destination == "json") {
				destination = "worker-script"
			}
			return p.policies.Allows(csp.Request{URL: u, Self: p.base(), Destination: destination, Nonce: a.Nonce,
				ParserInserted: a.ParserInserted, Redirected: redirected})
		},

		Origin: p.origin, InitiatorAddressSpace: p.space, SecureContext: p.tls,
		Referrer: p.base(), TopLevelSite: p.topSite, CrossSite: p.foreign,
	}
	if a.Referrer != nil {
		switch *a.Referrer {
		case "about:client":
		case "":
			r.Referrer = nil
		default:
			r.Referrer, err = url.Parse(*a.Referrer, nil)
			if err != nil || r.Referrer.Protocol() != "http:" && r.Referrer.Protocol() != "https:" || r.Referrer.Origin() != p.origin {
				r.Referrer = p.base()
			}
		}
	}
	if p.worker != nil {
		if p.origin == "null" {
			r.Credentials = fetch.Omit
		}
		if a.Destination == "script" || a.Destination == "json" {
			if a.Mode != "cors" && (a.Mode != "no-cors" || a.Destination != "script") {
				return fetch.Request{}, false, errRequest
			}
			r.RequireScript = a.Destination == "script"
			r.OpaqueBody = a.Mode == "no-cors"
		}
		a.Keepalive = false
	}
	for _, h := range a.Headers {
		if !fetch.ForbiddenHeader(h[0], h[1]) {
			r.Header.Add(h[0], h[1])
		}
	}
	return r, a.Keepalive, nil
}

func (p *Page) fetch(ctx context.Context, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	r, keepalive, err := p.request(params)
	if err != nil {
		return nil, nil, err
	}
	// The page may use the login that the user gave for its document.
	ctx = p.login(ctx)
	if p.worker != nil && p.origin == "null" {
		ctx = context.WithValue(ctx, quietKey{}, "")
	}
	if keepalive {
		return p.keepalive(ctx, r, body)
	}
	if _, ok := body.(*ipc.Body); ok {
		start, err := io.ReadAll(io.LimitReader(body, maxReplay+1))
		if err != nil {
			return nil, nil, err
		}
		if len(start) <= maxReplay {
			r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(start)), nil }
			r.Body = bytes.NewReader(start)
		} else {
			r.Body = io.MultiReader(bytes.NewReader(start), body)
		}
	}
	return p.respond(ctx, r)(p.b.config.Client.Do(ctx, r))
}

// login marks a context as of a request that may use a login which the user
// gave for the document, without asking for one.
func (p *Page) login(ctx context.Context) context.Context {
	return context.WithValue(context.WithValue(ctx, tabKey{}, p.tab), quietKey{}, p.origin)
}

// respond gives what a process gets of a response.
func (p *Page) respond(ctx context.Context, r fetch.Request) func(*fetch.Response, error) (any, io.ReadCloser, error) {
	return func(res *fetch.Response, err error) (any, io.ReadCloser, error) {
		return p.result(ctx, r, res, err)
	}
}

func (p *Page) result(ctx context.Context, r fetch.Request, res *fetch.Response, err error) (any, io.ReadCloser, error) {
	if err != nil {
		p.refused(err)
		if errors.Is(err, fetch.ErrRequest) {
			return nil, nil, errRequest
		}
		// The process must not learn why, as that would tell it about the
		// network. The user may.
		if ctx.Err() == nil {
			p.say("error", r.URL.Href()+": "+err.Error())
		}
		return nil, nil, &ipc.Error{Code: "fetch", Message: "network error"}
	}
	out := ipc.FetchResult{Status: res.Status, StatusText: res.StatusText, Type: string(res.Type), Redirected: res.Redirected}
	if res.URL != nil {
		out.URL = res.URL.Serialize(true)
	}
	for name, values := range res.Header {
		for _, v := range values {
			out.Headers = append(out.Headers, [2]string{name, v})
		}
	}
	return out, res.Body, nil
}
