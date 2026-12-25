package browser

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/fetch"
	cdio "github.com/chromedp/cdproto/io"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/pdf"
)

type documentNavigation struct {
	ctx       context.Context
	request   atomic.Pointer[fetch.EventRequestPaused]
	receiving atomic.Bool
	result    chan documentResponse
}

type documentResponse struct {
	kind   docs.Kind
	media  string
	url    string
	status int
	body   []byte
	err    error
}

func loadLocalPDF(ctx context.Context, u *url.URL, opts docs.Options, start time.Time) (*Page, error) {
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return nil, fmt.Errorf("PDF file URL must refer to a local path")
	}
	name := filepath.FromSlash(u.Path)
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("PDF input is not a regular file")
	}
	if info.Size() > pdf.MaxBytes {
		return nil, pdf.ErrTooLarge
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return convertPDF(ctx, u, file, opts, start, 0)
}

func convertPDF(ctx context.Context, u *url.URL, body io.Reader, opts docs.Options, start time.Time, status int) (*Page, error) {
	content, info, err := docs.LoadStream(ctx, docs.PDF, body, u, opts)
	if err != nil {
		return nil, err
	}
	if info.Meta.Title == "" {
		info.Meta.Title = path.Base(u.Path)
	}
	end := time.Now()
	return &Page{
		URL: u.String(), Title: info.Meta.Title, HTML: content, Doc: info,
		HTTPStatus: status, Settled: true, Elapsed: end.Sub(start), FetchedAt: end.UTC(),
	}, nil
}

func (b *Browser) documentPause(e *fetch.EventRequestPaused, params *fetch.ContinueRequestParams) bool {
	nav := b.documentNav.Load()
	if nav == nil || e.Request == nil || e.ResourceType != network.ResourceTypeDocument ||
		string(e.FrameID) != string(chromedp.FromContext(b.tab).Target.TargetID) ||
		normOrigin(e.Request.URL) == "" {
		return false
	}
	if e.ResponseStatusCode == 0 && e.ResponseErrorReason == "" {
		nav.request.Store(e)
		intercept := true
		params.InterceptResponse = &intercept
		return false
	}
	req := nav.request.Load()
	if req == nil || req.RequestID != e.RequestID ||
		e.ResponseStatusCode < 200 || e.ResponseStatusCode >= 300 ||
		e.ResponseStatusCode == http.StatusNoContent || e.ResponseStatusCode == http.StatusResetContent {
		return false
	}
	var mimeType string
	for _, h := range e.ResponseHeaders {
		if strings.EqualFold(h.Name, "Content-Type") {
			mimeType = h.Value
			break
		}
	}
	kind := docs.Detect(e.Request.URL, mimeType)
	if kind != docs.Image && docs.ByExtension(e.Request.URL) == docs.PDF {
		kind = docs.PDF
	}
	if kind != docs.PDF && kind != docs.Image {
		return false
	}
	if !nav.receiving.CompareAndSwap(false, true) {
		return false
	}
	body, err := b.readDocumentResponse(nav.ctx, e, kind)
	nav.result <- documentResponse{kind: kind, media: mimeType, url: e.Request.URL, status: int(e.ResponseStatusCode), body: body, err: err}
	if err != nil {
		_, _ = chromedp.Call(b.tab, fetch.FailRequest, fetch.FailRequestParams{
			RequestID: e.RequestID, ErrorReason: network.ErrorReasonAborted,
		})
		return true
	}

	// Chromium keeps the navigation and its cookies. The in-memory document goes to
	// the converter, while an inert document keeps the tab out of download mode.
	headers := []*fetch.HeaderEntry{
		{Name: "Content-Type", Value: "text/html; charset=utf-8"},
		{Name: "Cache-Control", Value: "no-store"},
	}
	for _, h := range e.ResponseHeaders {
		if strings.EqualFold(h.Name, "Set-Cookie") {
			headers = append(headers, h)
		}
	}
	_, _ = chromedp.Call(b.tab, fetch.FulfillRequest, fetch.FulfillRequestParams{
		RequestID: e.RequestID, ResponseCode: http.StatusOK, ResponseHeaders: headers,
		Body: []byte("<!doctype html>"),
	})
	return true
}

func (b *Browser) readDocumentResponse(ctx context.Context, e *fetch.EventRequestPaused, kind docs.Kind) ([]byte, error) {
	limit := docs.MaxSize(kind)
	tooLarge := ErrTooLarge
	if kind == docs.PDF {
		tooLarge = pdf.ErrTooLarge
	}
	for _, h := range e.ResponseHeaders {
		if strings.EqualFold(h.Name, "Content-Length") {
			if n, _ := strconv.ParseInt(h.Value, 10, 64); n > limit {
				return nil, tooLarge
			}
		}
	}
	stream, err := chromedp.Call(ctx, fetch.TakeResponseBodyAsStream, fetch.TakeResponseBodyAsStreamParams{RequestID: e.RequestID})
	if err != nil {
		return nil, fmt.Errorf("open document response stream: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(b.tab, time.Second)
		defer cancel()
		_, _ = chromedp.Call(closeCtx, cdio.Close, cdio.CloseParams{Handle: stream.Stream})
	}()
	var body bytes.Buffer
	for {
		chunk, err := chromedp.Call(ctx, cdio.Read, cdio.ReadParams{Handle: stream.Stream, Size: 256 << 10})
		if err != nil {
			return nil, fmt.Errorf("read document response: %w", err)
		}
		if int64(body.Len()+len(chunk.Data)) > limit {
			return nil, tooLarge
		}
		body.Write(chunk.Data)
		if chunk.EOF {
			return body.Bytes(), nil
		}
	}
}
