// Package firefox drives headless Firefox over WebDriver BiDi.
package firefox

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/opclock"
	"github.com/AriT93/bobo/internal/privatedir"
)

func Backend() engine.Backend {
	return engine.Backend{
		Name:              "firefox",
		UserAgent:         "Mozilla/5.0 (X11; Linux x86_64; rv:162.0) Gecko/20100101 Firefox/162.0",
		Open:              open,
		Start:             start,
		ResolveProfile:    resolveProfile,
		CheckProfileInUse: bidi.CheckProfileInUse,
		VisibleLogin:      visibleLogin,
	}
}

func resolveProfile(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if path == "default" {
		var err error
		path, err = bidi.DefaultProfileDir()
		if err != nil {
			return "", err
		}
	}
	if err := privatedir.Ensure(path, "profile dir"); err != nil {
		return "", err
	}
	return path, nil
}

var (
	_ engine.Engine      = (*host)(nil)
	_ engine.Session     = (*tab)(nil)
	_ engine.Tabs        = (*tab)(nil)
	_ engine.Forms       = (*tab)(nil)
	_ engine.Waiter      = (*tab)(nil)
	_ engine.Popups      = (*tab)(nil)
	_ engine.LocalAccess = (*tab)(nil)
	_ engine.PDFLayout   = (*tab)(nil)
)

type host struct {
	*bidi.Client
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	tabs   map[string]*tab
	frames map[string]*frame
	opts   engine.Options
	// frames of another origin cannot navigate the top without a click in them
	framebusting bool
}

