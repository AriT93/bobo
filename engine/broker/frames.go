package broker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engine"
)

// This file does what documents ask about frames. Each request comes from a
// process that may be hostile, so all that it names is looked up in its group.

const (
	activation  = 5 * time.Second // how long an action of the user counts
	maxPorts    = 1000            // of a group
	maxPolicies = 32              // from meta elements, for one navigation
)

var (
	errFrame  = &ipc.Error{Code: ipc.CodeFrame, Message: "not allowed"}
	errNoMore = &ipc.Error{Code: ipc.CodeFrame, Message: "too many frames"}
)

func (p *Page) frameRequest(method string, params json.RawMessage, body io.Reader) (any, error) {
	g := p.frame.g
	switch method {
	case ipc.FrameNew, ipc.FrameSet:
		var a ipc.FrameParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, err
		}
		if a.Name != nil && len(*a.Name) > ipc.MaxFrameName || a.Sandbox != nil && *a.Sandbox > uint16(csp.SandboxAll) || a.Frame == 0 != (method == ipc.FrameNew) {
			return nil, ipc.Violation("frame attributes")
		}
		if method == ipc.FrameSet {
			return nil, g.set(p, a)
		}
		return g.make(p, a)
	case ipc.FrameNavigate:
		var a ipc.FrameNavigation
		if err := ipc.Decode(params, &a); err != nil {
			return nil, err
		}
		text, err := p.large(body, ipc.MaxFrameText)
		if err != nil {
			return nil, err
		}
		if err := checkFrameNavigation(a, text); err != nil {
			return nil, err
		}
		return nil, g.navigate(p, a, text)
	case ipc.FrameMessage:
		var a ipc.MessageParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, err
		}
		if len(a.Ports) > ipc.MaxPorts || len(a.Target) > maxOriginLength {
			return nil, ipc.Violation("message")
		}
		data, err := p.large(body, ipc.MaxPostMessage)
		if err != nil {
			return nil, err
		}
		return nil, g.message(p, a, data)
	case ipc.FrameFind:
		var a ipc.FrameName
		if err := ipc.Decode(params, &a); err != nil {
			return nil, err
		}
		return g.find(p, a.Name), nil
	case ipc.FrameOpen:
		var a ipc.FrameOpenParams
		if err := ipc.Decode(params, &a); err != nil {
			return nil, err
		}
		if len(a.URL) > ipc.MaxNavigationURL || len(a.Base) > ipc.MaxNavigationURL || len(a.Name) > ipc.MaxFrameName {
			return nil, ipc.Violation("popup")
		}
		return g.popup(p, a)
	case ipc.FrameLoaded:
		g.mu.Lock()
		defer g.mu.Unlock()
		if f := p.frame; f.doc == p && f.parent != nil && f.parent.doc != nil && f.parent.doc.process != p.process {
			f.finished()
		}
		return nil, nil
	}
	var a ipc.FrameID
	if err := ipc.Decode(params, &a); err != nil {
		return nil, err
	}
	switch method {
	case ipc.FrameRemove:
		return nil, g.remove(p, a.Frame)
	case ipc.FrameInfo:
		return g.info(a.Frame), nil
	case ipc.FrameClose:
		return nil, g.closing(p, a.Frame)
	}
	return nil, ipc.Violationf("request %.40q", method)
}

