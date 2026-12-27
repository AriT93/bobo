package broker

import (
	"bytes"
	"context"
	"io"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
)

// The bounds of requests that may outlive their page, as sendBeacon makes them.
const (
	maxKeepalive     = 64 << 10 // bytes of a body
	maxKeepalives    = 16       // of one page at a time
	allKeepalives    = 64       // of all pages
	keepaliveTimeout = 30 * time.Second
)

// keepalive does a request that goes on when the page is gone. It still ends
// when the page gives it up itself, or with the broker.
func (p *Page) keepalive(ctx context.Context, r fetch.Request, body io.Reader) (any, io.ReadCloser, error) {
	// The whole body is read while the process is there.
	data, err := io.ReadAll(io.LimitReader(body, maxKeepalive+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxKeepalive {
		return nil, nil, errRequest
	}
	if len(data) > 0 {
		r.Body = bytes.NewReader(data)
		r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	}
	if p.kept.Add(1) > maxKeepalives {
		p.kept.Add(-1)
		return nil, nil, errRequest
	}
	select {
	case p.b.keep <- struct{}{}:
	default:
		p.kept.Add(-1)
		return nil, nil, errRequest
	}
	k, cancel := context.WithTimeout(p.login(p.b.ctx), keepaliveTimeout)
	done := func() {
		cancel()
		p.kept.Add(-1)
		<-p.b.keep
	}
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-p.conn.Done(): // the page is gone, so go on
		default:
			cancel()
		}
	})
	v, stream, err := p.respond(ctx, r)(p.b.config.Client.Do(k, r))
	if err != nil || stream == nil {
		stop()
		done()
		return v, stream, err
	}
	return v, &finisher{stream, func() { stop(); done() }}, nil
}

// finisher calls done when a body is closed.
type finisher struct {
	io.ReadCloser
	done func()
}

func (f *finisher) Close() error {
	err := f.ReadCloser.Close()
	if f.done != nil {
		f.done()
		f.done = nil
	}
	return err
}