func start(opts engine.Options) (engine.Engine, error) {
	opts.ProfileDir = ""
	h, err := launch(opts)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func open(opts engine.Options) (engine.Session, error) {
	h, err := launch(opts)
	if err != nil {
		return nil, err
	}
	t, err := h.session(opts, true)
	if err != nil {
		h.Close()
		return nil, err
	}
	return t.sessionView(), nil
}

func launch(opts engine.Options) (*host, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c, err := bidi.LaunchFirefox(ctx, opts.ExecPath, opts.ProfileDir)
	if err != nil {
		return nil, err
	}
	lifetime, stop := context.WithCancel(context.Background())
	h := &host{Client: c, ctx: lifetime, cancel: stop, tabs: map[string]*tab{}, frames: map[string]*frame{}, opts: opts, framebusting: c.Version >= 162}
	if err = h.setup(ctx); err != nil {
		h.Close()
		return nil, err
	}
	return h, nil
}

func (h *host) setup(ctx context.Context) error {
	if err := denyDownloads(ctx, h.Client); err != nil {
		return err
	}
	methods := []string{bidi.ContextCreated, bidi.ContextDestroyed, bidi.NavigationStarted, bidi.NavigationCommitted, bidi.NavigationFailed, bidi.Load, bidi.HistoryUpdated, bidi.BeforeRequestSent, bidi.ResponseStarted, bidi.ResponseCompleted, bidi.FetchError, bidi.AuthRequired, "browsingContext.downloadWillBegin"}
	q := h.Listen(4096, methods...)
	if _, err := h.Subscribe(ctx, bidi.Subscription{Events: methods}); err != nil {
		return err
	}
	if _, err := h.AddIntercept(ctx, bidi.Intercept{Phases: []string{"beforeRequestSent", "authRequired", "responseStarted"}}); err != nil {
		return err
	}
	go h.events(q)
	return nil
}

func (h *host) Alive() bool {
	select {
	case <-h.Done():
		return false
	default:
		return h.ctx.Err() == nil
	}
}

func (h *host) Close() {
	h.cancel()
	_ = h.Client.Close()
}

func (h *host) NewSession(opts engine.Options) (engine.Session, error) {
	opts.ProfileDir = ""
	t, err := h.session(opts, false)
	if err != nil {
		return nil, err
	}
	return t.sessionView(), nil
}

// A group owns one Firefox container. Tabs in that group share cookies
// and grants. Only a persistent profile uses the default container.
type group struct {
	*host
	opts                     engine.Options
	user, collector, preload string
	own                      bool
	private                  atomic.Bool
	mu                       sync.Mutex
	count                    int
	allowed, reported        map[string]bool
	creds                    map[string]engine.AuthResponse
	answered                 map[string]bool
}

func (h *host) session(opts engine.Options, own bool) (*tab, error) {
	ctx, cancel := context.WithTimeout(h.ctx, 15*time.Second)
	defer cancel()
	g := &group{count: 1, host: h, opts: opts, own: own, allowed: map[string]bool{}, reported: map[string]bool{}, creds: map[string]engine.AuthResponse{}, answered: map[string]bool{}}
	if opts.ProfileDir != "" {
		g.user = "default"
		g.private.Store(true)
	} else {
		id, err := h.CreateUserContext(ctx)
		if err != nil {
			return nil, err
		}
		g.user = id
	}
	t, err := g.first(ctx)
	if err != nil {
		g.dispose()
	}
	return t, err
}

func (g *group) first(ctx context.Context) (*tab, error) {
	users := []string{g.user}
	ua := g.host.opts.UserAgent
	if ua != "" {
		if err := g.SetUserAgentOverride(ctx, bidi.UserAgentOverride{UserContexts: users, UserAgent: &ua}); err != nil {
			return nil, err
		}
	}
	var err error
	g.preload, err = g.AddPreloadScript(ctx, bidi.Preload{UserContexts: users, FunctionDeclaration: preloadScript})
	if err != nil {
		return nil, err
	}
	g.collector, err = g.AddDataCollector(ctx, bidi.Collector{UserContexts: users, DataTypes: []string{"response"}, MaxEncodedDataSize: 100 << 20})
	if err != nil {
		return nil, err
	}
	return g.newTab(ctx, g.opts.TabID)
}

func (g *group) dispose() {
	if g.own {
		g.host.Close()
		return
	}
	ctx, cancel := context.WithTimeout(g.ctx, 5*time.Second)
	defer cancel()
	if g.collector != "" {
		_ = g.RemoveDataCollector(ctx, g.collector)
	}
	if g.preload != "" {
		_ = g.RemovePreloadScript(ctx, g.preload)
	}
	_ = g.RemoveUserContext(ctx, g.user)
}

// The host mutex protects event state. The operation mutex serializes
// actions and captures without blocking the BiDi event reader.
type tab struct {
	*group
	id            string
	tabID         uint64
	parent        *tab
	op            sync.Mutex
	once          sync.Once
	closed        bool
	layout        atomic.Bool
	popups        []*tab
	hidden, acted bool
	changed       chan struct{}
	document
	url             string
	requests        map[string]fetch.AddressSpace
	loading, direct bool
	generation      int
	action          int
	actionURL       string
	response        bidi.NetworkEvent
	directOrigin    string
	failure         error
	clock           *opclock.Clock
	operation       context.Context
}

func (g *group) newTab(ctx context.Context, tabID uint64) (*tab, error) {
	id, err := g.Create(ctx, bidi.CreateOptions{Type: "tab", UserContext: g.user})
	if err != nil {
		return nil, err
	}
	if tabID == 0 {
		tabID = 1
	}
	t := &tab{group: g, id: id, tabID: tabID, changed: make(chan struct{}), url: "about:blank", action: -1}
	t.layout.Store(g.opts.Documents.PDFLayout)
	g.host.mu.Lock()
	g.tabs[id] = t
	g.host.mu.Unlock()
	return t, nil
}

func (t *tab) NewTab(id uint64) (engine.Session, error) {
	g := t.group
	g.host.mu.Lock()
	if g.count == 0 || t.closed {
		g.host.mu.Unlock()
		return nil, errors.New("session closed")
	}
	g.count++
	g.host.mu.Unlock()
	ctx, cancel := context.WithTimeout(g.ctx, 10*time.Second)
	defer cancel()
	child, err := g.newTab(ctx, id)
	if err != nil {
		g.release()
		return nil, err
	}
	child.layout.Store(t.layout.Load())
	return child.sessionView(), nil
}

func (t *tab) Close() {
	t.once.Do(func() {
		h := t.host
		h.mu.Lock()
		if t.parent != nil {
			if !t.closed {
				h.contextEvent(bidi.ContextDestroyed, bidi.ContextInfo{Context: t.id})
			}
			h.mu.Unlock()
			ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
			defer cancel()
			_ = h.CloseContext(ctx, t.id, false)
			return
		}
		t.closed = true
		delete(h.tabs, t.id)
		ids := []string{t.id}
		for _, p := range t.popups {
			delete(h.tabs, p.id)
			p.closed = true
			ids = append(ids, p.id)
		}
		t.signal()
		h.mu.Unlock()

		if t.group.release() {
			return
		}
		ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
		defer cancel()
		for _, id := range ids {
			_ = h.CloseContext(ctx, id, false)
		}
	})
}

func (t *tab) Private() bool { return t.private.Load() }
func (t *tab) SetPDFLayout(on bool) {
	t.layout.Store(on)
	t.host.mu.Lock()
	defer t.host.mu.Unlock()
	for _, p := range t.popups {
		p.layout.Store(on)
	}
}

func (g *group) release() bool {
	g.host.mu.Lock()
	g.count--
	last := g.count == 0
	g.host.mu.Unlock()
	if last {
		g.dispose()
	}
	return last
}
