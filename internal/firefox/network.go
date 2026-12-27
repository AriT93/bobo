package firefox

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/opclock"
	"github.com/AriT93/bobo/internal/pagedoc"
)

func (h *host) network(method string, n bidi.NetworkEvent) {
	t := h.tabs[n.Context]
	main := t != nil && n.Navigation != "" && n.Navigation == t.nav && n.Request.Destination == "document"
	if t == nil {
		for id := h.frames[n.Context]; id != ""; id = h.frames[id] {
			if t = h.tabs[id]; t != nil {
				break
			}
		}
	}
	if n.IsBlocked {
		switch method {
		case bidi.AuthRequired:
			if t != nil {
				go t.authenticate(n, main, t.tabID, t.clock, t.operation)
				return
			}
			go h.ContinueWithAuth(h.ctx, bidi.Auth{Request: n.Request.Request, Action: "cancel"})
		case bidi.BeforeRequestSent:
			if t == nil || t.block(n, main) {
				go h.FailRequest(h.ctx, n.Request.Request)
				return
			}
			if main && n.Request.Method != "GET" {
				t.private.Store(true)
			}
			go t.resume(n, main)
		case bidi.ResponseStarted:
			if t != nil && n.Response.Status >= 200 && !redirect(n.Response.Status) {
				if main {
					t.origin = engine.Origin(n.Request.URL)
				}
				if n.Request.Destination == "iframe" || n.Request.Destination == "frame" {
					h.origins[n.Context] = engine.Origin(n.Request.URL)
				}
			}
			if main {
				t.response = n
				if kind := documentKind(n); kind != docs.HTML {
					if length, _ := strconv.ParseInt(header(n, "Content-Length"), 10, 64); length > docs.MaxSize(kind) {
						t.failure = pagedoc.TooLarge(kind)
						t.loading = false
						t.signal()
						go h.FailRequest(h.ctx, n.Request.Request)
						return
					}
				}
			}
			go h.ContinueResponse(h.ctx, bidi.ContinueResponseOptions{ResponseOptions: bidi.ResponseOptions{Request: n.Request.Request}})
		}
		return
	}
	if !main {
		return
	}
	switch method {
	case bidi.ResponseCompleted:
		if redirect(n.Response.Status) {
			return
		}
		t.response = n
	case bidi.FetchError:
		if t.failure == nil {
			t.failure = errors.New("request failed in Firefox")
		}
		t.loading = false
	}
	t.signal()
}

func redirect(status int) bool { return status >= 300 && status < 400 && status != 304 }

func header(n bidi.NetworkEvent, key string) string {
	for _, h := range n.Response.Headers {
		if strings.EqualFold(h.Name, key) {
			v, _ := h.Value.Bytes()
			return string(v)
		}
	}
	return ""
}

func documentKind(n bidi.NetworkEvent) docs.Kind {
	kind := docs.Detect(n.Request.URL, header(n, "Content-Type"))
	if ext := docs.ByExtension(n.Request.URL); ext == docs.PDF || ext == docs.EPUB {
		return ext
	}
	return kind
}

// Firefox checks the connected address, including DNS aliases and WebSockets.
// BiDi does not expose that address. Only literal addresses and localhost
// names can give a document local access. Never resolve a name again to
// decide what a document may reach: the answer may have changed.
func addressSpace(raw string) fetch.AddressSpace {
	u, err := url.Parse(raw)
	if err != nil {
		return fetch.AddressUnknown
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fetch.AddressLoopback
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fetch.AddressPublic
	}
	return fetch.AddressSpaceOf(ip)
}

func localHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return strings.HasSuffix(host, ".local") || addressSpace(raw) >= fetch.AddressLocal
}

func (t *tab) allows(origin string) bool {
	if origin == "" {
		return false
	}
	t.group.mu.Lock()
	defer t.group.mu.Unlock()
	if t.allowed[origin] {
		return true
	}
	for _, p := range t.opts.LocalAccess {
		if engine.MatchOrigin(p, origin) {
			return true
		}
	}
	return false
}

