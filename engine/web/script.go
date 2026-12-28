package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/encoding"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/url"
	"golang.org/x/net/html/atom"
)

// script is a script element that runs or will run.
type script struct {
	w      *Window
	n      *dom.Node
	doc    *dom.Document
	module bool
	url    string // or that of the document
	from   bool   // an external file
	muted  bool   // its errors are not for the page
	text   string
	root   *module
	ready  bool
	failed bool // could not be fetched
	order  func()
	delay  func() // ends the delay of the load event
}

func isScript(n *dom.Node) bool {
	return n.Is(atom.Script) || n.Type == dom.ElementNode && n.NamespaceURI == dom.SVG && n.Data == "script"
}

// scriptType is "classic", "module", "importmap" or empty for data.
func scriptType(n *dom.Node) string {
	t, ok := n.GetAttributeNS("", "type")
	lang := getAttr(n, "language")
	switch {
	case lower(t) == "module", lower(t) == "importmap":
		return lower(t)
	case ok && t == "", !ok && (lang == "" || n.NamespaceURI == dom.SVG):
		return "classic"
	case ok:
		t = lower(strings.Trim(t, "\t\n\f\r "))
	default:
		t = "text/" + lower(lang)
	}
	if javascript[t] {
		return "classic"
	}
	return ""
}

var javascript = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields("ecmascript javascript x-ecmascript x-javascript") {
		m["application/"+s], m["text/"+s] = true, true
	}
	for _, s := range strings.Fields("1.0 1.1 1.2 1.3 1.4 1.5") {
		m["text/javascript"+s] = true
	}
	m["text/jscript"], m["text/livescript"] = true, true
	return m
}()

// prepare is "prepare the script element". l is the parser that stopped at the
// element, or nil. Inline scripts run at once.
func (w *Window) prepare(n *dom.Node, l *docLoader) {
	o := w.obj(n).(*node)
	if n.HostFlag() || n.Document() != w.doc.n {
		return
	}
	href, external := n.GetAttributeNS("", "src")
	if n.NamespaceURI == dom.SVG {
		href, external = n.GetAttributeNS("", "href")
		if !external {
			href, external = n.GetAttributeNS(dom.XLink, "href")
		}
	}
	async := n.HasAttributeNS("", "async")
	if l != nil {
		o.forceAsync = !async
	}
	if w.silent() {
		return
	}
	text, kind := childText(n), scriptType(n)
	if !external && text == "" || !n.Connected() || kind == "" {
		return
	}
	if l != nil {
		o.forceAsync = false
	}
	n.SetHostFlag(true)
	if kind == "classic" && n.HasAttributeNS("", "nomodule") {
		return
	}
	if !external && !w.inlineAllowed("script-src-elem", n, text) {
		return
	}
	if f, ok := n.GetAttributeNS("", "for"); ok && kind == "classic" {
		if e, ok := n.GetAttributeNS("", "event"); ok {
			e = lower(strings.Trim(e, " \t\n\f\r"))
			if lower(strings.Trim(f, " \t\n\f\r")) != "window" || e != "onload" && e != "onload()" {
				return
			}
		}
	}
	w.flushSheets()
	if !external && kind != "importmap" {
		text = w.atLine(n, text)
	}
	s := &script{w: w, n: n, doc: n.Document(), module: kind == "module", from: external}
	fail := func() { w.post(func() error { w.fire(n, "error", false, false); return nil }) }
	if external {
		u, err := w.resolve(s.doc, href)
		if kind == "importmap" || href == "" || err != nil {
			fail()
			return
		}
		s.url = u.Href()
	} else {
		s.url = s.doc.Info.URL
	}
	if kind == "importmap" {
		w.report(w.modules.register(text, w.base(s.doc)))
		return
	}
	if !external && !s.module {
		s.text, s.ready = text, true
		if l != nil && l.p != nil && l.nesting <= 1 && w.sheets.blocking > 0 {
			s.order, s.delay = l.unblock, w.delayLoad()
			l.blocked = s
			return
		}
		s.run()
		return
	}

	// It runs later. What becomes ready calls order.
	s.delay = w.delayLoad()
	switch {
	case async || o.forceAsync:
		s.order = s.run
	case l == nil:
		w.ordered = append(w.ordered, s)
		s.order = w.runOrdered
	case s.module || n.HasAttributeNS("", "defer"):
		l.deferred = append(l.deferred, s)
		s.order = l.advance
	default:
		l.blocked = s
		s.order = l.unblock
	}
	r := Request{URL: s.url, Destination: "script", Nonce: o.Nonce(), Integrity: getAttr(n, "integrity"), ReferrerPolicy: getAttr(n, "referrerpolicy"),
		ParserInserted: l != nil, Mode: "no-cors", Credentials: "include"}
	if v, ok := n.GetAttributeNS("", "crossorigin"); ok || s.module {
		r.Mode, r.Credentials = "cors", "same-origin"
		if lower(v) == "use-credentials" {
			r.Credentials = "include"
		}
	}
	done := func(ok bool) {
		s.ready, s.failed = true, !ok
		s.order()
	}
	if s.module {
		w.modules.start(s, r, text, done)
		return
	}
	charset := getAttr(n, "charset")
	w.fetch(r, func(res *Response, body []byte, err error) {
		if err == nil && res.Status/100 != 2 {
			err = fmt.Errorf("status %d", res.Status)
		}
		if err == nil {
			s.muted = res.CrossOrigin
			s.text = decodeText(body, res.ContentType, charset, s.doc.Info.Encoding)
		}
		done(err == nil)
	})
}

