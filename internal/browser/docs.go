package browser

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/pagedoc"
)

// mainResponse is the last main-frame document response of a navigation.
type mainResponse struct {
	id      network.RequestID
	url     string
	mime    string
	status  int
	headers map[string]string
}

func safeHeaders(src network.Headers) map[string]string {
	out := make(map[string]string)
	for k, v := range src {
		key := strings.ToLower(k)
		if key == "set-cookie" || key == "set-cookie2" || key == "authorization" || key == "proxy-authorization" {
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

func (b *Browser) captureServedSource(ctx context.Context, p *Page) {
	r := b.nav.response()
	if r.id == "" {
		return
	}
	p.HTTPStatus, p.ResponseHeaders = r.status, r.headers
	for k, v := range r.headers {
		if strings.EqualFold(k, "Cache-Control") {
			for _, directive := range strings.Split(fmt.Sprint(v), ",") {
				if strings.EqualFold(strings.TrimSpace(strings.SplitN(directive, "=", 2)[0]), "no-store") {
					p.CacheExcluded = true
				}
			}
		}
	}
	if r.status == 304 || docs.Detect(r.url, r.mime) == docs.Image {
		return
	}
	c, cancel := context.WithTimeout(b.tab, 5*time.Second)
	stop := context.AfterFunc(ctx, cancel)
	defer func() { stop(); cancel() }()
	res, err := chromedp.Call(c, network.GetResponseBody, network.GetResponseBodyParams{RequestID: r.id})
	if err == nil {
		body := res.Body
		if len(body) > 2<<20 {
			p.ServedTruncated = true
			body = body[:2<<20]
		}
		p.ServedSource = string(body)
		p.ServedCaptured = true
	}
}

func (n *navState) setResponse(r mainResponse) {
	n.mu.Lock()
	n.resp = r
	n.mu.Unlock()
}

func (n *navState) response() mainResponse {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.resp
}

// convertDocument replaces a captured page with its converted document
// when the main response is Markdown, Org or another registered type
// (by MIME type, or by extension for text/plain). The body comes from
// Network.getResponseBody, so cookies, the profile and basic auth applied
// to the request. Headless Chromium shows text/* responses as a <pre>
// document; when the body is no longer available that text is used.
func (b *Browser) convertDocument(ctx context.Context, p *Page) (*Page, error) {
	resp := b.nav.response()
	if resp.id == "" {
		return p, nil
	}
	kind := docs.Detect(firstNonEmpty(resp.url, p.URL), resp.mime)
	inspect := docs.NeedsResponseBody(firstNonEmpty(resp.url, p.URL), resp.mime)
	if (kind == docs.HTML || !docs.Registered(kind)) && !inspect {
		return p, nil
	}
	bctx, cancel := context.WithTimeout(b.tab, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	res, err := chromedp.Call(bctx, network.GetResponseBody, network.GetResponseBodyParams{RequestID: resp.id})
	body := res.Body
	if (err != nil || len(body) == 0) && kind != docs.PDF && kind != docs.EPUB {
		text, terr := chromedp.Run(bctx, chromedp.Evaluate[string](`(() => { const pre = document.querySelector("body > pre"); return pre ? pre.textContent : (document.body ? document.body.innerText : "") })()`))
		if terr == nil {
			body, err = []byte(text), nil
		}
	}
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	if err != nil {
		return nil, fmt.Errorf("read %s body: %w", kind, err)
	}
	kind = docs.DetectResponse(firstNonEmpty(resp.url, p.URL), resp.mime, body)
	if kind == docs.HTML || !docs.Registered(kind) {
		return p, nil
	}
	if kind == docs.Feed {
		conv, _, err := convertFeedResponse(firstNonEmpty(resp.url, p.URL), resp.mime, body)
		if err != nil {
			return nil, err
		}
		conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
		conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
		copyServed(conv, p, body)
		return conv, nil
	}
	if int64(len(body)) > docs.MaxSize(kind) {
		return nil, fmt.Errorf("%w (over %d MiB)", pagedoc.ErrTooLarge, docs.MaxSize(kind)>>20)
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return nil, err
	}
	var conv *Page
	if kind == docs.Image {
		conv, err = pagedoc.Image(body, u, resp.mime)
	} else if kind == docs.PDF || kind == docs.EPUB {
		conv, err = pagedoc.ConvertStream(ctx, kind, u, bytes.NewReader(body), b.docOptions(), time.Now(), p.HTTPStatus)
	} else {
		conv, err = pagedoc.Convert(kind, body, u)
	}
	if err != nil {
		return nil, err
	}
	conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
	conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	return conv, nil
}

func convertFeedResponse(rawURL, mimeType string, body []byte) (*Page, bool, error) {
	if docs.DetectResponse(rawURL, mimeType, body) != docs.Feed {
		return nil, false, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, true, err
	}
	p, err := pagedoc.Convert(docs.Feed, body, u)
	return p, true, err
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// copyServed carries the served response onto a converted feed page. When
// Chrome gave no body for the main response, the feed body read for
// conversion is the served source.
func copyServed(conv, p *Page, body []byte) {
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	if conv.ServedCaptured {
		return
	}
	if len(body) > 2<<20 {
		conv.ServedTruncated = true
		body = body[:2<<20]
	}
	conv.ServedSource, conv.ServedCaptured = string(body), true
}
