// Package boboengine connects bobo to its separate engine program.
package boboengine

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engineproc"
	"github.com/AriT93/bobo/internal/httpengine"
	"github.com/AriT93/bobo/internal/opclock"
	"github.com/AriT93/bobo/internal/privatedir"
)

func Backend() engine.Backend {
	return engine.Backend{Name: "bobo", UserAgent: engine.UserAgent,
		ResolveProfile:    func(v string) (string, error) { return httpengine.ResolveCookieProfile(v, privatedir.BoboMarker) },
		CheckProfileInUse: httpengine.CheckProfileInUse,
		Open:              func(o engine.Options) (engine.Session, error) { return open(o.Version, o) },
		Start: func(o engine.Options) (engine.Engine, error) {
			return &host{version: o.Version, opts: o, roots: map[*Session]bool{}}, nil
		},
	}
}

type host struct {
	version string
	opts    engine.Options
	mu      sync.Mutex
	closed  bool
	roots   map[*Session]bool
}

func (h *host) Alive() bool { h.mu.Lock(); defer h.mu.Unlock(); return !h.closed }

func (h *host) NewSession(o engine.Options) (engine.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errClosed
	}
	o.ProfileDir = ""
	o.NoSandbox = h.opts.NoSandbox
	if o.ExecPath == "" {
		o.ExecPath = h.opts.ExecPath
	}
	if o.UserAgent == "" {
		o.UserAgent = h.opts.UserAgent
	}
	s, err := open(h.version, o)
	if err != nil {
		return nil, err
	}
	s.host = h
	h.roots[s] = true
	return s, nil
}

func (h *host) Close() {
	h.mu.Lock()
	h.closed = true
	roots := h.roots
	h.roots = nil
	h.mu.Unlock()
	for s := range roots {
		s.Close()
	}
}

var errClosed = errors.New("session is closed")

type shared struct {
	proc     *engineproc.Engine
	opts     engine.Options
	private  atomic.Bool
	mu       sync.Mutex
	reported map[string]bool
	creds    map[string]ipc.Credentials
	clocks   map[uint64]*opclock.Clock
	owners   map[*engineproc.Page]*Session
}
type Session struct {
	*shared
	host   *host
	root   bool
	id     uint64
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	page   *engineproc.Page
	static *engine.Page
	token  string
	last   string
	pdf    atomic.Bool

	// See popups.go.
	pop      popups
	inPopup  bool // the fields above are of the popup
	other    view // the opener then, or a hidden popup
	eventTab atomic.Uint64
}

func open(version string, o engine.Options) (*Session, error) {
	if version == "" {
		version = "dev"
	}
	if o.TabID == 0 {
		o.TabID = 1
	}
	sh := &shared{opts: o, reported: map[string]bool{}, creds: map[string]ipc.Credentials{}, clocks: map[uint64]*opclock.Clock{}, owners: map[*engineproc.Page]*Session{}}
	sh.private.Store(o.ProfileDir != "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := engineproc.Start(ctx, engineproc.Options{Version: version, Path: o.ExecPath, Stderr: o.Log,
		BrokerOptions: ipc.BrokerOptions{AllowHeavyResources: o.AllowHeavyResources, Profile: o.ProfileDir, UserAgent: o.UserAgent, LocalAccess: o.LocalAccess},
		Auth:          sh.auth, Local: sh.local, Popup: sh.popup, AppLink: func(m ipc.AppLink) {
			if o.OnEvent != nil {
				o.OnEvent(engine.Event{Kind: engine.EventAppLink, URL: m.URL, TabID: m.Tab})
			}
		}})
	if err != nil {
		// Another bobo may have taken the profile since the check for it.
		if o.ProfileDir != "" {
			if owner, _ := httpengine.CheckProfileInUse(o.ProfileDir); owner != nil {
				return nil, owner
			}
		}
		return nil, err
	}
	sh.proc = p
	s := sh.tab(o.TabID)
	s.root = true
	return s, nil
}

func (sh *shared) tab(id uint64) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{shared: sh, id: id, ctx: ctx, cancel: cancel}
	s.eventTab.Store(id)
	s.pdf.Store(sh.opts.Documents.PDFLayout)
	return s
}

func (s *Session) NewTab(id uint64) (engine.Session, error) {
	if s.ctx.Err() != nil {
		return nil, errClosed
	}
	return s.tab(id), nil
}

func (s *Session) Close() {
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.root {
		s.closePopup()
	}
	if s.root {
		s.proc.Close()
		if s.host != nil {
			s.host.mu.Lock()
			delete(s.host.roots, s)
			s.host.mu.Unlock()
		}
	} else {
		if s.page != nil {
			s.disown(s.page)
			s.page.Close(context.Background())
		}
		s.proc.CloseTab(s.id)
	}
	s.page = nil
	s.static = nil
}

func (s *Session) Private() bool { return s.private.Load() }

func (s *Session) SetPDFLayout(on bool) { s.pdf.Store(on) }

func (s *Session) AllowLocalAccess(origin string) error {
	o := engine.Origin(origin)
	if o == "" {
		return errors.New("not an http(s) origin")
	}
	return s.proc.Grant(s.ctx, o)
}

func (sh *shared) local(a ipc.LocalBlock) {
	sh.mu.Lock()
	seen := sh.reported[a.Origin]
	sh.reported[a.Origin] = true
	sh.mu.Unlock()
	if !seen && sh.opts.OnEvent != nil {
		sh.opts.OnEvent(engine.Event{Kind: engine.EventLocalAccess, URL: a.Origin, TabID: a.Tab})
	}
}

func (sh *shared) auth(ctx context.Context, a ipc.Challenge) ipc.Credentials {
	if a.Blocked {
		if sh.opts.AuthBlocked != nil {
			sh.opts.AuthBlocked(engine.AuthChallenge{TabID: a.Tab, Origin: a.Origin, Realm: a.Realm, Scheme: a.Scheme, Retry: a.Retry})
		}
		return ipc.Credentials{Cancel: true}
	}
	sh.mu.Lock()
	if a.Retry && !a.Quiet {
		delete(sh.creds, a.Origin)
	}
	saved, ok := sh.creds[a.Origin]
	clock := sh.clocks[a.Tab]
	sh.mu.Unlock()
	if ok && !(a.Quiet && a.Retry) {
		return saved
	}
	if a.Quiet || sh.opts.Auth == nil {
		return ipc.Credentials{Cancel: true}
	}
	clock.Pause()
	defer clock.Resume()
	res := sh.opts.Auth(ctx, engine.AuthChallenge{TabID: a.Tab, Origin: a.Origin, Realm: a.Realm, Scheme: a.Scheme, Retry: a.Retry})
	answer := ipc.Credentials{Username: res.Username, Password: res.Password, Cancel: res.Cancel}
	if !res.Cancel && ctx.Err() == nil {
		sh.private.Store(true)
		sh.mu.Lock()
		sh.creds[a.Origin] = answer
		sh.mu.Unlock()
	}
	return answer
}