// maxPadding bounds the line ends that stand in front of inline scripts.
const maxPadding = 16 << 20

// atLine puts the text of an inline script on its line of the document, for
// errors and stacks to name. The engine has no other way to say it.
func (w *Window) atLine(n *dom.Node, text string) string {
	k := int(n.Line) - 1
	if k <= 0 || k > maxPadding-w.padding {
		return text
	}
	w.padding += k
	return strings.Repeat("\n", k) + text
}

func (w *Window) runOrdered() {
	for len(w.ordered) > 0 && w.ordered[0].ready {
		s := w.ordered[0]
		w.ordered = w.ordered[1:]
		s.run()
	}
}

// delayLoad holds the load event back until the function is called.
func (w *Window) delayLoad() func() {
	w.delays++
	called, load := false, w.load
	return func() {
		if !called && load == w.load { // else that is over
			called = true
			w.delays--
			if w.load != nil {
				w.load.advance()
			}
		}
	}
}

// decodeText is "UTF-8 decode" with the labels that may override it.
func decodeText(b []byte, contentType, label, fallback string) string {
	e := encoding.UTF8
	for _, l := range []string{fallback, label, charsetOf(contentType)} {
		if v, ok := encoding.Lookup(l); ok {
			e = v
		}
	}
	s, _ := encoding.Decode(b, e)
	return s
}