func (t *tab) block(n bidi.NetworkEvent, main bool) bool {
	if !t.opts.AllowHeavyResources {
		switch n.Request.Destination {
		case "image", "audio", "video", "font", "track":
			return true
		}
	}
	dest := engine.Origin(n.Request.URL)
	if dest == "" {
		return true
	}
	u, _ := url.Parse(n.Request.URL)
	if u.User != nil {
		return true
	}
	if !localHost(n.Request.URL) {
		return false
	}
	if main && t.direct && n.RedirectCount == 0 && dest == t.directOrigin {
		return false
	}
	origin := t.origin
	if n.Context != t.id {
		// A frame starts with its parent's authority and then uses its own.
		origin = t.host.origins[n.Context]
		if n.Request.Destination == "iframe" || n.Request.Destination == "frame" {
			parent := t.host.frames[n.Context]
			if parent == t.id {
				origin = t.origin
			} else {
				origin = t.host.origins[parent]
			}
		}
	}
	need := addressSpace(n.Request.URL)
	if need == fetch.AddressPublic {
		// A .local name is a local target but confers no authority.
		need = fetch.AddressLocal
	}
	if addressSpace(origin) >= need || t.allows(origin) {
		return false
	}
	if origin != "" && !t.reported[origin] {
		t.reported[origin] = true
		t.emit(engine.EventLocalAccess, origin, nil)
	}
	return true
}

func (t *tab) resume(n bidi.NetworkEvent, main bool) {
	if main && t.allows(engine.Origin(n.Request.URL)) {
		if err := t.grant(engine.Origin(n.Request.URL)); err != nil {
			_ = t.FailRequest(t.ctx, n.Request.Request)
			return
		}
	}
	_ = t.ContinueRequest(t.ctx, bidi.ContinueRequestOptions{Request: n.Request.Request})
}

func (t *tab) grant(origin string) error {
	ctx, cancel := context.WithTimeout(t.ctx, 5*time.Second)
	defer cancel()
	for _, name := range []string{"loopback-network", "local-network"} {
		if err := t.Call(ctx, "permissions.setPermission", map[string]any{"descriptor": map[string]string{"name": name}, "state": "granted", "origin": origin, "userContext": t.user}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (t *tab) AllowLocalAccess(address string) error {
	origin := engine.Origin(address)
	if origin == "" {
		return errors.New("not an http(s) origin")
	}
	if err := t.grant(origin); err != nil {
		return err
	}
	t.group.mu.Lock()
	t.allowed[origin] = true
	t.group.mu.Unlock()
	return nil
}

func (t *tab) authenticate(n bidi.NetworkEvent, main bool, id uint64, clock *opclock.Clock, ctx context.Context) {
	req := n.Request.Request
	answer := bidi.Auth{Request: req, Action: "cancel"}
	defer func() { _ = t.ContinueWithAuth(t.ctx, answer) }()
	if t.opts.Auth == nil || len(n.Response.AuthChallenges) == 0 {
		return
	}
	challenge := n.Response.AuthChallenges[0]
	c := engine.AuthChallenge{TabID: id, Origin: engine.Origin(n.Response.URL), Scheme: strings.ToLower(challenge.Scheme), Realm: challenge.Realm, Proxy: n.Response.Status == 407}
	if !main || c.Proxy || n.Response.Status != 401 || c.Origin == "" || c.Origin != engine.Origin(n.Request.URL) {
		if t.opts.AuthBlocked != nil {
			t.opts.AuthBlocked(c)
		}
		return
	}
	g := t.group
	g.mu.Lock()
	c.Retry = g.answered[req]
	if c.Retry {
		delete(g.creds, c.Origin)
	}
	resp, ok := g.creds[c.Origin]
	g.mu.Unlock()
	if !ok {
		if ctx == nil {
			ctx = t.ctx
		}
		clock.Pause()
		resp = t.opts.Auth(ctx, c)
		clock.Resume()
		if ctx.Err() != nil || resp.Cancel {
			return
		}
	}
	g.mu.Lock()
	if len(g.answered) >= 512 {
		clear(g.answered)
	}
	g.answered[req] = true
	g.creds[c.Origin] = resp
	g.mu.Unlock()
	t.private.Store(true)
	answer.Action = "provideCredentials"
	answer.Credentials = &bidi.Credentials{Type: "password", Username: resp.Username, Password: resp.Password}
}
