package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/httpengine"
	"github.com/AriT93/bobo/internal/privatedir"
)

// server is the broker as bobo sees it.
type server struct {
	b    *Broker
	conn *ipc.Conn

	mu                  sync.Mutex
	pages               map[uint64]*Page // nil while a page opens
	ids                 map[*Page]uint64
	wake                *sync.Cond
	queue               []event
	ended               bool
	startup             error
	loginOnly, imported bool
	pending             map[*Page]pendingNav
	early               map[*Page]pendingNav
	popups              map[*Page]popup // the newest one that bobo has not opened
	next                uint64
}

type event struct {
	method string
	params any
}

// Serve runs a broker for bobo on a pair of pipes until bobo closes them. Then
// all pages end. The caller should exit after that, which closes out.
func Serve(c Config, in io.ReadCloser, out io.Writer) error {
	s := &server{early: map[*Page]pendingNav{}, popups: map[*Page]popup{}, pending: map[*Page]pendingNav{}, pages: map[uint64]*Page{}, ids: map[*Page]uint64{}}
	s.wake = sync.NewCond(&s.mu)
	c.OnNavigate = func(p, source *Page, n ipc.Navigation) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if id, ok := s.ids[p]; ok {
			s.navigate(p, id, source, n)
		} else if p.Err() == nil {
			s.early[p] = pendingNav{nav: n, source: source}
		}
	}
	c.OnPopup = func(p *Page, o *Popup) {
		s.mu.Lock()
		defer s.mu.Unlock()
		id, ok := s.ids[p]
		if !ok || len(s.queue) >= 1000 {
			go s.b.Dismiss(o)
			return
		}
		if old := s.popups[p]; old.popup != nil {
			go s.b.Dismiss(old.popup)
		}
		s.next++
		s.popups[p] = popup{s.next, o}
		s.queue = append(s.queue, event{ipc.PagePopup, ipc.PagePopupParams{Page: id, Popup: s.next, URL: o.URL}})
		s.wake.Signal()
	}
	c.OnPopupIgnored = func(p *Page, address string) {
		s.push(p, func(id uint64) event { return event{ipc.PagePopupIgnored, ipc.PagePopupParams{Page: id, URL: address}} })
	}
	c.OnClosing = func(p *Page) {
		s.push(p, func(id uint64) event { return event{ipc.PageClosing, ipc.PageID{Page: id}} })
	}
	c.OnLocal = func(p *Page, origin string) {
		s.push(p, func(id uint64) event { return event{ipc.PageLocal, ipc.LocalBlock{Tab: p.tab, Origin: origin}} })
	}
	c.OnConsole = func(p *Page, m ipc.ConsoleMessage) {
		s.push(p, func(id uint64) event { return event{ipc.PageConsole, ipc.PageMessage{Page: id, ConsoleMessage: m}} })
	}
	c.OnGone = func(p *Page, err *PageError) {
		s.mu.Lock()
		delete(s.early, p)
		s.mu.Unlock()
		s.push(p, func(id uint64) event {
			return event{ipc.PageGone, ipc.PageEnd{Page: id, Error: ipc.Error{Code: err.Code, Message: err.Error()}}}
		})
	}
	s.conn = ipc.New(in, out, ipc.Options{Handler: s.handle, OnFail: func(error) { in.Close() }})
	hello, err := s.conn.Handshake(ipc.Hello{Version: c.Version, Role: ipc.RoleBroker})
	if err != nil {
		return err
	}
	var opts ipc.BrokerOptions
	if len(hello.Detail) > 0 {
		if err := ipc.Decode(hello.Detail, &opts); err != nil {
			return err
		}
	}
	s.loginOnly = opts.LoginOnly
	if c.Client == nil {
		c.AllowHeavyResources = opts.AllowHeavyResources
		if opts.UserAgent == "" {
			opts.UserAgent = engine.UserAgent
		}
		var jar *fetch.Jar
		if opts.Profile != "" {
			var unlock func()
			jar, unlock, err = httpengine.OpenCookieProfile(opts.Profile, privatedir.BoboMarker)
			if err != nil {
				s.startup = err // bobo gets it as the answer to Ready
			} else {
				defer unlock()
				s.startup = recoverLogin(opts.Profile, jar)
			}
		}
		cache, err := fetch.NewCache(16<<20, "")
		if err != nil {
			return err
		}
		c.Client = fetch.New(fetch.Config{Cache: cache, Jar: jar, MaxBody: docs.MaxSize(docs.PDF), UserAgent: opts.UserAgent, LocalAccess: opts.LocalAccess, AuthAttempts: 3, Authenticate: s.authenticate})
	}
	c.capture = true
	c.profile = opts.Profile
	if s.startup == nil {
		s.b, s.startup = New(c)
	}
	if s.b != nil {
		defer s.b.Close()
	}
	go s.send()
	go s.conn.Serve()
	<-s.conn.Done()
	err = s.conn.Err()
	s.mu.Lock()
	s.ended = true
	s.wake.Broadcast()
	s.mu.Unlock()
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (s *server) navigate(p *Page, id uint64, source *Page, n ipc.Navigation) {
	if engine.AppScheme(n.URL) {
		if len(s.queue) < 1000 {
			s.queue = append(s.queue, event{ipc.PageAppLink, ipc.AppLink{Tab: p.tab, URL: n.URL}})
			s.wake.Signal()
		}
		return
	}
	s.next++
	m := ipc.PageNavigation{Page: id, ID: s.next, URL: n.URL, Method: n.Method}
	s.pending[p] = pendingNav{m.ID, n, source}
	for i, e := range s.queue {
		if e.method == ipc.PageNavigate && e.params.(ipc.PageNavigation).Page == id {
			s.queue[i].params = m
			return
		}
	}
	s.queue = append(s.queue, event{ipc.PageNavigate, m})
	s.wake.Signal()
}

