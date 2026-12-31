// Package layout answers questions about how a document is rendered: computed
// and resolved style, rendered text, boxes, geometry and hit testing. It lays
// out but does not paint.
//
// A View belongs to one goroutine, as its document does.
package layout

import (
	"errors"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/style"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/url"
)

// ErrTooMuchWork is returned when a layout needs more steps than
// Options.MaxWork.
var ErrTooMuchWork = errors.New("layout: document needs too much work to lay out")

// DefaultMaxWork is the work limit of one layout, counted in boxes, text
// pieces and float comparisons. A page of 1 MB takes a few percent of it.
const DefaultMaxWork = 20_000_000

// MaxDepth is how deep boxes nest. Elements below it are not rendered. The
// HTML parser never builds a tree this deep, but scripts can.
const MaxDepth = 600

// Options configures a View. The zero value is a 1024 by 768 screen.
type Options struct {
	// Width and Height are the viewport in CSS pixels.
	Width, Height float64
	// DevicePixelRatio is what resolution media queries see.
	DevicePixelRatio    float64
	Dark, ReducedMotion bool
	// Scripting is set when the page runs scripts.
	Scripting bool
	// URL is the base URL of the document.
	URL string
	// Load returns the text of a linked or imported style sheet, and its URL.
	// It must not block: return false for a sheet that has not arrived, and
	// call SheetsChanged when it has. Without it only style elements count.
	Load sheet.Fetch
	// Sheets lists the author sheets that apply, in order. With it the view looks
	// at no style and link elements and does not use Load. Call SheetsChanged
	// when the answer changes.
	Sheets func() []Sheet
	// ImageSize returns the natural size of an img, video or image input, in
	// CSS pixels.
	ImageSize func(el *dom.Node) (w, h float64, ok bool)
	// Image resolves an already loaded image without requiring layout to decode it.
	// Replaced elements pass an empty URL and their element so the host can use
	// its selected source (including srcset and picture). CSS url() passes its
	// sheet-resolved URL and the styled element.
	Image func(url string, el *dom.Node) (Picture, bool)
	// Measurer measures text. The default uses the embedded fonts.
	Measurer Measurer
	// Check is called regularly during layout. An error stops the layout, and
	// the query returns it. Use it to cancel or to set a deadline.
	Check func() error
	// MaxWork limits one layout. Zero means DefaultMaxWork.
	MaxWork int
}

// Picture is an opaque decoded image handle. Layout only reads its natural size.
type Picture interface{ NaturalSize() (w, h float64) }

// View is a document as it is rendered in one viewport. It keeps what it
// computes until the tree, a sheet or the viewport changes.
type View struct {
	doc  *dom.Document
	opts Options

	// vertical is set once a style has a vertical writing mode.
	vertical bool

	engine *style.Engine
	quirks bool
	// sheets are the author sheets the engine has, in order.
	sheets []Sheet
	parsed map[sheetKey]*sheet.Sheet
	// disabled holds the CSSOM disabled flags set by SetSheetDisabled.
	disabled map[*dom.Node]bool

	added []style.AddedRule

	version uint64
	// dirty is set when nothing that was computed can be used. Otherwise the
	// rest tells what has to be done again.
	dirty, sheetsDirty bool
	blind              bool // the document does not tell of changes
	all                bool // the styles of all elements
	marks              map[*dom.Node]mark
	redo               map[*dom.Node]bool // the boxes of these
	content            map[*dom.Node]bool // the boxes in these
	renumber           map[*dom.Node]bool // the boxes of the children of these

	tree             *tree
	placed           bool
	failed           error
	scrollX, scrollY float64
	elementScroll    map[*dom.Node][2]float64
	hits             []target
	// keepText makes layout keep the placed text. It is set by the first
	// DisplayList, so that a page that nobody draws does not pay for it.
	keepText bool
}

// Sheet is a style sheet of a document. Host is set for one in a shadow tree.
type Sheet struct {
	*sheet.Sheet
	Host  *dom.Node
	Media string
	// Base is the URL of a sheet with URLs relative to itself.
	Base string
}

// RuleAdded tells that r was put at the end of s. This is cheaper than
// SheetsChanged.
func (v *View) RuleAdded(s *sheet.Sheet, r sheet.Rule) {
	if v.engine != nil && !v.sheetsDirty {
		v.added = append(v.added, style.AddedRule{Sheet: s, Rule: r})
	}
}

type sheetKey struct{ url, text string }

// NewView returns a view of doc.
func NewView(doc *dom.Document, o Options) *View {
	if o.Width <= 0 {
		o.Width = 1024
	}
	if o.Height <= 0 {
		o.Height = 768
	}
	if !(o.DevicePixelRatio > 0) {
		o.DevicePixelRatio = 1
	}
	o.Width, o.Height = clamp(o.Width), clamp(o.Height)
	if o.Measurer == nil {
		o.Measurer = NewMeasurer()
	}
	if o.MaxWork <= 0 {
		o.MaxWork = DefaultMaxWork
	}
	v := &View{doc: doc, opts: o, sheetsDirty: true, dirty: true, parsed: map[sheetKey]*sheet.Sheet{},
		disabled: map[*dom.Node]bool{}, elementScroll: map[*dom.Node][2]float64{}}
	v.settle()
	v.watch()
	return v
}

