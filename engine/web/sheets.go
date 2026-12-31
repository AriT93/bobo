package web

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/url"
	"golang.org/x/net/html/atom"
)

// This file loads style sheets (HTML §4.2.4, §4.2.6 and §4.2.7) and keeps the
// list of those that apply (CSSOM §6.2). The host decides over the requests.

const (
	maxSheet      = 8 << 20  // bytes of one sheet
	maxSheetBytes = 32 << 20 // of all that a document loads
	maxSheetLoads = 1000     // requests of a document
)

// sheetTime is how long a sheet may take. Then it counts as failed, and what
// waits for it goes on.
var sheetTime = 10 * time.Second

// sheets are the style sheets of the window's document.
type sheets struct {
	owners map[*dom.Node]bool // style and link elements in the document
	// dirty are the style elements whose text changed, in order. The parser may
	// still be in one of them.
	dirty  []*dom.Node
	posted bool
	stale  bool // the lists have to be made again
	list   []layout.Sheet
	trees  map[*dom.Node][]*styleSheet // those of elements, by the root
	// adopting is set once a tree has adopted sheets.
	adopting  bool
	preferred string // title of the preferred set
	blocking  int    // loads that scripts wait for
	loads     int
	bytes     int
	parsed    map[string]*sheet.Sheet // by text, for equal style elements
}

// styleSheet is a CSSStyleSheet.
type styleSheet struct {
	w         *Window
	owner     *dom.Node // or nil
	parent    *styleSheet
	href      string // of a linked or imported one
	base      string
	title     string
	media     sheet.MediaList
	disabled  bool
	opaque    bool // the page may not see the rules
	shared    bool // others use s too
	s         *sheet.Sheet
	text      string
	importing *sheet.Import // that brought it
	imports   map[*sheet.Import]*styleSheet

	constructed *dom.Document // of the constructor
	adopted     int           // how often trees use it
	rules       *ruleList
	mediaObj    *mediaList
}

// sheetLoad brings a sheet and what it imports to an element.
type sheetLoad struct {
	w       *Window
	n       *node
	sheets  *sheets
	until   time.Time // the limit for all of it
	pending int
	failed  bool
	imports int
	blocks  bool // scripts wait for it
	delay   func()
	gone    bool // it is not wanted any more
	alt     bool // an alternate sheet
	quiet   bool // the element hears nothing
}

func isStyle(n *dom.Node) bool {
	return n.Is(atom.Style) || n.Type == dom.ElementNode && n.NamespaceURI == dom.SVG && n.Data == "style"
}

func isSheetOwner(n *dom.Node) bool { return n.Is(atom.Link) || isStyle(n) }

// resetSheets is for a new document.
func (w *Window) resetSheets() {
	w.sheets = &sheets{owners: map[*dom.Node]bool{}, parsed: map[string]*sheet.Sheet{}}
	d := w.doc.n
	w.sheets.stale = true
	d.Info.Watchers = append(d.Info.Watchers, func(c dom.Change) bool {
		n := c.Node
		if d == w.doc.n {
			w.observe()
		}
		if w.sheets.adopting && c.Kind >= dom.ChangedShadow {
			w.sheets.stale = true // a shadow root with sheets can be in it
		}
		if c.Kind == dom.ChangedText {
			n = n.Parent
		}
		if d == w.doc.n && len(w.sheets.owners) > 0 && c.Kind != dom.ChangedAttribute && n != nil && w.sheets.owners[n] && isStyle(n) {
			w.restyle(n)
		}
		return true
	})
}

// restyle notes that the text of a style element changed.
func (w *Window) restyle(n *dom.Node) {
	s := w.sheets
	if k := len(s.dirty); k > 0 && s.dirty[k-1] == n || slices.Contains(s.dirty, n) {
		return
	}
	s.dirty = append(s.dirty, n)
	if !s.posted {
		s.posted = true
		w.post(func() error { w.sheets.posted = false; w.flushSheets(); return nil })
	}
}

// flushSheets updates the style elements that changed. One that the parser is
// in waits.
func (w *Window) flushSheets() {
	s := w.sheets
	if len(s.dirty) == 0 {
		return
	}
	var open *dom.Node
	if l := w.doc.loader; l != nil && l.p != nil {
		open = l.p.Current()
	}
	list := s.dirty
	s.dirty = nil
	for _, n := range list {
		if n == open {
			s.dirty = append(s.dirty, n)
		} else if s.owners[n] {
			w.updateStyle(n)
		}
	}
}