// large reads a body. A process gets one at a time, so that it cannot fill the
// memory of the broker.
func (p *Page) large(body io.Reader, limit int) ([]byte, error) {
	p.reading.Lock()
	defer p.reading.Unlock()
	data, err := io.ReadAll(io.LimitReader(body, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, ipc.Violation("frame data size")
	}
	return data, nil
}

func checkFrameNavigation(a ipc.FrameNavigation, text []byte) error {
	if err := checkNavigation(a.Navigation); err != nil {
		return err
	}
	size := 0
	for _, v := range a.Policies {
		size += len(v)
	}
	switch {
	case a.Text != "" && a.Text != "srcdoc" && a.Text != "blob", a.Text == "" && len(text) > 0, a.Text != "" && a.Method != "GET":
		return ipc.Violation("navigation text")
	case len(a.Policies) > maxPolicies || size > maxPolicy || len(a.Type) > maxField || len(a.Base) > ipc.MaxNavigationURL || len(a.ReferrerPolicy) > maxField:
		return ipc.Violation("navigation size")
	}
	return nil
}

// current tells whether the document is still in its frame. It needs the lock.
func (p *Page) current() bool { return p.frame.doc == p }

// make adds a frame to a document.
func (g *group) make(p *Page, a ipc.FrameParams) (any, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !p.current() {
		return nil, errGone
	}
	if len(g.frames) >= g.b.config.Limits.Frames || p.frame.depth() >= g.b.config.Limits.Depth {
		return nil, errNoMore
	}
	f := g.add(p.frame, nil)
	f.set(a)
	out := ipc.FrameMade{Frame: f.id}
	if (f.flags|p.flags)&csp.SandboxOrigin == 0 {
		out.Document = g.blank(p, f).number
	}
	return out, nil
}

func (f *frame) set(a ipc.FrameParams) {
	if a.Name != nil {
		f.name = *a.Name
	}
	if a.Sandbox != nil {
		f.flags = csp.Sandbox(*a.Sandbox)
	}
}

// blank gives a frame an empty document that inherits from p, in its process.
// It needs the lock.
func (g *group) blank(p *Page, f *frame) *Page {
	d := g.b.newPage()
	d.url, _ = url.Parse("about:blank", nil)
	d.inherit(p)
	d.flags = f.flags | p.flags
	if f.parent == nil {
		d.flags, d.opened = f.flags, p.opened
	}
	d.surround(f, p)
	d.content = ipc.LoadParams{URL: "about:blank", ContentType: "text/html"}
	f.doc = d
	p.process.enter(f, d)
	return d
}

// inherit takes what an about:blank or srcdoc document has from its maker.
func (p *Page) inherit(from *Page) {
	p.self, p.origin, p.space, p.policy, p.tab = from.base(), from.origin, from.space, from.policy, from.tab
	p.policies, p.content.Policies = from.policies, from.content.Policies
}

// surround works out what follows from the documents around the frame. maker is
// that which a popup or an empty document is from. It needs the lock.
func (p *Page) surround(f *frame, maker *Page) {
	p.tls = p.base().Protocol() == "https:"
	site := fetch.Site(p.base())
	if f.parent == nil || f.parent.doc == nil {
		p.topSite = site
		if maker != nil {
			p.topSite, p.foreign = fetch.Site(maker.base()), false
		}
		return
	}
	q := f.parent.doc
	p.tab, p.topSite = q.tab, q.topSite
	if p.topSite == "" {
		p.topSite = "null"
	}
	p.tls = p.tls || q.tls
	p.insecure = q.insecure || !q.secure()
	p.foreign = q.foreign || q.origin == "null" || site != p.topSite
}

func (g *group) set(p *Page, a ipc.FrameParams) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.frames[a.Frame]
	switch {
	case f == nil:
		return nil // it may just have gone
	case f.parent != nil && f.parent.doc == p:
	case f.doc == p && a.Sandbox == nil: // window.name
	default:
		return errFrame
	}
	f.set(a)
	return nil
}

func (g *group) remove(p *Page, id uint64) error {
	g.mu.Lock()
	f := g.frames[id]
	if f == nil {
		g.mu.Unlock()
		return nil
	}
	if f.parent == nil || f.parent.doc != p {
		g.mu.Unlock()
		return errFrame
	}
	idle := g.drop(f)
	g.mu.Unlock()
	stop(idle)
	return nil
}

func (g *group) info(id uint64) ipc.FrameState {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.frames[id]
	if f == nil {
		return ipc.FrameState{Closed: true}
	}
	s := ipc.FrameState{Closed: f.closed, Top: f.top().id}
	if f.parent != nil {
		s.Parent = f.parent.id
	}
	if f.opener != nil && !f.opener.gone {
		s.Opener = f.opener.id
	}
	for _, c := range f.children {
		s.Children = append(s.Children, c.id)
	}
	return s
}

