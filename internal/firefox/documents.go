package firefox

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagedoc"
)

func metadata(p *engine.Page, n bidi.NetworkEvent) {
	p.HTTPStatus = n.Response.Status
	p.ResponseHeaders = map[string]string{}
	for _, h := range n.Response.Headers {
		key := http.CanonicalHeaderKey(h.Name)
		switch key {
		case "Set-Cookie", "Set-Cookie2", "Authorization", "Proxy-Authorization":
			continue
		}
		value, err := h.Value.Bytes()
		if err != nil {
			continue
		}
		if v := p.ResponseHeaders[key]; v != "" {
			p.ResponseHeaders[key] = v + ", " + string(value)
		} else {
			p.ResponseHeaders[key] = string(value)
		}
	}
	for _, directive := range strings.Split(p.ResponseHeaders["Cache-Control"], ",") {
		if strings.EqualFold(strings.TrimSpace(strings.SplitN(directive, "=", 2)[0]), "no-store") {
			p.CacheExcluded = true
		}
	}
}

func (t *tab) convert(ctx context.Context, p *engine.Page) (*engine.Page, error) {
	t.host.mu.Lock()
	n := t.response
	t.host.mu.Unlock()
	if n.Request.Request == "" {
		return p, nil
	}
	metadata(p, n)
	if p.HTTPStatus == 304 {
		return p, nil
	}
	kind := documentKind(n)
	mime := header(n, "Content-Type")
	data, err := t.GetData(ctx, bidi.DataRequest{Request: n.Request.Request, Collector: t.collector, DataType: "response", Disown: true})
	var body []byte
	if err == nil {
		body, err = data.Bytes()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if kind == docs.Image || kind == docs.PDF || kind == docs.EPUB {
			return nil, errors.New("Firefox did not retain the document body")
		}
		if kind == docs.HTML {
			return p, nil
		}
		var text string
		if err := t.value(ctx, `document.querySelector("body > pre")?.textContent ?? document.body?.innerText ?? ""`, &text); err != nil {
			return nil, err
		}
		body = []byte(text)
	} else if kind != docs.Image {
		pagedoc.CopyServed(p, p, body)
	}
	if kind == docs.PDF || kind == docs.EPUB {
		mime = "application/" + kind.String()
		if kind == docs.EPUB {
			mime = "application/epub+zip"
		}
	}
	return pagedoc.ConvertResponse(ctx, p, n.Request.URL, mime, body, t.docOptions())
}

// Firefox cancels a denied download before its collector gets the body.
// Only retry an identified document GET, with the original request's
// cookies and authorization, and never forward them across a redirect.
func (t *tab) download(ctx context.Context, start time.Time) (*engine.Page, error) {
	t.host.mu.Lock()
	n := t.response
	t.host.mu.Unlock()
	kind := documentKind(n)
	if kind == docs.HTML || !docs.Registered(kind) || n.Request.Method != "GET" || n.Response.Status != 200 || engine.Origin(n.Request.URL) == "" {
		return nil, errDownload
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.Request.URL, nil)
	if err != nil {
		return nil, errDownload
	}
	for _, h := range n.Request.Headers {
		switch strings.ToLower(h.Name) {
		case "user-agent", "accept", "accept-language", "authorization", "cookie", "referer":
			v, err := h.Value.Bytes()
			if err != nil {
				return nil, errDownload
			}
			req.Header.Add(h.Name, string(v))
		}
	}
	if req.Header.Get("Cookie") == "" {
		for _, cookie := range n.Request.Cookies {
			v, err := cookie.Value.Bytes()
			if err != nil {
				return nil, errDownload
			}
			req.AddCookie(&http.Cookie{Name: cookie.Name, Value: string(v)})
		}
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errDownload
	}
	defer resp.Body.Close()
	mime := resp.Header.Get("Content-Type")
	if resp.StatusCode != 200 || docs.Detect(n.Request.URL, mime) != kind {
		return nil, errDownload
	}
	maxSize := docs.MaxSize(kind)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxSize {
		return nil, pagedoc.TooLarge(kind)
	}
	p := &engine.Page{URL: n.Request.URL, Elapsed: time.Since(start), FetchedAt: time.Now().UTC(), CacheExcluded: t.Private()}
	metadata(p, n)
	if kind != docs.Image {
		pagedoc.CopyServed(p, p, body)
	}
	return pagedoc.ConvertResponse(ctx, p, p.URL, mime, body, t.docOptions())
}
