package fetch

import (
	"context"
	"io"
	"sync"
	"time"
)

// Bodies that are held in memory: those whose integrity is checked, and those
// recorded for the cache. A page chooses how many of them there are at once.
const (
	maxIntegrityBody = 32 << 20
	maxBuffered      = 256 << 20
	maxSiteBuffered  = 96 << 20
	bufferIdle       = 30 * time.Second
)

// budget counts the bytes in memory, in all and by top-level site, so that one
// site cannot use up what the others need.
type budget struct {
	mu    sync.Mutex
	total int64
	sites map[string]int64
}

func (b *budget) take(site string, n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.total+n > maxBuffered || b.sites[site]+n > maxSiteBuffered {
		return false
	}
	if b.sites == nil {
		b.sites = map[string]int64{}
	}
	b.total += n
	b.sites[site] += n
	return true
}

func (b *budget) give(site string, n int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total -= n
	if b.sites[site] -= n; b.sites[site] <= 0 {
		delete(b.sites, site)
	}
}

// buffer reads a body into memory. The bytes count until the returned function
// is called. A server that stops sending does not hold them for long.
func (c *Client) buffer(ctx context.Context, site string, body io.ReadCloser) ([]byte, func(), error) {
	defer body.Close()
	idle := time.AfterFunc(bufferIdle, func() { body.Close() })
	defer idle.Stop()
	var held int64
	release := sync.OnceFunc(func() { c.buffered.give(site, held) })
	var data []byte
	for {
		if len(data) == cap(data) {
			// Growing copies, so both slices count while it lasts.
			size := min(max(2*int64(cap(data)), 32<<10), maxIntegrityBody+1)
			if int64(len(data)) > maxIntegrityBody || !c.buffered.take(site, size) {
				release()
				return nil, nil, ErrTooLarge
			}
			grown := make([]byte, len(data), size)
			copy(grown, data)
			c.buffered.give(site, held)
			data, held = grown, size
		}
		n, err := body.Read(data[len(data):cap(data)])
		data = data[:len(data)+n]
		if n > 0 {
			idle.Reset(bufferIdle)
		}
		if err == io.EOF && len(data) <= maxIntegrityBody {
			return data, release, nil
		}
		if err != nil && err != io.EOF {
			release()
			return nil, nil, failure(ctx, err)
		}
	}
}

// releasing gives the bytes of a buffered body back when it is read or closed.
type releasing struct {
	io.Reader
	release func()
}

func (r *releasing) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil {
		r.Close()
	}
	return n, err
}

func (r *releasing) Close() error {
	r.release()
	return nil
}
