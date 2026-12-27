package httpengine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagedoc"
)

// maxHTML bounds a page or other text response.
const maxHTML = 32 << 20

// document is one loaded response. Session.mu guards it once it is shown.
type document struct {
	page engine.Page // what every capture carries
	// root is the parsed DOM. Nil: page.HTML is fixed, as for a converted
	// document.
	root           *html.Node
	url, base      *url.URL
	origin         string
	token          string // identifies this document to FillField
	space          fetch.AddressSpace
	referrerPolicy fetch.ReferrerPolicy
	encoding       string // the page charset, for form submission
	refresh        string // Refresh response header

	idx    *index // see index()
	nextID int
	ids    map[*html.Node]string
	nodes  map[string]*html.Node
	state  map[*html.Node]*control // edits to controls
}

func staticDocument(p *engine.Page) *document {
	d := &document{page: *p, origin: "null", token: token()}
	d.url, _ = url.Parse(p.URL, nil)
	if d.url != nil {
		d.origin = d.url.Origin()
	}
	d.base = d.url
	return d
}

func blankDocument() *document {
	d := staticDocument(&engine.Page{URL: "about:blank", HTML: "<html><head></head><body></body></html>", Settled: true})
	d.origin = "null"
	return d
}

func token() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func SafeHeaders(src http.Header) map[string]string {
	out := make(map[string]string)
	for k, v := range src {
		switch strings.ToLower(k) {
		case "set-cookie", "set-cookie2", "authorization", "proxy-authorization":
		default:
			out[k] = strings.Join(v, "\n")
		}
	}
	return out
}

func NoStore(h http.Header) bool {
	for _, v := range h.Values("Cache-Control") {
		for _, directive := range strings.Split(v, ",") {
			name, _, _ := strings.Cut(directive, "=")
			if strings.EqualFold(strings.TrimSpace(name), "no-store") {
				return true
			}
		}
	}
	return false
}

// readDocument turns a response into a document, converting it as the
// Chrome engine does.
func (s *Session) readDocument(ctx context.Context, res *fetch.Response, nav *navigation, start time.Time) (*document, error) {
	page := engine.Page{URL: res.URL.Href(), Settled: true,
		CacheExcluded: s.Private() || nav.userinfo || NoStore(res.Header)}
	if isHTTP(res.URL) {
		page.HTTPStatus, page.ResponseHeaders = res.Status, SafeHeaders(res.Header)
	}
	contentType, media := res.Header.Get("Content-Type"), res.MIME
	if media == "" {
		media, _, _ = mime.ParseMediaType(contentType)
	}
	opts := s.opts.Documents
	opts.PDFLayout = s.pdfLayout.Load()

	kind := docs.Detect(page.URL, media)
	if ext := docs.ByExtension(page.URL); ext == docs.PDF || ext == docs.EPUB {
		kind = ext
	}
	ok := page.HTTPStatus == 0 || page.HTTPStatus >= 200 && page.HTTPStatus < 300
	if ok && (kind == docs.PDF || kind == docs.EPUB || kind == docs.Image) {
		return s.readBinary(ctx, res, page, kind, contentType, opts, start)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxHTML+1))
	if len(body) > maxHTML {
		return nil, fmt.Errorf("%w (over %d MiB)", pagedoc.ErrTooLarge, maxHTML>>20)
	}
	if err != nil {
		// A load that timed out may still have produced a usable page.
		if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) || len(body) == 0 {
			return nil, bodyError(ctx, err)
		}
		page.Settled = false
	}
	text, encoding := decode(body, contentType)
	if page.HTTPStatus != http.StatusNotModified {
		pagedoc.SetServed(&page, []byte(text))
	}

	markup := text
	switch {
	case media == "text/html" || media == "application/xhtml+xml" || media == "":
	case textual(media) || docs.Registered(docs.DetectResponse(page.URL, media, []byte(text))):
		markup = "<pre>\n" + stdhtml.EscapeString(text) + "</pre>"
	default:
		return nil, fmt.Errorf("the http engine cannot show %q content", media)
	}
	root, err := html.ParseWithOptions(strings.NewReader(markup), html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, fmt.Errorf("parse page: %w", err)
	}

	d := &document{page: page, root: root, url: res.URL, origin: res.URL.Origin(), token: token(),
		space: res.AddressSpace, encoding: encoding, refresh: res.Header.Get("Refresh")}
	d.page.NeedsScript = needsScript(root)
	prepare(root)
	d.base = baseURL(root, d.url)
	d.referrerPolicy = referrerPolicy(res.Header.Values("Referrer-Policy"), root)
	d.page.Title = title(root)
	d.page.Elapsed = time.Since(start)
	d.page.FetchedAt = time.Now().UTC()

	if (kind == docs.HTML || !docs.Registered(kind)) && !docs.NeedsResponseBody(page.URL, media) {
		return d, nil
	}
	p := d.page
	conv, err := pagedoc.Response(ctx, &p, p.URL, media, []byte(text), opts)
	if err != nil {
		return nil, err
	}
	if conv == &p {
		return d, nil
	}
	c := staticDocument(conv)
	c.space = d.space
	return c, nil
}

