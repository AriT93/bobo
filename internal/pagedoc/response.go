package pagedoc

import (
	"bytes"
	"context"
	"fmt"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"net/url"
	"time"
)

// ConvertResponse converts a main response and keeps the capture metadata.
func ConvertResponse(ctx context.Context, p *engine.Page, address, mime string, body []byte, opts docs.Options) (*engine.Page, error) {
	kind := docs.DetectResponse(address, mime, body)
	if kind == docs.HTML || !docs.Registered(kind) {
		return p, nil
	}
	if kind == docs.Feed {
		conv, _, err := ConvertFeedResponse(address, mime, body)
		if err != nil {
			return nil, err
		}
		conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
		conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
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
	conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
	conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	return conv, nil
}

func ConvertFeedResponse(rawURL, mimeType string, body []byte) (*engine.Page, bool, error) {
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

// CopyServed carries the served response onto a converted feed page. When
// Chrome gave no body for the main response, the feed body read for
// conversion is the served source.
func CopyServed(conv, p *engine.Page, body []byte) {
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