// find looks for a frame by name, first below the document and then in the rest
// of the group. It finds only what the document may navigate.
func (g *group) find(p *Page, name string) (out ipc.FrameID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if name == "" || !p.current() {
		return out
	}
	if p.frame.name == name {
		return ipc.FrameID{Frame: p.frame.id}
	}
	for f := p.frame; ; f = f.parent {
		if o := f.named(p, name); o != nil {
			return ipc.FrameID{Frame: o.id}
		}
		if f.parent == nil {
			break
		}
	}
	ids := make([]uint64, 0, len(g.frames))
	for id := range g.frames {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if f := g.frames[id]; f.name == name && p.mayNavigate(f) == nil {
			return ipc.FrameID{Frame: id}
		}
	}
	return out
}

func (f *frame) named(p *Page, name string) *frame {
	if f.name == name && p.mayNavigate(f) == nil {
		return f
	}
	for _, c := range f.children {
		if o := c.named(p, name); o != nil {
			return o
		}
	}
	return nil
}

// active tells whether the user just did something in the document. Actions go
// to the main document, so all of its process counts. It needs the lock.
func (p *Page) active() bool {
	t := p.frame.top()
	return t.doc != nil && t.doc.process == p.process && time.Now().Before(t.acted)
}

// mayNavigate tells whether the document may load another one in f. It needs
// the lock.
func (p *Page) mayNavigate(f *frame) error {
	if f == p.frame {
		return nil
	}
	for a := f.parent; a != nil; a = a.parent {
		if a == p.frame {
			return nil
		}
	}
	if f.parent == nil {
		if f == p.frame.top() {
			active := p.active()
			if p.flags&csp.SandboxTop != 0 && (p.flags&csp.SandboxTopByUser != 0 || !active) {
				return errFrame
			}
			if active || p.sameOrigin(f.doc) {
				return nil
			}
			return errFrame
		}
		if f.opener == p.frame {
			return nil
		}
		if p.flags&csp.SandboxNavigation == 0 && f.opener != nil && !f.opener.gone && p.sameOrigin(f.opener.doc) {
			return nil
		}
		return errFrame
	}
	if p.flags&csp.SandboxNavigation != 0 {
		return errFrame
	}
	for a := f; a != nil; a = a.parent {
		if p.sameOrigin(a.doc) {
			return nil
		}
	}
	return errFrame
}