func (s *Session) readBinary(ctx context.Context, res *fetch.Response, page engine.Page, kind docs.Kind, contentType string, opts docs.Options, start time.Time) (*document, error) {
	body, err := io.ReadAll(io.LimitReader(res.Body, docs.MaxSize(kind)+1))
	if int64(len(body)) > docs.MaxSize(kind) {
		return nil, pagedoc.TooLarge(kind)
	}
	if err != nil {
		return nil, bodyError(ctx, err)
	}
	u, err := res.URL.NetURL()
	if err != nil {
		return nil, fmt.Errorf("load page: %w", err)
	}
	var p *engine.Page
	if kind == docs.Image {
		p, err = pagedoc.Image(body, u, contentType)
	} else {
		if p, err = pagedoc.ConvertStream(ctx, kind, u, bytes.NewReader(body), opts, start, page.HTTPStatus); err == nil {
			pagedoc.SetServed(p, body)
		}
	}
	if err != nil {
		return nil, err
	}
	p.URL, p.HTTPStatus, p.ResponseHeaders, p.CacheExcluded = page.URL, page.HTTPStatus, page.ResponseHeaders, page.CacheExcluded
	p.Elapsed, p.FetchedAt = time.Since(start), time.Now().UTC()
	d := staticDocument(p)
	d.space = res.AddressSpace
	return d, nil
}

// decode converts body to UTF-8 and names the charset it was in.
func decode(body []byte, contentType string) (string, string) {
	enc, name, certain := charset.DetermineEncoding(body, contentType)
	// Undeclared UTF-8 whose first kilobyte is ASCII looks like Latin-1.
	if !certain && name == "windows-1252" && utf8.Valid(body) &&
		!bytes.Contains(bytes.ToLower(body[:min(len(body), 1024)]), []byte("charset")) &&
		!strings.Contains(strings.ToLower(contentType), "charset") {
		name = "utf-8"
	}
	if name != "utf-8" {
		if out, err := enc.NewDecoder().Bytes(body); err == nil {
			body = out
		}
	}
	return strings.ToValidUTF8(strings.TrimPrefix(string(body), "\ufeff"), "\ufffd"), name
}

func textual(media string) bool {
	switch media {
	case "application/json", "application/xml", "application/javascript", "application/yaml", "application/toml":
		return true
	}
	return strings.HasPrefix(media, "text/") || strings.HasSuffix(media, "+json") || strings.HasSuffix(media, "+xml")
}

// matches reports whether an element matches sel.
func (d *document) matches(sel cascadia.SelectorGroup) bool {
	root := d.root
	if root == nil {
		var err error
		if root, err = html.Parse(strings.NewReader(d.page.HTML)); err != nil {
			return false
		}
	}
	return cascadia.Query(root, sel) != nil
}

// capture renders the document with the edits made to its controls.
// Password values are left out, as are other credential values.
func (d *document) capture() *engine.Page {
	p := d.page
	if d.root == nil {
		return &p
	}
	p.Fields = d.fields()
	clone := d.snapshotTree()
	var b strings.Builder
	for n := clone.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == html.ElementNode && n.DataAtom == atom.Html {
			if err := html.Render(&b, n); err != nil {
				b.Reset()
			}
		}
	}
	p.HTML = b.String()
	return &p
}

func ConvertResponse(ctx context.Context, res *fetch.Response, opts docs.Options) (*engine.Page, error) {
	s := &Session{sh: &shared{}, opts: engine.Options{Documents: opts}}
	s.pdfLayout.Store(opts.PDFLayout)
	d, err := s.readDocument(ctx, res, &navigation{}, time.Now())
	if err != nil {
		return nil, err
	}
	return d.capture(), nil
}
