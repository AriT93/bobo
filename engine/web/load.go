package web

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/encoding"
	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

// docLoader takes a document from its first byte to its load event. All of it
// happens in tasks, and a task parses for a short time only.
type docLoader struct {
	w *Window
	d *document
	p *html.Parser // nil for XML

	input    []string // decoded and not parsed
	eof      bool     // no more input will come
	started  bool     // Process has to run before more input
	finished bool     // Finish was called
	queued   bool
	gone     bool
	open     bool // made by document.open

	nesting  int     // scripts that run now
	blocked  *script // the parser waits for it
	deferred []*script
	stage    stage
}

type stage uint8

const (
	parsing   stage = iota
	deferring       // scripts that run after parsing
	waiting         // for what delays the load event
	loaded
)

// slice is how long a task parses.
const slice = 50 * time.Millisecond

// Source is a document to load.
type Source struct {
	URL, ContentType, Referrer string
	Policies                   []string // values of Content-Security-Policy
	Body                       io.Reader
}

const maxDocument = 64 << 20

// Load replaces the document. It returns at once, and the document loads in
// the loop. The channel is closed after the load event.
func (p *Page) Load(s Source) <-chan struct{} {
	w := p.w
	done := make(chan struct{})
	end := w.loop.Begin()
	// Before what the host asks for next.
	w.loop.Post(js.SourceUser, func() error {
		w.loaded = append(w.loaded, done)
		kind, _, _ := strings.Cut(lower(s.ContentType), ";")
		kind = strings.TrimSpace(kind)
		d := dom.NewDocument()
		d.Info.URL, d.Info.ContentType = s.URL, "text/html"
		xml := kind == "application/xhtml+xml" || kind == "text/xml" || kind == "application/xml" || strings.HasSuffix(kind, "+xml")
		if d.Info.XML = xml; xml || kind != "" {
			d.Info.ContentType = kind
		}
		if err := w.setDocument(d); err != nil {
			return err
		}
		w.doc.referrer = s.Referrer
		if err := w.setPolicy(s.Policies); err != nil {
			return err
		}
		l := w.newLoader(w.doc, !xml)
		prefix := ""
		if !xml && kind != "" && kind != "text/html" {
			prefix = "<html><head><meta name=\"color-scheme\" content=\"light dark\"></head><body><pre>"
		}
		go l.read(s, prefix, end)
		return nil
	})
	return done
}

// read decodes the body on its own goroutine and hands it over in pieces.
func (l *docLoader) read(s Source, prefix string, end func()) {
	defer end()
	body := io.LimitReader(s.Body, maxDocument)
	post := func(text, name string, last bool) {
		l.w.loop.Post(js.SourceNetwork, func() error {
			if name != "" {
				l.d.n.Info.Encoding = name
			}
			if prefix != "" {
				text = escapeText.Replace(text)
			}
			l.input = append(l.input, prefix[:len(prefix)*b2i(name != "")]+text)
			l.eof = l.eof || last
			return l.pump()
		})
	}
	first := make([]byte, encoding.PrescanLimit)
	n, err := io.ReadFull(body, first)
	first = first[:n]
	fallback := encoding.Windows1252
	if l.p == nil {
		fallback = encoding.UTF8
	}
	enc := encoding.Sniff(first, encoding.SniffOptions{Label: charsetOf(s.ContentType), Default: fallback}).Encoding
	dec := enc.NewDecoder(encoding.DecoderOptions{})
	out, _ := dec.Decode(nil, first, true)
	post(string(out), enc.Name(), false)
	buf := make([]byte, parseChunk)
	for err == nil {
		n, err = io.ReadFull(body, buf)
		if out, _ = dec.Decode(out[:0], buf[:n], true); len(out) > 0 {
			post(string(out), "", false)
		}
	}
	if err != io.EOF && err != io.ErrUnexpectedEOF {
		text := "the document ended early: " + err.Error()
		l.w.loop.Post(js.SourceNetwork, func() error { l.w.host.Console("error", text); return nil })
	}
	out, _ = dec.Decode(out[:0], nil, false)
	post(string(out), "", true)
}