// own takes a style or link element that came into the document.
func (w *Window) ownSheet(n *dom.Node) {
	if n.Document() != w.doc.n || !n.Connected() {
		return
	}
	w.sheets.owners[n] = true
	if isStyle(n) {
		w.obj(n).(based).base().parsed = w.parsing
		w.restyle(n)
	} else {
		w.updateLink(n, w.parsing)
	}
}

func (w *Window) disownSheet(n *dom.Node) {
	delete(w.sheets.owners, n)
	w.dropSheet(w.obj(n).(based).base())
}

// dropSheet takes the sheet of an element away and ends its load.
func (w *Window) dropSheet(o *node) {
	if o.loading != nil {
		o.loading.end()
		o.loading = nil
	}
	if o.sheet != nil {
		o.sheet.owner, o.sheet = nil, nil
		w.sheetsChanged()
	}
}

func (w *Window) sheetsChanged() {
	w.sheets.stale = true
	if w.layout.of == w.doc.n {
		w.layout.SheetsChanged()
	}
	w.observe()
}

func cssType(n *dom.Node) bool {
	t, _, _ := strings.Cut(getAttr(n, "type"), ";")
	return strings.TrimSpace(t) == "" || lower(strings.TrimSpace(t)) == "text/css"
}

// updateStyle is "update a style block".
func (w *Window) updateStyle(n *dom.Node) {
	o := w.obj(n).(based).base()
	w.dropSheet(o)
	text := childText(n)
	if !cssType(n) || !w.inlineAllowed("style-src-elem", n, text) {
		return
	}
	l := w.newSheetLoad(o)
	l.add(&styleSheet{w: w, owner: n, base: w.base(n.Document()).Href(), text: text})
	if l.pending > 1 && o.parsed && w.load.stage == parsing {
		l.block()
	}
	w.post(func() error { l.arrived(); return nil })
}

func sheetLimit() time.Time { return time.Now().Add(sheetTime) }

func (w *Window) newSheetLoad(o *node) *sheetLoad {
	o.loading = &sheetLoad{w: w, n: o, sheets: w.sheets, until: sheetLimit(), delay: w.delayLoad(), pending: 1}
	return o.loading
}

// block makes scripts wait, if the sheet applies to this window.
func (l *sheetLoad) block() {
	env := l.w.view().Environment()
	if !l.alt && sheet.ParseMediaText(getAttr(l.n.n, "media")).Matches(&env) {
		l.blocks = true
		l.sheets.blocking++
	}
}

// updateLink fetches what a link element names, if it is a style sheet.
func (w *Window) updateLink(n *dom.Node, byParser bool) {
	o := w.obj(n).(*node)
	rel := strings.Fields(lower(getAttr(n, "rel")))
	href := getAttr(n, "href")
	alt := slices.Contains(rel, "alternate")
	if !slices.Contains(rel, "stylesheet") {
		w.dropSheet(o)
		// What a page wants early is fetched when it is used. But many pages
		// make a style sheet of the element when it has loaded.
		if href != "" && (slices.Contains(rel, "preload") || slices.Contains(rel, "modulepreload")) {
			end := w.delayLoad()
			w.post(func() error { w.fire(n, "load", false, false); end(); return nil })
		}
		return
	}
	if href == "" || !cssType(n) || n.HasAttributeNS("", "disabled") || alt && getAttr(n, "title") == "" {
		w.dropSheet(o)
		return
	}
	if o.loading != nil {
		o.loading.end() // the sheet stays until the next one is there
	}
	l := w.newSheetLoad(o)
	l.alt = alt
	u, err := w.resolve(n.Document(), href)
	if err != nil {
		l.failed = true
		w.post(func() error { l.arrived(); return nil })
		return
	}
	if byParser {
		l.block()
	}
	s := &styleSheet{w: w, owner: n, href: u.Href(), base: u.Href()}
	l.fetch(s, getAttr(n, "integrity"), byParser, func(ok bool) {
		w.dropSheetOnly(o)
		if ok {
			l.add(s)
		}
	})
}

// dropSheetOnly leaves the load alone.
func (w *Window) dropSheetOnly(o *node) {
	l := o.loading
	o.loading = nil
	w.dropSheet(o)
	o.loading = l
}

