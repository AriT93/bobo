package browser

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/fetch"
	cdio "github.com/chromedp/cdproto/io"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagedoc"
)

type streamNavigation struct {
	ctx       context.Context
	request   atomic.Pointer[fetch.EventRequestPaused]
	receiving atomic.Bool
	result    chan streamResponse
}

type streamResponse struct {
	kind   docs.Kind
	media  string
	url    string
	status int
	body   []byte
	err    error
}

func (b *Browser) streamPause(e *fetch.EventRequestPaused, params *fetch.ContinueRequestParams) bool {
	nav := b.streamNav.Load()
	if nav == nil || e.Request == nil || e.ResourceType != network.ResourceTypeDocument ||
		string(e.FrameID) != string(chromedp.FromContext(b.tab).Target.TargetID) ||
		engine.Origin(e.Request.URL) == "" {
		return false
	}
	if e.ResponseStatusCode == 0 && e.ResponseErrorReason == "" {
		nav.request.Store(e)
		intercept := true
		params.InterceptResponse = &intercept
		return false
	}
	req := nav.request.Load()
	if req == nil || !b.sameRequest(req, e) ||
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
	if kind != docs.PDF && kind != docs.EPUB && kind != docs.Image {
		// The extension decides only for binary documents; an image name
		// served as HTML stays a page.
		if ext := docs.ByExtension(e.Request.URL); ext == docs.PDF || ext == docs.EPUB {
			kind = ext
		}
	}
	if kind != docs.PDF && kind != docs.EPUB && kind != docs.Image {
		return false
	}
	if !nav.receiving.CompareAndSwap(false, true) {
		return false
	}
	body, err := b.readStreamResponse(nav.ctx, e, kind)
	nav.result <- streamResponse{kind: kind, media: mimeType, url: e.Request.URL, status: int(e.ResponseStatusCode), body: body, err: err}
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

func (b *Browser) sameRequest(req, resp *fetch.EventRequestPaused) bool {
	// Lightpanda assigns a new interception ID at the response stage.
	if b.lightpanda {
		return req.NetworkID != "" && req.NetworkID == resp.NetworkID
	}
	return req.RequestID == resp.RequestID
}

func (b *Browser) readStreamResponse(ctx context.Context, e *fetch.EventRequestPaused, kind docs.Kind) ([]byte, error) {
	for _, h := range e.ResponseHeaders {
		if strings.EqualFold(h.Name, "Content-Length") {
			if n, _ := strconv.ParseInt(h.Value, 10, 64); n > docs.MaxSize(kind) {
				return nil, pagedoc.TooLarge(kind)
			}
		}
	}
	if b.lightpanda {
		res, err := chromedp.Call(ctx, fetch.GetResponseBody, fetch.GetResponseBodyParams{RequestID: e.RequestID})
		if err != nil {
			return nil, fmt.Errorf("read %s response: %w", kind, err)
		}
		if int64(len(res.Body)) > docs.MaxSize(kind) {
			return nil, pagedoc.TooLarge(kind)
		}
		return res.Body, nil
	}
	stream, err := chromedp.Call(ctx, fetch.TakeResponseBodyAsStream, fetch.TakeResponseBodyAsStreamParams{RequestID: e.RequestID})
	if err != nil {
		return nil, fmt.Errorf("open %s response stream: %w", kind, err)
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
			return nil, fmt.Errorf("read %s response: %w", kind, err)
		}
		if int64(body.Len()+len(chunk.Data)) > docs.MaxSize(kind) {
			return nil, pagedoc.TooLarge(kind)
		}
		body.Write(chunk.Data)
		if chunk.EOF {
			return body.Bytes(), nil
		}
	}
}
