// Package httpengine is the "http" engine: it fetches pages with
// engine/fetch and parses them in Go. It runs no JavaScript and needs no
// browser.
package httpengine

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/AriT93/bobo/internal/engine"
)

// userAgent is sent unless Options.UserAgent is set. It does not claim to be
// a browser that runs scripts.
const userAgent = "Mozilla/5.0 (compatible; bobo)"

// Backend is the "http" engine.
func Backend() engine.Backend {
	return engine.Backend{
		Name:      "http",
		UserAgent: userAgent,
		Open: func(opts engine.Options) (engine.Session, error) {
			s, err := New(opts)
			if err != nil {
				return nil, err // not s: a nil *Session is a non-nil Session
			}
			return s, nil
		},
		Start: func(opts engine.Options) (engine.Engine, error) {
			return &Host{opts: opts}, nil
		},
		ResolveProfile:    ResolveProfile,
		CheckProfileInUse: CheckProfileInUse,
	}
}

// Host hands out isolated sessions for the warm server. There is no process
// to keep, so warm only means the server is running.
type Host struct {
	opts   engine.Options
	closed atomic.Bool
}

// NewSession opens a session with its own cookies and credentials.
func (h *Host) NewSession(opts engine.Options) (engine.Session, error) {
	if h.closed.Load() {
		return nil, errors.New("http engine is closed")
	}
	opts.ProfileDir = ""
	if opts.UserAgent == "" {
		opts.UserAgent = h.opts.UserAgent
	}
	s, err := New(opts)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// Alive reports whether Close has not been called.
func (h *Host) Alive() bool { return !h.closed.Load() }

// Close stops the host.
func (h *Host) Close() { h.closed.Store(true) }

var (
	_ engine.Engine      = (*Host)(nil)
	_ engine.Session     = (*Session)(nil)
	_ engine.Tabs        = (*Session)(nil)
	_ engine.Forms       = (*Session)(nil)
	_ engine.LocalAccess = (*Session)(nil)
	_ engine.PDFLayout   = (*Session)(nil)
)

var errClosed = errors.New("session is closed")

// alive returns errClosed once ctx, the session's context, has ended.
func alive(ctx context.Context) error {
	if ctx.Err() != nil {
		return errClosed
	}
	return nil
}