var escapeText = strings.NewReplacer("&", "&amp;", "<", "&lt;")

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// newLoader starts to load into d. Whatever loaded before ends.
func (w *Window) newLoader(d *document, markup bool) *docLoader {
	l := &docLoader{w: w, d: d}
	d.loader = l
	if markup {
		l.p = html.NewParser(html.Options{Scripting: d.inWindow(), DeclarativeShadowRoots: true, Document: d.n})
	}
	d.ready = api.DocumentReadyStateLoading
	if d.inWindow() {
		if w.cancel != nil {
			w.cancel()
		}
		w.ctx, w.cancel = context.WithCancel(context.Background())
		w.load, w.ordered, w.delays, w.sheets.preferred = l, nil, 0, ""
	}
	return l
}

func (l *docLoader) schedule() {
	if !l.queued {
		l.queued = true
		l.w.post(func() error { l.queued = false; return l.pump() })
	}
}

// parse runs the parser with the flag that tells the hooks about it.
func (l *docLoader) parse(f func() (html.Status, error)) (html.Status, error) {
	old := l.w.parsing
	l.w.parsing = true
	defer func() { l.w.parsing = old }()
	return f()
}

// pump parses what there is, until a script blocks or the time is up.
func (l *docLoader) pump() error {
	start := time.Now()
	for l.stage == parsing && !l.gone && l.blocked == nil && l.nesting == 0 {
		if l.w.rt.Interrupted() || time.Since(start) > slice {
			l.schedule()
			return nil
		}
		if l.p == nil {
			if !l.eof {
				return nil
			}
			if err := l.parseXML(); err != nil {
				return err
			}
			continue
		}
		var status html.Status
		var err error
		switch {
		case l.started:
			l.started = false
			status, err = l.parse(l.p.Process)
		case len(l.input) > 0:
			text := l.input[0]
			l.input = l.input[1:]
			status, err = l.parse(func() (html.Status, error) { return l.p.Feed([]byte(text)) })
		case l.eof && !l.finished:
			l.finished = true
			status, err = l.parse(l.p.Finish)
		default:
			return nil
		}
		if err != nil {
			return err
		}
		l.after(status)
	}
	return nil
}

// after deals with what stopped the parser.
func (l *docLoader) after(status html.Status) {
	if l.d.inWindow() {
		l.w.flushSheets()
	}
	switch status {
	case html.Paused:
		l.stopped(l.p.Script())
	case html.Done:
		if !l.gone {
			l.parsed()
		}
	}
}

// stopped is the end tag of a script.
func (l *docLoader) stopped(n *dom.Node) {
	l.w.report(l.w.rt.Checkpoint())
	l.during(func() { l.w.prepare(n, l) })
	l.w.report(l.w.rt.Checkpoint())
}

// during runs a script at the insertion point.
func (l *docLoader) during(f func()) {
	l.p.Done()
	l.started = true
	l.p.Begin()
	l.nesting++
	f()
	l.nesting--
	l.p.End()
}

// unblock runs the script that the parser waits for. Another may follow.
func (l *docLoader) unblock() {
	s := l.blocked
	if s == nil || !s.ready || l.nesting > 0 || l.gone || l.w.sheets.blocking > 0 {
		return
	}
	l.blocked = nil
	l.during(s.run)
	l.schedule()
}

// parsed is "the end" of parsing.
func (l *docLoader) parsed() {
	d := l.d
	if d.loader == l {
		d.loader = nil
	}
	l.input = nil
	l.ready(api.DocumentReadyStateInteractive)
	if !d.inWindow() {
		d.ready = api.DocumentReadyStateComplete
		l.stage = loaded
		return
	}
	l.stage = deferring
	l.w.flushSheets()
	l.advance()
}