// fetch gets the text of s.
func (l *sheetLoad) fetch(s *styleSheet, integrity string, byParser bool, done func(ok bool)) {
	w, n := l.w, l.n.n
	r := Request{URL: s.href, Destination: "style", Mode: "no-cors", Credentials: "include", Integrity: integrity,
		Nonce: l.n.Nonce(), ReferrerPolicy: getAttr(n, "referrerpolicy"), ParserInserted: byParser}
	if v, ok := n.GetAttributeNS("", "crossorigin"); ok {
		r.Mode, r.Credentials = "cors", "same-origin"
		if lower(v) == "use-credentials" {
			r.Credentials = "include"
		}
	}
	if w.sheets.loads >= maxSheetLoads || w.sheets.bytes >= maxSheetBytes {
		w.host.Console("error", "the page has too many style sheets")
		w.post(func() error { l.failed = true; done(false); l.arrived(); return nil })
		return
	}
	w.sheets.loads++
	w.fetchWithin(r, maxSheet, max(time.Until(l.until), 1), func(res *Response, body []byte, err error) {
		if l.gone {
			return
		}
		if err == nil {
			err = l.take(s, res, body)
		}
		if err != nil {
			w.host.Console("error", "style sheet "+s.href+": "+err.Error())
			l.failed = true
		}
		done(err == nil)
		l.arrived()
	})
}

// take checks a response and gives its text to the sheet.
func (l *sheetLoad) take(s *styleSheet, res *Response, body []byte) error {
	w := l.w
	d := w.doc.n
	if res.Status/100 != 2 {
		return errors.New("the status is not a success")
	}
	t, _, _ := strings.Cut(res.ContentType, ";")
	// In quirks mode another type does for a sheet of the same origin.
	if lower(strings.TrimSpace(t)) != "text/css" && (d.Mode != dom.Quirks || res.CrossOrigin || !sameOrigin(s.href, d.Info.URL)) {
		return errors.New("the type is not text/css")
	}
	if w.sheets.bytes += len(body); w.sheets.bytes > maxSheetBytes {
		return errors.New("the page has too many style sheets")
	}
	env := d.Info.Encoding
	if v := getAttr(l.n.n, "charset"); v != "" {
		env = v
	}
	s.text = syntax.Decode(body, charsetOf(res.ContentType), env, func(label string, b []byte) (string, bool) {
		return decodeText(b, "", label, ""), true
	})
	s.opaque = res.CrossOrigin
	if res.URL != "" {
		s.base = res.URL
	}
	return nil
}

// add compiles the sheet of the element, puts it into the document and asks for
// what it imports.
func (l *sheetLoad) add(s *styleSheet) {
	w, n := l.w, s.owner
	s.media = sheet.ParseMediaText(getAttr(n, "media"))
	if n.Root() == w.doc.n {
		s.title = getAttr(n, "title")
	}
	if s.title != "" && !l.alt && w.sheets.preferred == "" {
		w.sheets.preferred = s.title
	}
	s.disabled = l.alt && !l.n.enabled || s.title != "" && s.title != w.sheets.preferred && !l.n.enabled
	s.compile()
	l.n.sheet = s
	l.wants(s, []string{s.base})
	w.sheetsChanged()
}

func (s *styleSheet) options() sheet.Options {
	return sheet.Options{Quirks: s.w.doc.n.Mode == dom.Quirks}
}

// compile parses the text. Equal sheets without imports share the result.
func (s *styleSheet) compile() {
	if s.text == "" { // a script is about to fill it
		s.s = sheet.Parse("", s.options())
		return
	}
	p := s.w.sheets.parsed
	key := s.text
	if s.options().Quirks {
		key = "quirks" + key
	}
	if s.s = p[key]; s.s != nil {
		s.shared = true
		return
	}
	s.s = sheet.Parse(s.text, s.options())
	if len(s.s.Imports) == 0 && len(p) < 256 {
		p[key], s.shared = s.s, true
	}
}

// wants fetches the imports of s. chain has the addresses around it.
func (l *sheetLoad) wants(s *styleSheet, chain []string) {
	if l.w.page.opt.AllowHeavyResources && !s.disabled {
		l.w.fonts(s)
	}
	for _, im := range s.s.Imports {
		l.fetchImport(s, im, chain)
	}
}

func (l *sheetLoad) fetchImport(s *styleSheet, im *sheet.Import, chain []string) {
	u, err := l.w.resolveIn(s.base, im.URL)
	if err != nil || !im.Supported || len(chain) > sheet.MaxImportDepth || l.imports >= sheet.MaxImports || slices.Contains(chain, u) {
		return
	}
	l.imports++
	l.pending++
	c := &styleSheet{w: l.w, parent: s, href: u, base: u, media: im.Media, importing: im}
	l.fetch(c, "", false, func(ok bool) {
		if !ok {
			return
		}
		c.s = sheet.Parse(c.text, c.options())
		im.Base = c.base
		if im.Sheet = c.s; s.imports == nil {
			s.imports = map[*sheet.Import]*styleSheet{}
		}
		s.imports[im] = c
		l.wants(c, append(chain[:len(chain):len(chain)], c.base))
		l.w.sheetsChanged()
	})
}