// Document returns the document of the view.
func (v *View) Document() *dom.Document { return v.doc }

// Viewport returns the viewport size.
func (v *View) Viewport() (w, h float64) { return v.opts.Width, v.opts.Height }

// SetViewport changes the viewport size.
func (v *View) SetViewport(w, h float64) {
	w, h = clamp(max(w, 0)), clamp(max(h, 0))
	if w != v.opts.Width || h != v.opts.Height {
		v.opts.Width, v.opts.Height = w, h
		v.environmentChanged()
	}
}

// SetDevicePixelRatio changes the device pixel ratio.
func (v *View) SetDevicePixelRatio(r float64) {
	if r > 0 && r != v.opts.DevicePixelRatio {
		v.opts.DevicePixelRatio = r
		v.environmentChanged()
	}
}

// Environment is what media queries see.
func (v *View) Environment() sheet.Environment {
	env := sheet.DefaultEnvironment()
	env.Width, env.Height, env.Resolution = v.opts.Width, v.opts.Height, v.opts.DevicePixelRatio
	env.Dark, env.ReducedMotion = v.opts.Dark, v.opts.ReducedMotion
	if v.opts.Scripting {
		env.Scripting = "enabled"
	}
	return env
}

func (v *View) environmentChanged() {
	if v.engine != nil {
		v.engine.SetEnvironment(v.Environment())
	}
	v.drop()
}

// Invalidate drops styles and layout. Call it for changes that the document's
// version does not count: element states such as hover, focus or checkedness,
// values of form controls, image sizes that arrived, and nodes changed by
// writing their fields, as the parser does with text.
func (v *View) Invalidate() { v.dirty = true }

// SheetsChanged makes the view read every style sheet again. Call it when a
// sheet that Load did not have arrives, or a sheet changes.
func (v *View) SheetsChanged() {
	if v.opts.Sheets == nil {
		clear(v.parsed)
		v.sheets, v.engine = nil, nil
	}
	v.sheetsDirty, v.dirty = true, true
}

// SetSheetDisabled sets the CSSOM disabled flag of the sheet of a style or
// link element.
func (v *View) SetSheetDisabled(el *dom.Node, disabled bool) {
	if v.disabled[el] != disabled {
		if disabled {
			v.disabled[el] = true
		} else {
			delete(v.disabled, el)
		}
		v.dirty = true
	}
}

func (v *View) drop() {
	v.tree, v.placed, v.failed, v.hits = nil, false, nil, nil
	v.all, v.marks = false, map[*dom.Node]mark{}
	v.settle()
}

// sync brings the style engine up to date with the document.
func (v *View) sync() error {
	ver := v.doc.Version()
	if !v.dirty && ver == v.version && len(v.added) == 0 {
		return v.failed
	}
	v.dirty = v.dirty || v.blind
	quirks := v.doc.Mode == dom.Quirks
	if v.engine == nil || quirks != v.quirks {
		v.quirks = quirks
		o := style.Options{Environment: v.Environment(), Quirks: quirks}
		o.ResolveURL = func(base, ref string) string {
			if base == "" {
				base = v.opts.URL
			}
			if base == "" {
				return ref
			}
			return resolveURL(base, ref)
		}
		v.engine = style.New(o)
		v.sheets = nil
		v.sheetsDirty = true
	}
	var refs []Sheet
	if v.opts.Sheets == nil {
		refs = v.collect()
	} else {
		refs = v.opts.Sheets()
	}
	if v.sheetsDirty || !slices.Equal(refs, v.sheets) {
		v.engine.ClearSheets()
		v.added = nil
		for _, r := range refs {
			if r.Host != nil {
				v.engine.AddSheet(r.Sheet, style.Author, r.Host, r.Media, r.Base)
			} else {
				v.engine.AddSheet(r.Sheet, style.Author, nil, r.Media, r.Base)
			}
		}
		v.sheets, v.sheetsDirty, v.dirty = refs, false, true
	}
	if len(v.added) > 0 {
		some, all := v.engine.AddRules(v.added)
		v.added, v.all = nil, v.all || all
		for _, el := range some {
			v.mark(el.(*dom.Node), markSelf)
		}
	}
	v.version = ver
	if v.dirty {
		v.engine.Invalidate()
		v.drop()
		v.dirty = false
		return nil
	}
	v.engine.ResetMatches()
	l := v.newLayouter()
	err := v.guard(&l.work, func() { v.restyle(&l.work) })
	v.all = false
	clear(v.marks)
	return err
}

// maxSheetBytes bounds the text of all sheets of a document.
const maxSheetBytes = 32 << 20