func (l *docLoader) ready(s api.DocumentReadyState) {
	if l.d.ready != s {
		l.d.ready = s
		l.w.fire(l.d.n, "readystatechange", false, false)
	}
}

// advance goes on after parsing, as far as scripts let it.
func (l *docLoader) advance() {
	w := l.w
	if l.gone || w.load != l {
		return
	}
	if l.stage == deferring {
		for len(l.deferred) > 0 {
			s := l.deferred[0]
			if !s.ready || w.sheets.blocking > 0 {
				return
			}
			if w.rt.Interrupted() {
				w.post(func() error { l.advance(); return nil })
				return
			}
			l.deferred = l.deferred[1:]
			s.run()
			if l.gone || l.stage != deferring {
				return
			}
		}
		l.stage = waiting
		end := w.delayLoad()
		w.post(func() error {
			if !l.gone {
				w.fire(l.d.n, "DOMContentLoaded", true, false)
			}
			end()
			return nil
		})
	}
	if l.stage == waiting && w.delays == 0 {
		l.stage = loaded
		w.post(func() error {
			if l.gone || w.load != l {
				return nil
			}
			if w.delays > 0 { // a script came in between
				l.stage = waiting
				return nil
			}
			l.ready(api.DocumentReadyStateComplete)
			e := &event{w: w}
			e.init("load", api.EventInit{})
			e.Trusted, e.Host = true, e
			w.dispatch(&e.Event, &w.own, l.d.n)
			p := &pageTransitionEvent{event: event{w: w}}
			p.init("pageshow", api.EventInit{})
			p.Trusted, p.Host = true, p
			w.dispatch(&p.Event, &w.own, l.d.n)
			w.settled()
			return nil
		})
	}
}

// settled tells those that wait for the load event.
func (w *Window) settled() {
	for _, c := range w.loaded {
		close(c)
	}
	w.loaded = nil
}

// abort is "abort a document": nothing more is parsed or loaded.
func (d *document) abort() {
	l := d.w.load
	if d.loader != nil {
		l = d.loader
	}
	if l == nil || l.d != d || l.gone || l.stage == loaded {
		return
	}
	l.stop()
	d.ready = api.DocumentReadyStateComplete
	d.w.settled()
}

func (l *docLoader) stop() {
	l.gone, l.input, l.blocked, l.deferred = true, nil, nil, nil
	if l.d.loader == l {
		l.d.loader = nil
	}
	if l.d.inWindow() && l.w.cancel != nil {
		l.w.cancel()
	}
}

// parseXML parses a whole XML document. Its scripts run after that.
func (l *docLoader) parseXML() error {
	w := l.w
	src := strings.Join(l.input, "")
	l.input = nil
	_, err := l.parse(func() (html.Status, error) { return html.Done, w.parseXML(l.d.n, src) })
	if err != nil {
		w.report(err)
	}
	var list []*dom.Node
	for n := l.d.n.FirstChild; n != nil; n = n.Next(l.d.n) {
		if isScript(n) {
			list = append(list, n)
		}
	}
	l.stage = deferring
	for _, n := range list {
		w.obj(n).(*node).forceAsync = false
		if !n.HasAttributeNS("", "src") && scriptType(n) == "classic" {
			// Keep the order with external ones.
			s := &script{w: w, n: n, doc: l.d.n, url: l.d.n.Info.URL, ready: true, text: childText(n)}
			if text := s.text; text == "" || !w.inlineAllowed("script-src-elem", n, text) {
				continue
			}
			n.SetHostFlag(true)
			l.deferred = append(l.deferred, s)
			continue
		}
		l.inOrder(n)
	}
	l.stage = parsing
	l.parsed()
	return nil
}

// inOrder prepares a script of an XML document so that it runs with the
// deferred ones.
func (l *docLoader) inOrder(n *dom.Node) {
	l.w.prepare(n, l)
	if s := l.blocked; s != nil {
		l.blocked = nil
		l.deferred = append(l.deferred, s)
		s.order = l.advance
	}
}

