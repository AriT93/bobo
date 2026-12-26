package httpengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/opclock"
)

const (
	// maxAuthAttempts bounds prompts for one rejected request.
	maxAuthAttempts = 10
	// maxRefresh bounds meta refresh hops. A longer delay than
	// maxRefreshDelay leaves the page on screen.
	maxRefresh      = 5
	maxRefreshDelay = 5 * time.Second
	defaultTimeout  = 30 * time.Second
)

// navigation is one top-level load.
type navigation struct {
	url         *url.URL
	method      string
	body        []byte
	contentType string
	// from is the document that started the load. Nil: the user did.
	from  *document
	fresh bool
	// user and password come from the URL and answer a challenge from
	// its own origin only.
	user, password string
	userinfo       bool
}

func userNavigation(raw string) (*navigation, error) {
	u, err := url.Parse(raw, nil)
	if err != nil {
		return nil, errors.New("load page: invalid URL")
	}
	switch u.Protocol() {
	case "http:", "https:", "data:", "about:":
	case "file:":
		if name, err := neturl.PathUnescape(u.Pathname()); err == nil && filepath.Separator == '/' {
			if info, err := os.Stat(name); err != nil {
				return nil, fmt.Errorf("load file: %w", err)
			} else if !info.Mode().IsRegular() {
				return nil, errors.New("load file: the http engine reads regular files only")
			}
		}
	default:
		return nil, fmt.Errorf("load page: the http engine cannot open %s URLs", u.Protocol())
	}
	nav := &navigation{url: u, method: "GET"}
	if u.Username() != "" || u.Password() != "" {
		nav.userinfo = true
		nav.user, _ = neturl.PathUnescape(u.Username())
		nav.password, _ = neturl.PathUnescape(u.Password())
		u.SetUsername("")
		u.SetPassword("")
	}
	return nav, nil
}

func isHTTP(u *url.URL) bool { return u.Protocol() == "http:" || u.Protocol() == "https:" }

// navigate loads nav and follows meta refreshes. timeout bounds the whole
// operation, not counting authentication prompts.
func (s *Session) navigate(ctx context.Context, nav *navigation, timeout time.Duration) (*document, error) {
	start := time.Now()
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	runCtx, cancel := context.WithCancelCause(s.ctx)
	defer cancel(nil)
	stop := context.AfterFunc(ctx, func() { cancel(context.Canceled) })
	defer stop()
	clock := opclock.New(timeout, func() { cancel(context.DeadlineExceeded) })
	defer clock.Stop()

	doc, err := s.fetchDocument(runCtx, clock, nav, start, timeout)
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	if err != nil {
		return nil, err
	}
	for hop := 0; hop < maxRefresh; hop++ {
		next := doc.refreshTarget()
		if next == nil {
			break
		}
		after, err := s.fetchDocument(runCtx, clock, &navigation{url: next, method: "GET", from: doc}, start, timeout)
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if err != nil {
			// Keep the page that asked. A refusal was reported.
			break
		}
		doc = after
	}
	return doc, nil
}

func (s *Session) fetchDocument(ctx context.Context, clock *opclock.Clock, nav *navigation, start time.Time, timeout time.Duration) (*document, error) {
	s.sh.mu.Lock()
	grants := slices.Clone(s.sh.grants)
	s.sh.mu.Unlock()
	agent := s.opts.UserAgent
	if agent == "" {
		agent = userAgent
	}
	client := fetch.New(fetch.Config{
		UserAgent: agent,
		Headers: http.Header{
			"Accept":          {"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"},
			"Accept-Language": {"en-US,en;q=0.9"},
		},
		Jar:           s.sh.jar,
		LocalAccess:   grants,
		Proxy:         s.sh.proxy,
		MaxBody:       max(docs.MaxSize(docs.PDF), docs.MaxSize(docs.EPUB), maxHTML),
		HeaderTimeout: timeout,
		AuthAttempts:  maxAuthAttempts,
		Authenticate:  s.authenticate(clock, nav),
	})
	req := fetch.Request{URL: nav.url, Method: nav.method, Mode: fetch.Navigate, Destination: "document", GuardRedirects: true}
	if nav.fresh {
		req.Cache = fetch.Reload
	}
	if d := nav.from; d == nil {
		req.AllowFile = true
	} else {
		// A page started this load: its origin and address space decide
		// what it may reach, and which cookies go with it.
		req.Origin = d.origin
		req.InitiatorAddressSpace = d.space
		req.Referrer, req.ReferrerPolicy = d.url, d.referrerPolicy
		req.TopLevelSite = fetch.Site(nav.url)
		req.CrossSite = fetch.Site(d.url) != req.TopLevelSite
	}
	if nav.body != nil {
		body := nav.body
		req.Body = bytes.NewReader(body)
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		req.Header = http.Header{"Content-Type": {nav.contentType}}
	}
	if nav.method != "GET" || nav.userinfo {
		s.private.Store(true)
	}
	res, err := client.Do(ctx, req)
	if err != nil {
		var local *fetch.LocalError
		switch {
		case errors.As(err, &local):
			s.reportLocal(local.Origin)
			return nil, fmt.Errorf("blocked: %s may not reach this computer or the local network", local.Origin)
		case context.Cause(ctx) != nil:
			return nil, fmt.Errorf("load page: %w", context.Cause(ctx))
		case isHTTP(nav.url):
			// The origin only: a query can hold form text.
			return nil, fmt.Errorf("load %s: %w", nav.url.Origin(), err)
		}
		return nil, fmt.Errorf("load page: %w", err)
	}
	defer res.Body.Close()
	return s.readDocument(ctx, res, nav, start)
}

// reportLocal tells the caller, once per origin, that a page was refused.
func (s *Session) reportLocal(origin string) {
	origin = engine.Origin(origin)
	s.sh.mu.Lock()
	seen := s.sh.reported[origin]
	s.sh.reported[origin] = true
	s.sh.mu.Unlock()
	if origin != "" && !seen && s.opts.OnEvent != nil {
		s.opts.OnEvent(engine.Event{Kind: engine.EventLocalAccess, URL: origin, TabID: s.opts.TabID})
	}
}

// authenticate answers challenges to a top-level load. Credentials are kept
// per origin, so they are never offered to another one.
func (s *Session) authenticate(clock *opclock.Clock, nav *navigation) fetch.AuthFunc {
	return func(ctx context.Context, origin, realm, scheme string) (string, string, bool) {
		key := strings.ToLower(origin)
		retry := fetch.AuthAttempt(ctx) > 0
		s.sh.mu.Lock()
		if retry {
			delete(s.sh.creds, key) // the server refused what we sent
		}
		saved, ok := s.sh.creds[key]
		s.sh.mu.Unlock()
		if ok {
			return saved.Username, saved.Password, true
		}
		if !retry && nav.userinfo && origin == nav.url.Origin() {
			return nav.user, nav.password, true
		}
		if s.opts.Auth == nil {
			return "", "", false
		}
		clock.Pause()
		answer := s.opts.Auth(ctx, engine.AuthChallenge{TabID: s.opts.TabID, Origin: origin, Realm: realm, Scheme: scheme, Retry: retry})
		clock.Resume()
		if answer.Cancel {
			return "", "", false
		}
		s.sh.mu.Lock()
		s.sh.creds[key] = answer
		s.sh.private = true
		s.sh.mu.Unlock()
		return answer.Username, answer.Password, true
	}
}

// bodyError hides transport detail and keeps the reason.
func bodyError(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	return fmt.Errorf("read page: %w", err)
}