func charsetOf(contentType string) string {
	_, params, _ := strings.Cut(contentType, ";")
	for p := range strings.SplitSeq(params, ";") {
		if k, v, ok := strings.Cut(p, "="); ok && lower(strings.TrimSpace(k)) == "charset" {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

// run is "execute the script element".
func (s *script) run() {
	w, d := s.w, s.w.doc
	if s.delay != nil {
		defer s.delay()
	}
	if s.doc != d.n {
		return
	}
	if s.failed {
		w.fire(s.n, "error", false, false)
		return
	}
	if w.depth >= maxEvents {
		w.host.Console("error", "too many scripts inside each other")
		return
	}
	w.depth++
	if s.from || s.module {
		w.quiet++
	}
	if s.module {
		w.evaluate(s)
	} else {
		old := d.current
		if d.current = s.n; s.n.Root() != d.n {
			d.current = nil
		}
		err := w.rt.Scope(func() error {
			_, err := w.rl.Eval(s.url, s.text)
			return err
		})
		s.text = ""
		d.current = old
		if err != nil && s.muted && !errors.Is(err, js.ErrInterrupted) {
			w.reportMuted()
		} else {
			w.report(err)
		}
		w.report(w.rt.Checkpoint())
	}
	if s.from || s.module {
		w.quiet--
	}
	w.depth--
	if s.from {
		w.fire(s.n, "load", false, false)
	}
}

// fetch gets a resource and calls done in a task.
func (w *Window) fetch(r Request, done func(*Response, []byte, error)) {
	w.fetchWithin(r, maxScript, 0, done)
}

// fetchWithin is fetch with a limit for the size, and one for the time unless
// that is 0.
func (w *Window) fetchWithin(r Request, size int64, limit time.Duration, done func(*Response, []byte, error)) {
	if !w.allows(r) {
		w.host.Console("error", "the content security policy forbids "+r.URL)
		w.loop.Post(js.SourceNetwork, func() error { done(nil, nil, errors.New("forbidden")); return nil })
		return
	}
	end, ctx := w.loop.Begin(), w.ctx
	go func() {
		defer end()
		within := ctx
		if limit > 0 {
			var cancel context.CancelFunc
			within, cancel = context.WithTimeout(ctx, limit)
			defer cancel()
		}
		res, b, err := w.get(within, r, size)
		w.loop.Post(js.SourceNetwork, func() error {
			if ctx.Err() == nil {
				done(res, b, err)
			}
			return nil
		})
	}()
}

// get is fetch that waits.
func (w *Window) get(ctx context.Context, r Request, size int64) (*Response, []byte, error) {
	res, err := w.host.Fetch(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	if res.Body == nil {
		return res, nil, nil
	}
	defer res.Body.Close()
	stop := context.AfterFunc(ctx, func() { res.Body.Close() })
	defer stop()
	b, err := io.ReadAll(io.LimitReader(res.Body, size+1))
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case err == nil && int64(len(b)) > size:
		err = errors.New("too large")
	}
	return res, b, err
}

// modules is the module map with the import map. A module is compiled as soon
// as it arrives, and its imports are fetched next, so that the engine finds all
// of them when it links. Only import() of something new waits for the network.
type modules struct {
	w        *Window
	all      map[string]*module
	inline   map[string]*url.URL // base URLs of inline modules by name
	imports  map[string]*string
	scopes   map[string]map[string]*string
	resolved map[string]bool
}

type module struct {
	url    string
	done   bool
	m      *js.Module // nil if the engine loaded it itself
	err    error      // why it cannot run
	thrown *js.Ref    // the value of err, which outlives the task
	lost   bool       // it could not be fetched
	deps   []*module
	notify []func()
}

const maxModules = 5000

// start gets the graph of a script element.
func (m *modules) start(s *script, r Request, text string, done func(ok bool)) {
	w := m.w
	if s.from {
		s.root = m.want(s.url, "", r)
	} else {
		if m.inline == nil {
			m.inline = map[string]*url.URL{}
		}
		name := fmt.Sprintf("%s#inline-module-%d", s.doc.Info.URL, len(m.inline)+1)
		m.inline[name] = w.base(s.doc)
		s.root = &module{url: name}
		m.compiled(s.root, "", text, r)
	}
	// Walk the graph without recursion, as it can be a long chain.
	seen := map[*module]bool{s.root: true}
	list := []*module{s.root}
	waiting, walking, lost := 1, false, false
	var walk func()
	walk = func() {
		if walking {
			return
		}
		walking = true
		for len(list) > 0 {
			v := list[0]
			list = list[1:]
			if !v.done {
				v.notify = append(v.notify, func() { list = append(list, v); walk() })
				continue
			}
			waiting--
			lost = lost || v.lost
			if s.root.err == nil {
				s.root.err, s.root.thrown = v.err, v.thrown
			}
			for _, d := range v.deps {
				if !seen[d] {
					seen[d] = true
					waiting++
					list = append(list, d)
				}
			}
		}
		walking = false
		if waiting == 0 {
			waiting = -1
			done(!lost)
		}
	}
	// Even an inline module without imports runs later.
	end := w.loop.Begin()
	w.post(func() error { walk(); return nil })
	end()
}

// want returns the entry for a URL and fetches it if it is new.
func (m *modules) want(u, kind string, r Request) *module {
	if v := m.all[u]; v != nil {
		return v
	}
	if m.all == nil {
		m.all = map[string]*module{}
	}
	v := &module{url: u}
	if len(m.all) >= maxModules {
		v.done, v.lost = true, true
		return v
	}
	m.all[u] = v
	r.URL, r.Mode = u, "cors"
	if kind == "json" {
		r.Destination = "json"
	}
	m.w.fetch(r, func(res *Response, b []byte, err error) {
		if v.done {
			return // import() was faster
		}
		if err == nil {
			err = checkModule(res, kind)
		}
		if err != nil {
			v.lost = true
			m.w.host.Console("error", "module "+u+": "+err.Error())
			m.finish(v)
			return
		}
		r.Integrity = ""
		m.compiled(v, kind, decodeText(b, "", "", ""), r)
	})
	return v
}

func checkModule(res *Response, kind string) error {
	if res.Status/100 != 2 {
		return fmt.Errorf("status %d", res.Status)
	}
	t, _, _ := strings.Cut(res.ContentType, ";")
	t = lower(strings.TrimSpace(t))
	media, _, _ := mime.ParseMediaType(t)
	if kind == "json" && (media == "application/json" || media == "text/json" || strings.HasSuffix(media, "+json")) || kind == "" && javascript[t] {
		return nil
	}
	return fmt.Errorf("the type %q is not right for a module", t)
}

func (m *modules) finish(v *module) {
	v.done = true
	for _, f := range v.notify {
		f()
	}
	v.notify = nil
}

// compiled takes the source of a module and asks for its imports.
func (m *modules) compiled(v *module, kind, src string, r Request) {
	meta := v.url
	if b := m.inline[v.url]; b != nil {
		meta = b.Href()
	}
	v.m, v.err = m.w.rl.CompileModule(v.url, meta, kind, src)
	var x *js.Exception
	if errors.As(v.err, &x) {
		if v.thrown, v.err = m.w.rt.NewRef(nil, x.Value); v.err == nil {
			v.err = errors.New(x.Error())
		}
	}
	if v.err == nil {
		for _, i := range v.m.Imports {
			u, err := m.resolve(i.Specifier, v.url)
			if err == nil && i.Kind != "" && i.Kind != "json" {
				err = js.TypeErrorf("modules of the type %q are not supported", i.Kind)
			}
			if err != nil {
				v.err = err
				break
			}
			v.deps = append(v.deps, m.want(u, i.Kind, r))
		}
	}
	m.finish(v)
}

// failure is why a module cannot run, for use in this task.
func (w *Window) failure(v *module) error {
	if v.thrown != nil {
		if x, ok := v.thrown.Value(); ok {
			return w.rl.NewException(x)
		}
	}
	return v.err
}

// evaluate runs a module script.
func (w *Window) evaluate(s *script) {
	err := w.failure(s.root)
	if err == nil {
		err = w.rt.Scope(func() error {
			if s.root.m == nil {
				_, err := w.rl.Import(s.root.url, s.root.url)
				return err
			}
			_, err := s.root.m.Evaluate()
			return err // a failure later is an unhandled rejection
		})
	}
	w.report(err)
	w.report(w.rt.Checkpoint())
}

// loader is what the engine asks for modules.
type loader struct{ all *agent }

func (l loader) Resolve(rl *js.Realm, specifier, referrer string) (string, error) {
	return l.all.of(rl).modules.resolve(specifier, referrer)
}

// Load runs for import() of a module that nobody asked for before, and for the
// imports of that. It waits, so nothing else in the page runs meanwhile.
func (l loader) Load(rl *js.Realm, u, kind string) (string, error) {
	w := l.all.of(rl)
	m := &w.modules
	v := m.all[u]
	if v != nil && v.done {
		if v.err != nil {
			return "", w.failure(v)
		}
		return "", js.TypeErrorf("the module %s could not be loaded", u)
	}
	r := Request{URL: u, Destination: "script", Mode: "cors", Credentials: "same-origin"}
	if kind == "json" {
		r.Destination = "json"
	}
	if w.scope != nil {
		return w.scope.load(r, kind)
	}
	if !w.allows(r) {
		return "", js.TypeErrorf("the content security policy forbids %s", u)
	}
	type result struct {
		res *Response
		b   []byte
		err error
	}
	c, ctx := make(chan result, 1), w.ctx
	go func() {
		res, b, err := w.get(ctx, r, maxScript)
		c <- result{res, b, err}
	}()
	select {
	case x := <-c:
		if x.err == nil {
			x.err = checkModule(x.res, kind)
		}
		if x.err != nil {
			return "", js.TypeErrorf("the module %s could not be loaded: %v", u, x.err)
		}
		if v == nil {
			v = &module{url: u}
			if m.all == nil {
				m.all = map[string]*module{}
			}
			m.all[u] = v
		}
		m.finish(v)
		return decodeText(x.b, "", "", ""), nil
	case <-w.rt.Context().Done():
		return "", js.ErrInterrupted
	}
}

// resolve is "resolve a module specifier".
func (m *modules) resolve(specifier, referrer string) (string, error) {
	base := m.inline[referrer]
	if base == nil {
		var err error
		if base, err = url.Parse(referrer, nil); err != nil {
			base = m.w.base(m.w.doc.n)
		} else if referrer == m.w.doc.n.Info.URL {
			base = m.w.base(m.w.doc.n) // a classic script or a handler in the document
		}
	}
	as := urlLike(specifier, base)
	name := specifier
	if as != nil {
		name = as.Href()
	}
	if m.resolved == nil {
		m.resolved = map[string]bool{}
	}
	if len(m.resolved) < maxModules {
		m.resolved[name] = true
	}
	from := base.Href()
	for _, scope := range slices.Backward(slices.Sorted(maps.Keys(m.scopes))) {
		if scope == from || strings.HasSuffix(scope, "/") && strings.HasPrefix(from, scope) {
			if u, err := lookupImport(m.scopes[scope], name, as); u != "" || err != nil {
				return u, err
			}
		}
	}
	if u, err := lookupImport(m.imports, name, as); u != "" || err != nil {
		return u, err
	}
	if as != nil {
		return as.Href(), nil
	}
	return "", js.TypeErrorf("the module specifier %q is not a relative or absolute URL and no import map has it", specifier)
}

func urlLike(s string, base *url.URL) *url.URL {
	s = js.USVString(s)
	if !strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "./") && !strings.HasPrefix(s, "../") {
		base = nil
	}
	u, err := url.Parse(s, base)
	if err != nil {
		return nil
	}
	return u
}

func lookupImport(m map[string]*string, name string, as *url.URL) (string, error) {
	best := ""
	if _, ok := m[name]; ok {
		best = name
	} else {
		for k := range m {
			if strings.HasSuffix(k, "/") && strings.HasPrefix(name, k) && len(k) > len(best) && (as == nil || special(as)) {
				best = k
			}
		}
	}
	if best == "" {
		return "", nil
	}
	to := m[best]
	if to == nil {
		return "", js.TypeErrorf("the import map blocks %q", name)
	}
	if best == name {
		return *to, nil
	}
	base, err := url.Parse(*to, nil)
	if err == nil {
		if u, err := url.Parse(name[len(best):], base); err == nil && strings.HasPrefix(u.Href(), base.Href()) {
			return u.Href(), nil
		}
	}
	return "", js.TypeErrorf("the import map gives no URL for %q", name)
}

// register adds an import map. What is there already wins, and what was
// resolved stays as it is.
func (m *modules) register(text string, base *url.URL) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		if json.Valid([]byte(text)) {
			return js.TypeErrorf("the import map is not an object")
		}
		return &js.Error{Kind: js.SyntaxError, Message: "the import map is not JSON: " + err.Error()}
	}
	object := func(raw json.RawMessage, what string) (o map[string]json.RawMessage, err error) {
		if raw = bytes.TrimSpace(raw); len(raw) == 0 {
			return nil, nil
		}
		if raw[0] != '{' || json.Unmarshal(raw, &o) != nil {
			return nil, js.TypeErrorf("%s in the import map is not an object", what)
		}
		return o, nil
	}
	merge := func(to map[string]*string, from map[string]json.RawMessage) map[string]*string {
		if to == nil {
			to = map[string]*string{}
		}
		for k, raw := range from {
			if k == "" {
				continue
			}
			dir := strings.HasSuffix(k, "/")
			if u := urlLike(k, base); u != nil {
				k = u.Href()
			}
			if _, ok := to[k]; ok || m.resolved[k] {
				continue
			}
			to[k] = nil
			var s string
			if json.Unmarshal(raw, &s) == nil && len(raw) > 0 && raw[0] == '"' {
				if u := urlLike(s, base); u != nil && (!dir || strings.HasSuffix(u.Href(), "/")) {
					to[k] = ptr(u.Href())
				}
			}
		}
		return to
	}
	imports, err := object(top["imports"], "imports")
	if err != nil {
		return err
	}
	scopes, err := object(top["scopes"], "scopes")
	if err != nil {
		return err
	}
	parsed := map[string]map[string]json.RawMessage{}
	for k, raw := range scopes {
		if parsed[k], err = object(raw, "a scope"); err != nil {
			return err
		}
	}
	m.imports = merge(m.imports, imports)
	for k, o := range parsed {
		u, err := url.Parse(js.USVString(k), base)
		if err != nil {
			continue
		}
		if m.scopes == nil {
			m.scopes = map[string]map[string]*string{}
		}
		m.scopes[u.Href()] = merge(m.scopes[u.Href()], o)
	}
	return nil
}

// special tells whether a URL has a scheme such as https.
func special(u *url.URL) bool {
	return slices.Contains([]string{"http:", "https:", "ws:", "wss:", "ftp:", "file:"}, u.Protocol())
}