// The dynamic markup members of Document.

func (d *document) Open(idl.Optional[string], idl.Optional[string]) (api.Document, error) {
	if !d.n.HTMLDocument() {
		return nil, ex(dom.InvalidStateError)
	}
	l := d.loader
	if l != nil && l.nesting > 0 {
		return d, nil
	}
	w := d.w
	if l := w.load; l != nil && l.d == d && l.stage != loaded || d.loader != nil {
		if d.loader != nil {
			d.loader.stop()
		} else {
			l.stop()
		}
	}
	dom.WalkShadows(d.n, func(n *dom.Node) {
		if e := n.Events(false); e != nil {
			e.Clear()
		}
		if t, ok := n.Wrapper.(targeter); ok {
			t.events().handlers = nil
		}
	})
	if d.inWindow() {
		w.own.Clear()
		w.handlers = nil
	}
	if err := d.n.ReplaceAll(nil); err != nil {
		return nil, ex(err)
	}
	d.n.Mode = dom.NoQuirks
	l = w.newLoader(d, true)
	l.open = true
	return d, nil
}

func (d *document) Open2(ref, name, features string) (api.Window, error) {
	if !d.inWindow() {
		return nil, idl.NewDOMException("InvalidAccessError", "the document has no window")
	}
	return d.w.Open(ref, name, features)
}

func (d *document) Close() error {
	if !d.n.HTMLDocument() {
		return ex(dom.InvalidStateError)
	}
	if l := d.loader; l != nil && l.open {
		l.eof = true
		if l.nesting == 0 {
			return l.pump()
		}
		l.schedule()
	}
	return nil
}

func (d *document) Writeln(text ...string) error { return d.Write(append(text, "\n")...) }

// Write is document.write. It parses at once and runs the scripts in the text.
func (d *document) Write(text ...string) error {
	if !d.n.HTMLDocument() {
		return ex(dom.InvalidStateError)
	}
	w, l := d.w, d.loader
	if w.load != nil && w.load.d == d && w.load.gone && l == nil {
		return nil // it was aborted
	}
	if l == nil || l.p == nil || l.nesting == 0 && !l.open {
		if d.inWindow() && w.quiet > 0 {
			w.host.Console("warn", "document.write in an external script that is not part of parsing does nothing")
			return nil
		}
		if _, err := d.Open(idl.Optional[string]{}, idl.Optional[string]{}); err != nil {
			return err
		}
		l = d.loader
	}
	if w.writes >= maxWrites {
		w.host.Console("error", "too many calls of document.write inside each other")
		return nil
	}
	w.writes++
	defer func() { w.writes-- }()
	s := js.USVString(strings.Join(text, ""))
	for first := true; first || len(s) > 0; first = false {
		k := min(len(s), parseChunk)
		l.p.Insert(s[:k])
		s = s[k:]
		for !l.gone && l.blocked == nil {
			status, err := l.parse(l.p.Process)
			if err != nil {
				return err
			}
			l.after(status)
			if w.rt.Interrupted() {
				return js.ErrInterrupted
			}
			if status != html.Paused {
				break
			}
		}
		if l.gone {
			return nil
		}
	}
	return nil
}

// SerializeOptions says what Serialize keeps and adds.
type SerializeOptions struct {
	Scripts bool // script elements and event handler attributes
	Labels  bool // on links. See label
}

// Lazy tells whether an IntersectionObserver has had a target. Any goroutine
// may ask.
func (p *Page) Lazy() bool { return p.w.lazy.Load() }

