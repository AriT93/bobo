package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
)

// maxReplay is the size of a request body that can be sent again after a
// redirect.
const maxReplay = 1 << 20

// load gets the document and records what later requests depend on.
func (p *Page) load(ctx context.Context, u *url.URL) error {
	p.url = u
	switch u.Protocol() {
	case "about:":
		return nil
	case "http:", "https:":
	default:
		return &ipc.Error{Code: ipc.CodeBadURL, Message: "only http, https and about pages"}
	}
	r, err := p.b.config.Client.Do(ctx, fetch.Request{URL: u, Mode: fetch.Navigate, Destination: "document", GuardRedirects: true})
	if err != nil {
		return err
	}
	r.Body.Close()
	p.url, p.origin, p.space = r.URL, r.URL.Origin(), r.AddressSpace
	return nil
}

// secure tells whether the page is a secure context.
func (p *Page) secure() bool {
	return p.url.Protocol() == "https:" || p.space == fetch.AddressLoopback
}

var errRequest = &ipc.Error{Code: "fetch", Message: "the request is not valid"}

// request makes a request from what the process chose, which is what a script
// may choose. All that says who asks comes from p.
func (p *Page) request(params json.RawMessage) (fetch.Request, error) {
	var a ipc.FetchParams
	if err := ipc.Decode(params, &a); err != nil {
		return fetch.Request{}, err // also for a field like "origin"
	}
	if !slices.Contains([]string{"", "cors", "same-origin", "no-cors"}, a.Mode) {
		return fetch.Request{}, ipc.Violationf("fetch with the mode %.40q", a.Mode)
	}
	u, err := url.Parse(a.URL, p.url)
	if err != nil {
		return fetch.Request{}, errRequest
	}
	r := fetch.Request{
		URL: u, Method: a.Method, Header: map[string][]string{},
		Mode: fetch.Mode(a.Mode), Credentials: fetch.Credentials(a.Credentials), Cache: fetch.CacheMode(a.Cache),
		Redirect: fetch.Redirect(a.Redirect), ReferrerPolicy: fetch.ReferrerPolicy(a.ReferrerPolicy), Integrity: a.Integrity,
		Initiator: "fetch",

		Origin: p.origin, InitiatorAddressSpace: p.space, SecureContext: p.secure(),
	}
	if p.origin != "null" {
		r.Referrer, r.TopLevelSite = p.url, fetch.Site(p.url)
	}
	for _, h := range a.Headers {
		if !fetch.ForbiddenHeader(h[0], h[1]) {
			r.Header.Add(h[0], h[1])
		}
	}
	return r, nil
}

func (p *Page) fetch(ctx context.Context, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	r, err := p.request(params)
	if err != nil {
		return nil, nil, err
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
	res, err := p.b.config.Client.Do(ctx, r)
	if err != nil {
		if errors.Is(err, fetch.ErrRequest) {
			return nil, nil, errRequest
		}
		// The process must not learn why, as that would tell it about the
		// network. The user may.
		if p.b.config.OnConsole != nil && ctx.Err() == nil {
			p.b.config.OnConsole(p, ipc.ConsoleMessage{Level: "error", Text: clean(r.URL.Href() + ": " + err.Error())})
		}
		return nil, nil, &ipc.Error{Code: "fetch", Message: "network error"}
	}
	out := ipc.FetchResult{Status: res.Status, Type: string(res.Type), Redirected: res.Redirected}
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