// arrived counts the sheet or an import. After the last one the element hears
// of it, and scripts go on.
func (l *sheetLoad) arrived() {
	if l.pending--; l.pending > 0 || l.gone {
		return
	}
	name := "load"
	if l.failed {
		name = "error"
	}
	l.release()
	if !l.quiet {
		l.w.fire(l.n.n, name, false, false)
	}
	l.end()
	if l.n.loading == l {
		l.n.loading = nil
	}
}

func (l *sheetLoad) release() {
	if l.blocks {
		l.blocks = false
		w := l.w
		if l.sheets.blocking--; l.sheets.blocking == 0 {
			// Not at once: this can be inside a change of the tree.
			w.post(func() error {
				if w.load != nil {
					w.load.unblock()
					w.load.advance()
				}
				return nil
			})
		}
	}
}

func (l *sheetLoad) end() {
	l.gone = true
	l.release()
	if l.delay != nil {
		f := l.delay
		l.delay = nil
		l.w.post(func() error { f(); return nil })
	}
}

func (w *Window) resolveIn(base, ref string) (string, error) {
	b, err := url.Parse(base, nil)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(js.USVString(ref), b)
	if err != nil {
		return "", err
	}
	return u.Href(), nil
}

func sameOrigin(a, b string) bool {
	x, err := url.Parse(a, nil)
	y, err2 := url.Parse(b, nil)
	return err == nil && err2 == nil && x.Origin() == y.Origin() && x.Origin() != "null"
}

// styleSheets lists the sheets that apply, for the layout.
func (w *Window) styleSheets() []layout.Sheet {
	s := w.sheets
	if !s.stale {
		return s.list
	}
	s.stale, s.list, s.trees = false, nil, map[*dom.Node][]*styleSheet{}
	add := func(host *dom.Node, x *styleSheet) {
		if !x.disabled {
			base := x.base
			if x.owner != nil && x.href == "" {
				base = "" // the document's, which may still change
			}
			s.list = append(s.list, layout.Sheet{Sheet: x.s, Host: host, Media: x.media.String(), Base: base})
		}
	}
	w.eachSheet(func(root *dom.Node, x *styleSheet) {
		s.trees[root] = append(s.trees[root], x)
		add(root.Host, x)
	})
	if s.adopting {
		tree := func(root *dom.Node) {
			if o, ok := root.Wrapper.(based); ok {
				for _, x := range o.base().adopted {
					add(root.Host, x)
				}
			}
		}
		tree(w.doc.n)
		dom.WalkShadows(w.doc.n, func(n *dom.Node) {
			if n.Shadow != nil {
				tree(n.Shadow)
			}
		})
	}
	return s.list
}

// eachSheet visits the sheets of elements in order.
func (w *Window) eachSheet(f func(root *dom.Node, s *styleSheet)) {
	if len(w.sheets.owners) == 0 {
		return
	}
	dom.WalkShadows(w.doc.n, func(n *dom.Node) {
		if !isSheetOwner(n) {
			return
		}
		if o, ok := n.Wrapper.(based); ok && o.base().sheet != nil {
			f(n.Root(), o.base().sheet)
		}
	})
}

// linkChanged follows an attribute of a link or style element.
func (w *Window) sheetAttribute(n *dom.Node, name string, value *string) {
	o := w.obj(n).(based).base()
	if name == "media" && o.sheet != nil {
		o.sheet.media = sheet.ParseMediaText(getAttr(n, "media"))
		w.sheetsChanged()
	}
	if isStyle(n) || !w.sheets.owners[n] {
		return
	}
	switch name {
	case "disabled":
		// Without the attribute even an alternate sheet applies.
		o.enabled = value == nil
		if value != nil {
			w.dropSheet(o)
			return
		}
	case "href", "rel", "type", "crossorigin", "title":
	default:
		return
	}
	w.updateLink(n, false)
}

// The disabled property of link is its attribute, and that of style the flag of
// its sheet.
func (n *node) Disabled() bool { return n.flush() != nil && n.sheet.disabled }
func (n *node) SetDisabled(v bool) error {
	if s := n.flush(); s != nil && s.disabled != v {
		s.disabled = v
		n.w.sheetsChanged()
	}
	return nil
}

func (n *node) flush() *styleSheet {
	n.w.flushSheets()
	return n.sheet
}