// push queues an event. When bobo does not read, console messages are lost,
// but not the end of a page.
func (s *server) push(p *Page, build func(id uint64) event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.ids[p]
	if !ok {
		return // it is still opening, and Open reports the error
	}
	e := build(id)
	if e.method == ipc.PageGone {
		s.forget(id, p)
	} else if e.method != ipc.PageNavigate && len(s.queue) >= 1000 {
		return
	}
	s.queue = append(s.queue, e)
	s.wake.Signal()
}

// forget needs the lock.
func (s *server) forget(id uint64, p *Page) {
	delete(s.pages, id)
	delete(s.ids, p)
	delete(s.pending, p)
	delete(s.popups, p) // its group has dropped it
}

func (s *server) send() {
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.ended {
			s.wake.Wait()
		}
		q := s.queue
		s.queue = nil
		s.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, e := range q {
			if s.conn.Emit(e.method, e.params) != nil {
				return
			}
		}
	}
}

func (s *server) page(id uint64) (*Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pages[id]; p != nil {
		return p, nil
	}
	return nil, &ipc.Error{Code: ipc.CodeClosed, Message: "no such page"}
}

func (s *server) handle(ctx context.Context, method string, params json.RawMessage, body io.Reader) (any, io.ReadCloser, error) {
	if s.startup != nil {
		return nil, nil, s.startup
	}
	if method == ipc.ImportLogin {
		result, err := s.importLogin(ctx, body)
		return result, nil, err
	}
	if s.loginOnly && method != ipc.Ready {
		return nil, nil, ipc.Violation("sign-in broker")
	}
	switch method {
	case ipc.TabClose:
		var tab uint64
		if err := ipc.Decode(params, &tab); err != nil {
			return nil, nil, err
		}
		s.b.storage.dropTab(tab)
		return nil, nil, nil
	case ipc.Ready:
		return nil, nil, nil
	case ipc.Grant:
		var origin string
		if err := ipc.Decode(params, &origin); err != nil {
			return nil, nil, err
		}
		s.b.config.Client.Grant(origin)
		return nil, nil, nil
	case ipc.PageChild:
		var a ipc.Child
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		return p.child(a.Document, a.Index), nil, nil
	case ipc.PageCookies:
		var a ipc.Cookies
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		p = p.document(a.Document)
		if p == nil {
			return nil, nil, &ipc.Error{Code: ipc.CodeClosed, Message: "document changed"}
		}
		jar := s.b.config.Client.Jar()
		if jar == nil || p.origin == "null" {
			return ipc.CookieResult{Rejected: a.Add != nil}, nil, nil
		}
		cookies, rejected, err := jar.HostCookies(p.base(), p.cookies(), a.Add, a.Delete)
		return ipc.CookieResult{Cookies: cookies, Rejected: rejected}, nil, err
	case ipc.PagePending:
		var a ipc.PageID
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.pages[a.Page]
		n := s.pending[p]
		return ipc.PageNavigation{Closing: p.closing(), Page: a.Page, ID: n.id, URL: n.nav.URL, Method: n.nav.Method, Popup: s.popups[p].id}, nil, nil
	case ipc.PageSource:
		var a ipc.PageID
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		return nil, io.NopCloser(bytes.NewReader(p.source)), nil
	case ipc.PageSettle:
		var a ipc.PageSettleParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		if p.static {
			return ipc.Settled{Loaded: true, Settled: true}, nil, nil
		}
		if a.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
			defer cancel()
		}
		v, err := p.Settle(ctx, time.Duration(a.Quiet)*time.Millisecond)
		return v, nil, asError(err)
	case ipc.PageDocument:
		var a ipc.PageDocumentParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		if p.static {
			return nil, nil, &ipc.Error{Code: ipc.CodeMethod, Message: "static document"}
		}
		d, err := p.Document(ctx, a.DocumentParams)
		if err != nil {
			return nil, nil, asError(err)
		}
		return ipc.DocumentInfo{URL: d.URL, Title: d.Title, ContentType: d.ContentType}, io.NopCloser(strings.NewReader(d.HTML)), nil
	case ipc.PageOpen:
		var a ipc.PageOpenParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		v, err := s.open(ctx, a)
		return v, nil, asError(err)
	case ipc.PageFrames:
		var a ipc.PageID
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		return p.frames(), nil, nil
	case ipc.PageFiles:
		var a ipc.Files
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, p.files(ctx, a, body)
	case ipc.PageEval:
		var a ipc.PageEvalParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, err
		}
		if p.static {
			return nil, nil, &ipc.Error{Code: ipc.CodeMethod, Message: "static document"}
		}
		if a.Document != 0 {
			p = p.document(a.Document)
			if p == nil {
				return nil, nil, &ipc.Error{Code: ipc.CodeClosed, Message: "document changed"}
			}
		}
		src, err := io.ReadAll(io.LimitReader(body, 17<<20)) // the process refuses more than 16
		if err != nil {
			return nil, nil, err
		}
		if a.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
			defer cancel()
		}
		if a.User {
			p.Act()
		}
		v, err := p.Eval(ctx, a.Name, string(src))
		return v, nil, asError(err)
	case ipc.PageClose:
		var a ipc.PageID
		if err := ipc.Decode(params, &a); err != nil {
			return nil, nil, err
		}
		p, err := s.page(a.Page)
		if err != nil {
			return nil, nil, nil // it went by itself
		}
		p.Close()
		s.mu.Lock()
		if s.pages[a.Page] == p {
			s.forget(a.Page, p)
		}
		s.mu.Unlock()
		return nil, nil, nil
	}
	return nil, nil, &ipc.Error{Code: ipc.CodeMethod, Message: "unknown method"}
}