// navigate loads something in a frame, if p may do that.
func (g *group) navigate(p *Page, a ipc.FrameNavigation, text []byte) error {
	u, err := url.Parse(a.URL, p.base())
	if err != nil || len(u.Href()) > ipc.MaxNavigationURL {
		return nil
	}
	a.URL = u.Href()
	link := u.Protocol() != "http:" && u.Protocol() != "https:" && engine.AppScheme(a.URL)
	g.mu.Lock()
	f := g.frames[a.Frame]
	if f == nil || !p.current() { // a document that was replaced has no say
		g.mu.Unlock()
		return nil
	}
	err = p.mayNavigate(f)
	if err == nil && a.Text == "srcdoc" && (f.parent == nil || f.parent.doc != p) || a.Method == "POST" && p.flags&csp.SandboxForms != 0 {
		err = errFrame
	}
	if err != nil {
		g.mu.Unlock()
		p.say("error", "a frame may not navigate another one to "+a.URL)
		return err
	}
	top := f.top().doc
	if link {
		allowed := a.Method == "GET" && p.flags&csp.SandboxCustomLinks == 0 && strings.IndexFunc(a.URL, unicode.IsControl) < 0 && p.navigations.take()
		f.finished()
		g.mu.Unlock()
		if allowed && top != nil && g.b.config.OnNavigate != nil {
			g.b.config.OnNavigate(top, p, a.Navigation)
		}
		return nil
	}
	if !p.navigations.take() {
		f.finished()
		g.mu.Unlock()
		return nil
	}
	if f.parent == nil {
		if f.waits != nil {
			f.waits.source, f.waits.nav = p, a.Navigation
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()
		if top != nil {
			if fragment(top, u, a.Navigation) && top.process != p.process {
				top.emit(ipc.FrameFragment, ipc.Fragment{Document: top.number, URL: a.URL, Replace: a.Replace})
				return nil
			}
			top.wish(p, a.Navigation)
		}
		return nil
	}
	defer g.mu.Unlock()
	if f.doc != nil && a.Text == "" && fragment(f.doc, u, a.Navigation) {
		f.doc.emit(ipc.FrameFragment, ipc.Fragment{Document: f.doc.number, URL: a.URL, Replace: a.Replace})
		return nil
	}
	f.loads++
	if f.cancel != nil {
		f.cancel()
	}
	d := g.b.newPage()
	d.flags = f.flags | f.parent.doc.flags
	f.cancel = d.cancel
	go g.fill(f, d, p, f.parent.doc, f.loads, u, a, text)
	return nil
}

// fragment tells whether a navigation stays in the document.
func fragment(p *Page, u *url.URL, n ipc.Navigation) bool {
	return n.Method == "GET" && u.Hash() != "" && p.url.Equal(u, true) && !n.Replace
}

// errNothing is a response that leaves the old document.
var errNothing = errors.New("no document")

// fill loads a document into a frame. source asked for it, and parent is around
// it.
func (g *group) fill(f *frame, p, source, parent *Page, load int, u *url.URL, a ipc.FrameNavigation, text []byte) {
	err := p.loadFrame(f, source, parent, u, a, text)
	var ps *process
	if err == nil {
		ps, err = g.process(p.ctx, p.origin)
	}
	if err == nil {
		err = g.commit(f, p, ps, load)
		ps.release()
	}
	if err == nil {
		return
	}
	p.cancel()
	if p.body != nil {
		p.body.Close()
	}
	g.mu.Lock()
	if f.gone || f.loads != load {
		g.mu.Unlock()
		return
	}
	var idle []*process
	if err != errNothing {
		idle = g.leave(f)
	}
	f.finished()
	g.mu.Unlock()
	stop(idle)
	if err != errNothing {
		parent.refused(err)
		parent.say("error", "a frame did not load "+u.Href()+": "+err.Error())
	}
}

func (p *Page) loadFrame(f *frame, source, parent *Page, u *url.URL, a ipc.FrameNavigation, text []byte) error {
	g := f.g
	p.url = u
	p.content = ipc.LoadParams{URL: u.Href(), ContentType: "text/html"}
	extra := csp.List{}
	for _, v := range a.Policies {
		extra = append(extra, csp.Parse(v).WithoutMeta()...)
	}
	// The ancestors, from the parent up. They stay as long as this frame does.
	var around []*Page
	g.mu.Lock()
	for q := f.parent; q != nil; q = q.parent {
		if q.doc == nil {
			g.mu.Unlock()
			return errReplaced
		}
		around = append(around, q.doc)
	}
	g.mu.Unlock()
	maker := source
	switch {
	case a.Text == "srcdoc":
		p.url, _ = url.Parse("about:srcdoc", nil)
		maker = parent
	case a.Text == "blob":
		if u.Protocol() != "blob:" || u.Origin() != source.origin {
			return errFrame
		}
		p.content.ContentType = a.Type
	case u.Protocol() == "about:" && u.Pathname() == "blank":
	case u.Protocol() == "http:", u.Protocol() == "https:", u.Protocol() == "data:":
		return p.requestFrame(f, source, parent, around, extra, u, a)
	default:
		return errors.New("frames do not load this scheme")
	}
	if a.Text == "blob" && !frameAllowed(parent, extra, u, false) {
		return fetch.ErrBlocked
	}
	p.inherit(maker)
	p.policies = append(slices.Clip(p.policies), extra...)
	p.content.Policies = append(slices.Clip(p.content.Policies), a.Policies...)
	p.content.URL = p.url.Href()
	p.content.Base = a.Base
	p.content.Referrer = maker.base().Href()
	if len(text) > 0 {
		p.body = io.NopCloser(strings.NewReader(string(text)))
	}
	p.settle(f)
	return nil
}

func frameAllowed(parent *Page, extra csp.List, u *url.URL, redirected bool) bool {
	r := csp.Request{URL: u, Self: parent.base(), Destination: "iframe", Redirected: redirected}
	return parent.policies.Allows(r) && extra.Allows(r)
}

// settle records what follows from the frame, once the origin is known.
func (p *Page) settle(f *frame) {
	p.flags |= p.policies.Sandbox()
	if p.flags&csp.SandboxOrigin != 0 {
		p.origin = "null"
	}
	f.g.mu.Lock()
	p.surround(f, nil)
	f.g.mu.Unlock()
	p.describe()
}

// describe tells the process what it cannot know from the address.
func (p *Page) describe() {
	c := &p.content
	c.Sandbox, c.Insecure = uint16(p.flags), p.insecure
	if p.origin != p.url.Origin() {
		c.Origin = p.origin
	}
	if p.self != nil {
		c.Self = p.self.Href()
	}
}

func (p *Page) requestFrame(f *frame, source, parent *Page, around []*Page, extra csp.List, u *url.URL, a ipc.FrameNavigation) error {
	// A page in itself, again and again.
	if a.Method == "GET" {
		n := 0
		for _, q := range around {
			if q.url.Equal(u, true) {
				n++
			}
		}
		if n > 1 {
			return errors.New("it is around itself")
		}
	}
	req := documentRequest(source, u, a.Navigation, "")
	req.Destination = "iframe"
	if a.ReferrerPolicy != "" && fetch.ParseReferrerPolicy([]string{a.ReferrerPolicy}) != "" {
		req.ReferrerPolicy = fetch.ReferrerPolicy(a.ReferrerPolicy)
	}
	req.TopLevelSite = parent.topSite
	if req.TopLevelSite == "" {
		req.TopLevelSite = "null"
	}
	req.CrossSite = parent.foreign || parent.origin == "null" || source.origin == "null" || fetch.Site(source.base()) != fetch.Site(u)
	req.SecureContext = parent.tls
	var origins []string
	for _, q := range around {
		req.Embedders = append(req.Embedders, fetch.Embedder{Origin: q.base().Origin(), Space: q.space})
		origins = append(origins, q.origin)
	}
	req.Allow = func(u *url.URL, redirected bool) bool { return frameAllowed(parent, extra, u, redirected) }
	r, err := p.b.config.Client.Do(parent.login(p.ctx), req)
	if err != nil {
		return err
	}
	if r.Status == 204 || r.Status == 205 || strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Disposition"))), "attachment") {
		r.Body.Close()
		return errNothing
	}
	if err := p.received(r, req); err != nil {
		return err
	}
	if u.Protocol() == "data:" {
		p.policies = append(slices.Clip(source.policies), extra...)
		p.content.Policies = append(slices.Clip(source.content.Policies), a.Policies...)
	} else if !p.policies.MayFrame(r.Header.Values("X-Frame-Options"), p.url, origins) {
		return errors.New("the page does not allow frames")
	}
	media, _, _ := mime.ParseMediaType(p.content.ContentType)
	if media != "" && !strings.HasPrefix(media, "text/") && !strings.HasSuffix(media, "xml") && !strings.HasSuffix(media, "json") {
		r.Body.Close()
		p.body, p.content.ContentType = nil, "text/html"
	}
	p.settle(f)
	return nil
}

