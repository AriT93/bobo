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

func (h *host) owner(id string) *tab {
	for f := h.frames[id]; f != nil; f = h.frames[id] {
		id = f.parent
	}
	return h.tabs[id]
}

func (h *host) network(method string, n bidi.NetworkEvent) {
	t := h.owner(n.Context)
	main := t != nil && n.Context == t.id && n.Navigation != "" && n.Navigation == t.nav && n.Request.Destination == "document"
	if t != nil && (method == bidi.FetchError || method == bidi.ResponseStarted && !redirect(n.Response.Status) && n.Response.Status != 401) {
		delete(t.requests, n.Request.Request)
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
					t.pending = n.Request.URL
				}
				if f := h.frames[n.Context]; f != nil && f.nav == n.Navigation && n.Navigation != "" {
					f.pending = n.Request.URL
				}
			}
			if main {
				t.response = n
				if kind := documentKind(n); kind != docs.HTML {
					if length, _ := strconv.ParseInt(header(n.Response.Headers, "Content-Length"), 10, 64); length > docs.MaxSize(kind) {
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

func header(list []bidi.Header, key string) string {
	for _, h := range list {
		if strings.EqualFold(h.Name, key) {
			v, _ := h.Value.Bytes()
			return string(v)
		}
	}
	return ""
}

func documentKind(n bidi.NetworkEvent) docs.Kind {
	kind := docs.Detect(n.Request.URL, header(n.Response.Headers, "Content-Type"))
	if ext := docs.ByExtension(n.Request.URL); ext == docs.PDF || ext == docs.EPUB {
		return ext
	}
	return kind
}

// Firefox checks the target address space, including DNS aliases and
// WebSockets. Its parent check can miss a public frame in a local page
// or a public redirect. BiDi exposes URLs, so bobo checks the committed
// documents and every redirect. A DNS name cannot gain authority by
// resolving it again after the page has loaded.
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

func (t *tab) access(raw string) fetch.AddressSpace {
	if t.allows(engine.Origin(raw)) {
		return fetch.AddressLoopback
	}
	return addressSpace(raw)
}

func (t *tab) authority(d document) fetch.AddressSpace {
	space := t.access(d.origin)
	if d.pending != "" && !opaque(d.pending) {
		space = min(space, t.access(strings.TrimPrefix(d.pending, "blob:")))
	}
	return space
}

// A new frame holds its parent's blank document until it commits.
func (t *tab) frameAuthority(f *frame) fetch.AddressSpace {
	if f.committed {
		return t.authority(f.document)
	}
	parent := t.authority(t.document)
	if p := t.host.frames[f.parent]; p != nil {
		parent = t.frameAuthority(p)
	}
	if f.pending != "" && !opaque(f.pending) {
		parent = min(parent, t.access(strings.TrimPrefix(f.pending, "blob:")))
	}
	return parent
}

// The requests of a new document can arrive before Firefox reports its commit.
// The referrer names the document that made a request, and a script cannot set
// it to another origin. So only it can show that the new document is asking.
func (d *document) arrived(n bidi.NetworkEvent) bool {
	origin := engine.Origin(d.pending)
	return origin != "" && origin == engine.Origin(header(n.Request.Headers, "Referer"))
}

// BiDi tells us where a navigation is going, not which frame started it.
// Firefox 162 lets a frame of another origin navigate the top only after a
// click in that frame, so the top document decides. Older ones tie that to
// other settings or lack it. There all documents in the tab must allow it.
func (t *tab) initiator(n bidi.NetworkEvent, main bool) (string, fetch.AddressSpace) {
	if n.Context == t.id {
		if !main && t.arrived(n) {
			return engine.Origin(t.pending), t.access(t.pending)
		}
		space := t.authority(t.document)
		if main {
			space = t.access(t.origin)
			if t.parent != nil && !t.committed {
				space = t.parent.authority(t.parent.document)
			}
			if !t.host.framebusting {
				for id, f := range t.host.frames {
					if t.host.owner(id) == t {
						space = min(space, t.frameAuthority(f))
					}
				}
			}
		}
		return t.origin, space
	}
	f := t.host.frames[n.Context]
	if f == nil {
		return "", fetch.AddressUnknown
	}
	if n.Request.Destination != "iframe" && n.Request.Destination != "frame" {
		if f.arrived(n) {
			return engine.Origin(f.pending), t.access(f.pending)
		}
		return f.origin, t.frameAuthority(f)
	}
	parent, space := t.document, t.authority(t.document)
	if parent.arrived(n) {
		parent.origin, space = engine.Origin(parent.pending), t.access(parent.pending)
	}
	if p := t.host.frames[f.parent]; p != nil {
		parent, space = p.document, t.frameAuthority(p)
	}
	if !f.committed {
		return parent.origin, space
	}
	return f.origin, min(space, t.access(f.origin))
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
	origin, space := t.initiator(n, main)
	if t.insecurePost(n, origin) {
		if main {
			t.failure = errInsecureForm
			t.loading = false
			t.signal()
		}
		return true
	}
	direct := main && t.direct && n.RedirectCount == 0 && dest == t.directOrigin
	if main {
		t.direct = false
	}
	need := addressSpace(n.Request.URL)
	if need == fetch.AddressPublic && localHost(n.Request.URL) {
		need = fetch.AddressLocal
	}
	// A typed URL starts its own chain. Firefox repeats the same request
	// after a 401. Only that exact retry can reuse the original authority.
	if direct {
		space = need
	} else if main && t.response.Response.Status == 401 && t.response.Request.Request == n.Request.Request && t.response.Request.URL == n.Request.URL {
		space = t.requests[n.Request.Request]
	} else if n.RedirectCount > 0 {
		space = t.requests[n.Request.Request]
	}
	if direct || need < fetch.AddressLocal || space >= need {
		if t.requests == nil {
			t.requests = map[string]fetch.AddressSpace{}
		}
		t.requests[n.Request.Request] = min(space, t.access(n.Request.URL))
		return false
	}
	if origin != "" && !t.reported[origin] {
		t.reported[origin] = true
		t.emit(engine.EventLocalAccess, origin, nil)
	}
	return true
}

// A navigation that is not a GET carries a form, also after a 307 redirect.
func (t *tab) insecurePost(n bidi.NetworkEvent, origin string) bool {
	if n.Navigation == "" || n.Request.Method == "GET" || n.Request.Method == "HEAD" {
		return false
	}
	if t.parent != nil && origin == "" {
		origin = t.parent.origin
	}
	return engine.Scheme(origin) == "https" && engine.Scheme(n.Request.URL) == "http" &&
		addressSpace(n.Request.URL) != fetch.AddressLoopback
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