// collect returns the document's style sheets in tree order, shadow trees
// included (HTML §4.2.4 and §4.2.6, CSSOM §6.2).
func (v *View) collect() []Sheet {
	var out []Sheet
	used := 0
	preferred := ""
	stack := []*dom.Node{v.doc}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for c := n.LastChild; c != nil; c = c.PrevSibling {
			if c.Type == dom.ElementNode {
				stack = append(stack, c)
			}
		}
		if n.Shadow != nil {
			stack = append(stack, n.Shadow)
		}
		if n.Type != dom.ElementNode || n.Data != "style" && n.Data != "link" || n.NamespaceURI != dom.HTML && (n.Data != "style" || n.NamespaceURI != dom.SVG) {
			continue
		}
		if t, _ := n.GetAttribute("type"); t != "" && !strings.EqualFold(t, "text/css") {
			continue
		}
		var host *dom.Node
		if root := n.Root(); root.Type == dom.ShadowRootNode {
			host = root.Host
		}
		alternate := false
		href := ""
		if n.Data == "link" {
			rel, _ := n.GetAttribute("rel")
			tokens := strings.Fields(strings.ToLower(rel))
			href, _ = n.GetAttribute("href")
			if !slices.Contains(tokens, "stylesheet") || href == "" || n.HasAttribute("disabled") || v.opts.Load == nil {
				continue
			}
			alternate = slices.Contains(tokens, "alternate")
		}
		// Titles name sets of sheets. Only one set applies: the one of the
		// first titled sheet that is not an alternate.
		title := ""
		if host == nil {
			title, _ = n.GetAttribute("title")
		}
		if preferred == "" && !alternate {
			preferred = title
		}
		if alternate && (title == "" || title != preferred) || title != "" && title != preferred || v.disabled[n] {
			continue
		}
		var text, at string
		if n.Data == "style" {
			var b strings.Builder
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == dom.TextNode && b.Len() <= maxSheetBytes-used {
					b.WriteString(c.Data)
				}
			}
			text, at = b.String(), v.opts.URL
		} else {
			var ok bool
			if at, text, ok = v.opts.Load(v.opts.URL, href); !ok {
				continue
			}
		}
		if text == "" || len(text) > maxSheetBytes-used {
			continue
		}
		used += len(text)
		key := sheetKey{at, text}
		s := v.parsed[key]
		if s == nil {
			o := sheet.Options{Quirks: v.quirks}
			s = sheet.Parse(text, o)
			if v.opts.Load != nil {
				sheet.LoadImports(s, at, o, v.opts.Load)
			}
			if len(v.parsed) >= 256 {
				clear(v.parsed)
			}
			v.parsed[key] = s
		}
		media, _ := n.GetAttribute("media")
		out = append(out, Sheet{Sheet: s, Host: host, Media: media, Base: at})
	}
	return out
}

// connected reports whether n is in the view's document.
func (v *View) connected(n *dom.Node) bool {
	return n != nil && n.Document() == v.doc && n.Connected()
}

// Style returns the computed style of an element, or nil for a node that is
// not an element of the document. It needs no layout. Use ResolvedValue for
// what getComputedStyle returns.
func (v *View) Style(el *dom.Node) *style.Computed {
	if el == nil || el.Type != dom.ElementNode || !v.connected(el) {
		return nil
	}
	v.sync() // after an error the styles are made anew
	return v.engine.Style(el)
}

// PseudoStyle returns the computed style of a pseudo-element such as
// "::before".
func (v *View) PseudoStyle(el *dom.Node, pseudo string) *style.Computed {
	if v.Style(el) == nil {
		return nil
	}
	return v.engine.PseudoStyle(el, pseudo)
}

// styleOf returns the layout style of a computed style.
func (v *View) styleOf(c *style.Computed) *sty {
	s, _ := c.Layout.(*sty)
	if s == nil {
		s = extract(c)
		c.Layout = s
	}
	v.vertical = v.vertical || s.writingMode != horizontalTB
	return s
}

// ScrollTo sets the scroll position of the viewport.
func (v *View) ScrollTo(x, y float64) {
	v.scrollX, v.scrollY = clamp(max(x, 0)), clamp(max(y, 0))
	v.placed, v.hits = false, nil
}

// Scroll returns the scroll position of the viewport.
func (v *View) Scroll() (x, y float64) { return v.scrollX, v.scrollY }

// SetElementScroll sets the scroll position of a scroll container.
func (v *View) SetElementScroll(el *dom.Node, x, y float64) {
	if len(v.elementScroll) >= 1000 {
		for n := range v.elementScroll {
			if !v.connected(n) {
				delete(v.elementScroll, n)
			}
		}
	}
	v.elementScroll[el] = [2]float64{clamp(max(x, 0)), clamp(max(y, 0))}
	v.placed, v.hits = false, nil
}

// ElementScroll returns the scroll position of an element.
func (v *View) ElementScroll(el *dom.Node) (x, y float64) {
	p := v.elementScroll[el]
	return p[0], p[1]
}

func resolveURL(base, ref string) string {
	b, err := url.Parse(base, nil)
	if err != nil {
		return ref
	}
	u, err := url.Parse(ref, b)
	if err != nil {
		return ref
	}
	return u.Href()
}