// message sends a message to the document in a frame. What it is told about the
// sender comes from here.
func (g *group) message(p *Page, a ipc.MessageParams, data []byte) error {
	g.mu.Lock()
	if !p.messages.take() {
		g.mu.Unlock()
		p.say("warn", "too many messages to other frames, so some were lost")
		return nil
	}
	defer g.mu.Unlock()
	f := g.frames[a.Frame]
	if f == nil || f.doc == nil || !p.current() {
		return g.lose(p.process, a.Ports)
	}
	q := f.doc.process
	ports, err := g.link(p.process, q, a.Ports)
	if err != nil {
		return err
	}
	from, origin := p.frame.id, p.origin
	// The ends that nobody got close.
	unused := func() {
		for _, n := range ports {
			g.unlink(port{q, n})
		}
	}
	room := q.put(len(data), false, func() {
		g.mu.Lock()
		d := f.doc
		fits := d != nil && d.process == q && (a.Target == "*" || d.origin != "null" && a.Target == d.origin)
		if !fits {
			unused()
		}
		g.mu.Unlock()
		if fits {
			q.deliver(d.conn, ipc.FrameDeliver, ipc.Delivery{Frame: from, Origin: origin, Ports: ports}, data)
		}
	})
	if !room {
		unused()
	}
	return nil
}