// Serialize gives the document as HTML, or as XML if it is that.
func (p *Page) Serialize(o SerializeOptions) (string, error) {
	d := p.w.doc.n
	if !o.Scripts || o.Labels {
		c, err := d.CloneNode(true)
		if err != nil {
			return "", err
		}
		if o.Labels {
			p.w.label(c)
		}
		if !o.Scripts {
			strip(c)
		}
		d = c
	}
	if d.Info.XML {
		return serializeXML(d, true)
	}
	var b strings.Builder
	err := html.Serialize(&b, d, html.SerializeOptions{Scripting: o.Scripts, SerializableShadowRoots: true})
	return b.String(), err
}

const (
	linkLabel = "data-bobo-link-label"
	maxLabels = 16 << 20 // text read for labels. Links can be in each other
)

// label sets linkLabel in a copy of the document as Capture of
// internal/engine/pagejs does.
func (w *Window) label(c *dom.Node) {
	v, budget := w.view(), maxLabels
	for n := w.doc.n; n != nil && c != nil; n, c = n.Next(w.doc.n), c.Next(nil) {
		if n.Type != dom.ElementNode || n.DataAtom != atom.A || !n.HasAttribute("href") {
			continue
		}
		c.RemoveAttribute(linkLabel)
		if n.NamespaceURI != dom.HTML || budget <= 0 {
			continue
		}
		text, all := "", n.TextContent()
		boxes, err := v.ClientRects(n)
		shown := len(boxes) > 0
		if !shown && err == nil {
			var display string
			display, err = v.ResolvedValue(n, "", "display")
			shown = display == "contents"
		}
		if shown && err == nil {
			text, err = v.InnerText(n)
		}
		if err != nil {
			return
		}
		if budget -= len(all) + len(text); text != all {
			c.SetAttribute(linkLabel, text)
		}
	}
}

func strip(top *dom.Node) {
	list := []*dom.Node{top}
	for len(list) > 0 {
		r := list[len(list)-1]
		list = list[:len(list)-1]
		for n := r.FirstChild; n != nil; {
			next := n.Next(r)
			if isScript(n) {
				for next != nil && n.Contains(next) {
					next = next.Next(r)
				}
				n.Remove()
			} else if n.Type == dom.ElementNode {
				for i := len(n.Attributes) - 1; i >= 0; i-- {
					if a := n.Attributes[i]; a.Namespace == "" && strings.HasPrefix(a.Key, "on") {
						n.RemoveAttributeNS("", a.Key)
					}
				}
				if n.Content != nil {
					list = append(list, n.Content)
				}
				if n.Shadow != nil {
					list = append(list, n.Shadow)
				}
			}
			n = next
		}
	}
}

// Title, URL and Document are for the host, inside a task.
func (p *Page) Title() string           { return p.w.doc.Title() }
func (p *Page) URL() string             { return p.w.doc.n.Info.URL }
func (p *Page) Document() *dom.Document { return p.w.doc.n }

// Report shows an error that a script did not catch to the page and then to
// the host.
func (p *Page) Report(err error) { p.w.report(err) }

// Settle waits until the document has loaded and is quiet: the loop has nothing
// to do for a while, or it goes on without requests and without changing the
// document, like a clock that nobody sees. It returns false when ctx ends.
func (p *Page) Settle(ctx context.Context, loaded <-chan struct{}, quiet time.Duration) bool {
	select {
	case <-loaded:
	case <-ctx.Done():
		return false
	}
	var version uint64
	since := time.Now()
	tick := time.NewTicker(max(quiet/10, 5*time.Millisecond))
	defer tick.Stop()
	for {
		if p.Loop.Idle(2*quiet) >= quiet/4 {
			return true
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return false
		}
		if p.Loop.Idle(2*quiet) > 0 {
			continue // a look at the version would end that
		}
		c := make(chan uint64, 1)
		p.Loop.Post(js.SourceUser, func() error { c <- p.w.doc.n.Version(); return nil })
		select {
		case v := <-c:
			if v != version || p.Loop.Waiting() {
				version, since = v, time.Now()
			} else if time.Since(since) >= quiet {
				return true
			}
		case <-ctx.Done():
			return false
		}
	}
}