func (s *server) open(ctx context.Context, a ipc.PageOpenParams) (*ipc.PageOpened, error) {
	s.mu.Lock()
	_, used := s.pages[a.Page]
	if !used {
		s.pages[a.Page] = nil
	}
	s.mu.Unlock()
	if used {
		return nil, ipc.Violation("page number in use")
	}
	var w wish
	var o *Popup
	if a.Popup != 0 {
		s.mu.Lock()
		for p, v := range s.popups {
			if v.id == a.Popup {
				o = v.popup
				delete(s.popups, p)
			}
		}
		if o == nil {
			delete(s.pages, a.Page)
			s.mu.Unlock()
			return nil, &ipc.Error{Code: ipc.CodeClosed, Message: "the popup has closed"}
		}
		s.mu.Unlock()
	} else if a.From != 0 || a.Navigation != 0 {
		s.mu.Lock()
		source := s.pages[a.From]
		pending := s.pending[source]
		if source == nil || pending.id != a.Navigation || pending.id == 0 {
			delete(s.pages, a.Page)
			s.mu.Unlock()
			return nil, &ipc.Error{Code: ipc.CodeBadURL, Message: "navigation expired"}
		}
		delete(s.pending, source)
		w = wish{source: pending.source, from: source, nav: pending.nav}
		s.mu.Unlock()
	} else {
		w.nav.URL = a.URL
	}
	ctx = context.WithValue(ctx, tabKey{}, a.Tab)
	if a.Fresh {
		ctx = context.WithValue(ctx, freshKey{}, true)
	}
	var p *Page
	var err error
	if o != nil {
		p, err = s.b.Adopt(ctx, o)
	} else {
		p, err = s.b.follow(ctx, w)
	}
	var local *fetch.LocalError
	if errors.As(err, &local) {
		s.conn.Emit(ipc.PageLocal, ipc.LocalBlock{Tab: a.Tab, Origin: local.Origin})
		err = fmt.Errorf("blocked: %s may not reach this computer or the local network", local.Origin)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		defer delete(s.early, p)
		err = p.Err() // it may have gone before we could tell its number
	}
	if err != nil {
		delete(s.pages, a.Page)
		return nil, err
	}
	s.pages[a.Page], s.ids[p] = p, a.Page
	if n, ok := s.early[p]; ok {
		s.navigate(p, a.Page, n.source, n.nav)
		delete(s.early, p)
	}
	return &ipc.PageOpened{URL: p.URL(), Origin: p.Origin(), Sandbox: p.Sandbox(), Static: p.static, Headers: p.headers, NoStore: p.noStore, Status: p.status, ContentType: p.content.ContentType}, nil
}