// unlink closes a channel from the end that is here. It needs the lock.
func (g *group) unlink(here port) {
	if to, ok := g.ports[here]; ok {
		delete(g.ports, here)
		delete(g.ports, to)
		to.ps.emit(ipc.PortClose, ipc.PortParams{Port: to.number})
	}
}

// deliver gives data to the process and waits until it has taken it, which an
// honest one does at once.
func (ps *process) deliver(c ipc.DocumentConn, method string, params any, data []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), ps.b.config.Limits.Answer)
	defer cancel()
	c.Call(ctx, method, params, strings.NewReader(string(data)), nil)
}

// port is an end of a channel between two processes.
type port struct {
	ps     *process
	number uint32
}

// link gives the ends of channels that a message takes along to a process. It
// needs the lock.
func (g *group) link(from, to *process, numbers []uint32) ([]uint32, error) {
	var out []uint32
	for i, n := range numbers {
		if n == 0 || n%2 != 0 || g.ports[port{from, n}].ps != nil || slices.Contains(numbers[:i], n) {
			return nil, ipc.Violation("port number")
		}
	}
	for _, n := range numbers {
		if g.ports == nil {
			g.ports = map[port]port{}
		}
		to.lastPort++
		m := 2*to.lastPort - 1
		out = append(out, m)
		if len(g.ports) >= 2*maxPorts {
			from.emit(ipc.PortClose, ipc.PortParams{Port: n})
			to.emit(ipc.PortClose, ipc.PortParams{Port: m})
			continue
		}
		a, b := port{from, n}, port{to, m}
		g.ports[a], g.ports[b] = b, a
	}
	return out, nil
}

// lose closes the channels of a message that nobody gets. It needs the lock.
func (g *group) lose(from *process, numbers []uint32) error {
	for _, n := range numbers {
		from.emit(ipc.PortClose, ipc.PortParams{Port: n})
	}
	return nil
}

// port passes on what goes through a channel.
func (ps *process) port(method string, params json.RawMessage, body io.Reader) error {
	var a ipc.PortParams
	if err := ipc.Decode(params, &a); err != nil {
		return err
	}
	if len(a.Ports) > ipc.MaxPorts {
		return ipc.Violation("ports")
	}
	var data []byte
	if method == ipc.PortMessage {
		ps.reading.Lock()
		var err error
		data, err = io.ReadAll(io.LimitReader(body, ipc.MaxPostMessage+1))
		ps.reading.Unlock()
		if err != nil {
			return err
		}
		if len(data) > ipc.MaxPostMessage {
			return ipc.Violation("frame data size")
		}
	}
	g := ps.g
	g.mu.Lock()
	defer g.mu.Unlock()
	here := port{ps, a.Port}
	to, ok := g.ports[here]
	if !ok {
		if a.Port%2 != 0 && a.Port > 2*ps.lastPort {
			return ipc.Violation("a port that it does not have")
		}
		return g.lose(ps, a.Ports) // it may just have closed
	}
	if method == ipc.PortClose {
		g.unlink(here)
		return nil
	}
	if !ps.messages.take() {
		return g.lose(ps, a.Ports)
	}
	ports, err := g.link(ps, to.ps, a.Ports)
	if err != nil {
		return err
	}
	room := to.ps.put(len(data), false, func() {
		to.ps.deliver(ipc.DocumentConn{Conn: to.ps.link, Document: 1}, ipc.PortMessage, ipc.PortParams{Port: to.number, Ports: ports}, data)
	})
	if !room {
		for _, n := range ports {
			g.unlink(port{to.ps, n})
		}
	}
	return nil
}

// Popup is a page that another one opened. bobo may load it with Adopt.
type Popup struct {
	URL   string
	frame *frame
}

