package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"git.turetzky.org/ari/bobo/internal/docs"
)

// ErrTooLarge marks a document over docs.MaxSize.
var ErrTooLarge = errors.New("document too large")

// LocalDocument reads a file:// URL whose extension names a document type
// with a converter and converts it without Chromium. ok
// is false when the URL is not such a file; then Chromium loads it.
func LocalDocument(rawURL string) (*Page, bool, error) {
	return LocalDocumentWithOptions(context.Background(), rawURL, docs.Options{})
}

// LocalDocumentWithOptions also supplies cancellation and converter options.
func LocalDocumentWithOptions(ctx context.Context, rawURL string, opts docs.Options) (p *Page, ok bool, err error) {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Path == "" {
		return nil, false, nil
	}
	kind := docs.ByExtension(u.Path)
	if kind == docs.HTML || !docs.Registered(kind) {
		return nil, false, nil
	}
	start := time.Now()
	u.Fragment = ""
	if kind == docs.PDF {
		p, err := loadLocalPDF(ctx, u, opts, start)
		return p, true, err
	}
	f, err := os.Open(filepath.FromSlash(u.Path))
	if err != nil {
		return nil, true, err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.IsDir() {
		return nil, false, nil
	}
	body, err := readCapped(f, docs.MaxSize(kind))
	if err != nil {
		return nil, true, fmt.Errorf("%s: %w", u.Path, err)
	}
	p, err = convertPage(kind, body, u)
	if err != nil {
		return nil, true, err
	}
	p.Elapsed = time.Since(start)
	return p, true, nil
}

func readCapped(r io.Reader, max int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, fmt.Errorf("%w (over %d MiB)", ErrTooLarge, max>>20)
	}
	return body, nil
}

// convertPage converts a document body into a Page for the reader.
func convertPage(kind docs.Kind, body []byte, u *url.URL) (*Page, error) {
	html, info, err := docs.Load(kind, body, u)
	if err != nil {
		return nil, fmt.Errorf("convert %s: %w", kind, err)
	}
	return &Page{URL: u.String(), Title: info.Meta.Title, HTML: html, Doc: info, Settled: true}, nil
}

// mainResponse is the last main-frame document response of a navigation.
type mainResponse struct {
	id   network.RequestID
	url  string
	mime string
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
	if kind == docs.HTML || !docs.Registered(kind) {
		return p, nil
	}
	bctx, cancel := context.WithTimeout(b.tab, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	res, err := chromedp.Call(bctx, network.GetResponseBody, network.GetResponseBodyParams{RequestID: resp.id})
	body := res.Body
	if (err != nil || len(body) == 0) && kind != docs.PDF {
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
	if int64(len(body)) > docs.MaxSize(kind) {
		return nil, fmt.Errorf("%w (over %d MiB)", ErrTooLarge, docs.MaxSize(kind)>>20)
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return nil, err
	}
	var conv *Page
	if kind == docs.PDF {
		conv, err = convertPDF(ctx, u, bytes.NewReader(body), b.documents, time.Now(), p.HTTPStatus)
	} else {
		conv, err = convertPage(kind, body, u)
	}
	if err != nil {
		return nil, err
	}
	conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
	conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
	return conv, nil
}

// ConvertSource rebuilds the page for a Markdown, Org or source document from its
// source text, as the disk cache stores it.
func ConvertSource(kind docs.Kind, source []byte, rawURL string) (*Page, error) {
	if kind != docs.Markdown && kind != docs.Org && kind != docs.Source {
		return nil, fmt.Errorf("cannot rebuild a %s document from source", kind)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	return convertPage(kind, source, u)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