// asError gives a PageError the form that crosses the connection.
func asError(err error) error {
	var p *PageError
	if errors.As(err, &p) {
		return &ipc.Error{Code: p.Code, Message: p.Error()}
	}
	return err
}

type tabKey struct{}
type freshKey struct{}

// quietKey holds the origin of a page that asks for a subresource. Such a
// request never opens a prompt.
type quietKey struct{}

func (s *server) authenticate(ctx context.Context, origin, realm, scheme string) (string, string, bool) {
	tab, ok := ctx.Value(tabKey{}).(uint64)
	if !ok {
		return "", "", false
	}
	page, quiet := ctx.Value(quietKey{}).(string)
	blocked := quiet && page != origin
	var a ipc.Credentials
	_, err := s.conn.Call(ctx, ipc.Auth, ipc.Challenge{Blocked: blocked, Quiet: quiet, Tab: tab, Origin: origin, Realm: realm, Scheme: scheme, Retry: fetch.AuthAttempt(ctx) > 0}, nil, &a)
	if blocked {
		return "", "", false
	}
	return a.Username, a.Password, err == nil && !a.Cancel
}

type pendingNav struct {
	id     uint64
	nav    ipc.Navigation
	source *Page // that asked
}

type popup struct {
	id    uint64
	popup *Popup
}