// popup is window.open for a new window.
func (g *group) popup(p *Page, a ipc.FrameOpenParams) (any, error) {
	base := p.base()
	if b, err := url.Parse(a.Base, nil); err == nil {
		base = b
	}
	u, err := url.Parse(a.URL, base)
	if err != nil {
		return nil, errFrame
	}
	if a.URL == "" {
		u, _ = url.Parse("about:blank", nil)
	}
	g.mu.Lock()
	top := p.frame.top()
	if !p.current() || top.doc == nil {
		g.mu.Unlock()
		return nil, errGone
	}
	main := top.doc
	if p.flags&csp.SandboxPopups != 0 || !p.active() {
		g.mu.Unlock()
		return nil, errFrame
	}
	top.acted = time.Time{}
	if top.popup {
		g.mu.Unlock()
		if g.b.config.OnPopupIgnored != nil {
			g.b.config.OnPopupIgnored(main, u.Href())
		}
		return nil, errFrame
	}
	defer g.mu.Unlock()
	if len(g.frames) >= g.b.config.Limits.Frames {
		return nil, errNoMore
	}
	w := &wish{source: p, nav: ipc.Navigation{URL: u.Href(), Method: "GET"}}
	in, opener := g, p.frame
	if a.NoOpener || a.NoReferrer {
		in, opener = g.b.newGroup(), nil
	}
	f := in.add(nil, opener)
	w.popup, f.waits, f.popup, f.name = f, w, true, a.Name
	if p.flags&csp.SandboxPropagates != 0 {
		f.flags = p.flags
	}
	if a.NoReferrer {
		w.policy = "no-referrer"
	}
	out := ipc.FrameMade{}
	if opener != nil {
		out.Frame = f.id
		if f.flags&csp.SandboxOrigin == 0 && p.origin != "null" {
			out.Document = g.blank(p, f).number
		}
	}
	if g.b.config.OnPopup != nil {
		g.b.config.OnPopup(main, &Popup{URL: w.nav.URL, frame: f})
	}
	return out, nil
}

// Adopt opens the page of a popup.
func (b *Broker) Adopt(ctx context.Context, o *Popup) (*Page, error) {
	f := o.frame
	g := f.g
	g.mu.Lock()
	w := f.waits
	if f.gone || w == nil {
		g.mu.Unlock()
		return nil, &ipc.Error{Code: ipc.CodeClosed, Message: "the popup has closed"}
	}
	f.waits = nil
	if p := f.doc; p != nil && w.nav.URL == "about:blank" {
		g.mu.Unlock()
		if err := b.admit(p); err != nil {
			b.Dismiss(o)
			return nil, err
		}
		return p, nil
	}
	g.mu.Unlock()
	p, err := b.follow(ctx, *w)
	if err != nil || p.static || p.frame != f {
		b.Dismiss(o)
	}
	return p, err
}

// Dismiss closes a popup that nobody opens.
func (b *Broker) Dismiss(o *Popup) {
	g := o.frame.g
	g.mu.Lock()
	var idle []*process
	if !o.frame.gone {
		idle = g.drop(o.frame)
	}
	g.mu.Unlock()
	stop(idle)
}

// closing is window.close.
func (g *group) closing(p *Page, id uint64) error {
	g.mu.Lock()
	f := g.frames[id]
	if f == nil || f.closed {
		g.mu.Unlock()
		return nil
	}
	if !f.popup || f.parent != nil || f.doc != p && p.mayNavigate(f) != nil {
		g.mu.Unlock()
		return errFrame
	}
	f.closed = true
	doc := f.doc
	if f.waits != nil {
		idle := g.drop(f)
		g.mu.Unlock()
		stop(idle)
		return nil
	}
	g.mu.Unlock()
	if doc != nil && g.b.config.OnClosing != nil {
		g.b.config.OnClosing(doc)
	}
	return nil
}

// closing tells whether the page is a popup that closed itself.
func (p *Page) closing() bool {
	if p == nil || p.static {
		return false
	}
	p.frame.g.mu.Lock()
	defer p.frame.g.mu.Unlock()
	return p.frame.closed
}

// Act lets a script that runs next count as an action of the user.
func (p *Page) Act() {
	if p.static {
		return
	}
	g := p.frame.g
	g.mu.Lock()
	defer g.mu.Unlock()
	p.frame.acted = time.Now().Add(activation)
}
