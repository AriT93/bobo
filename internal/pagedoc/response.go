package pagedoc

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
)

// Response converts the body of a main document response when it is a
// Markdown, Org, feed or other registered document. p is the page the engine
// captured; its URL, status, timing and served fields carry over. p is
// returned as is when the response is a web page. rawURL and mime are the
// response's.
func Response(ctx context.Context, p *engine.Page, rawURL, mime string, body []byte, opts docs.Options) (*engine.Page, error) {
	kind := docs.DetectResponse(rawURL, mime, body)
	if kind == docs.HTML || !docs.Registered(kind) {
		return p, nil
	}
	if kind == docs.Feed {
		conv, _, err := FeedResponse(rawURL, mime, body)
		if err != nil {
			return nil, err
		}
		carry(conv, p)
		CopyServed(conv, p, body)
		return conv, nil
	}
	if int64(len(body)) > docs.MaxSize(kind) {
		return nil, fmt.Errorf("%w (over %d MiB)", ErrTooLarge, docs.MaxSize(kind)>>20)
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return nil, err
	}
	var conv *engine.Page
	if kind == docs.Image {
		conv, err = Image(body, u, mime)
	} else if kind == docs.PDF || kind == docs.EPUB {
		conv, err = ConvertStream(ctx, kind, u, bytes.NewReader(body), opts, time.Now(), p.HTTPStatus)
	} else {
		conv, err = Convert(kind, body, u)
	}
	if err != nil {
		return nil, err
	}
	carry(conv, p)
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	return conv, nil
}

func carry(conv, p *engine.Page) {
	conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
	conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
}

// FeedResponse converts a response that is a feed. ok is false otherwise.
func FeedResponse(rawURL, mimeType string, body []byte) (*engine.Page, bool, error) {
	if docs.DetectResponse(rawURL, mimeType, body) != docs.Feed {
		return nil, false, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, true, err
	}
	p, err := Convert(docs.Feed, body, u)
	return p, true, err
}

// MaxServed bounds Page.ServedSource.
const MaxServed = 2 << 20

// SetServed records body as the source the server sent, up to MaxServed.
func SetServed(p *engine.Page, body []byte) {
	if len(body) > MaxServed {
		p.ServedTruncated = true
		body = body[:MaxServed]
	}
	p.ServedSource, p.ServedCaptured = string(body), true
}

// CopyServed carries the served response onto a converted feed page. When
// the engine gave no body for the main response, the feed body read for
// conversion is the served source.
func CopyServed(conv, p *engine.Page, body []byte) {
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	if !conv.ServedCaptured {
		SetServed(conv, body)
	}
}
