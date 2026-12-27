// Package style computes the styles of elements: it runs the cascade over a
// set of style sheets and turns the winning declarations into computed
// values.
//
// An Engine caches what it computes. Invalidation is coarse: call Invalidate
// after any change to the tree, to attributes or to element states, and every
// style is computed again on demand. An Engine is not safe for concurrent
// use.
package style

import (
	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// Origin is where a style sheet comes from.
type Origin uint8

// Origins, weakest first.
const (
	UserAgent Origin = iota
	User
	Author
)

// Options configures an Engine.
type Options struct {
	// Environment is what media queries and viewport units see. The zero
	// value means sheet.DefaultEnvironment.
	Environment sheet.Environment
	// Quirks selects quirks mode for matching, parsing of style attributes,
	// presentational hints and the user agent sheet.
	Quirks bool
	// BaseURL resolves URLs in computed values. It may be nil.
	BaseURL func(string) string
	// Container evaluates an @container rule for an element. Without it no
	// container query matches.
	Container func(el selector.Element, rule *sheet.Container) bool
	// Language is the document language, used when no lang attribute applies.
	Language string
	// NoUserAgent leaves out the user agent sheet and presentational hints.
	NoUserAgent bool
}

type source struct {
	sheet  *sheet.Sheet
	origin Origin
	// host is the shadow host of the tree the sheet belongs to, or nil for
	// the document.
	host  selector.Element
	media sheet.MediaList
	size  int // of its rules in the index
}

// Engine computes styles.
type Engine struct {
	opts    Options
	env     sheet.Environment
	sources []source
	index   *index
	matcher selector.Matcher

	styles  map[selector.Element]*Computed
	pseudos map[pseudoKey]*Computed
	// root is the computed style of the document element, for rem and rlh.
	root *Computed
}

type pseudoKey struct {
	el     selector.Element
	pseudo string
}

// New returns an engine with the user agent sheet loaded.
func New(o Options) *Engine {
	if o.Environment == (sheet.Environment{}) {
		o.Environment = sheet.DefaultEnvironment()
	}
	e := &Engine{opts: o, env: o.Environment}
	e.matcher.Quirks, e.matcher.Lang = o.Quirks, o.Language
	e.ClearSheets()
	return e
}

// ClearSheets removes all but the user agent sheets.
func (e *Engine) ClearSheets() {
	e.sources = nil
	if !e.opts.NoUserAgent {
		for _, s := range userAgentSheets(e.opts.Quirks) {
			e.sources = append(e.sources, source{sheet: s, origin: UserAgent})
		}
	}
	e.index = nil
	e.Invalidate()
}

// AddSheet appends a sheet in document order. host is the shadow host when
// the sheet belongs to a shadow tree. media is the media attribute of the
// element that brought the sheet in, or "". Load imports before adding.
func (e *Engine) AddSheet(s *sheet.Sheet, origin Origin, host selector.Element, media string) {
	var m sheet.MediaList
	if media != "" {
		m = sheet.ParseMediaText(media)
	}
	e.sources = append(e.sources, source{s, origin, host, m, 0})
	e.index = nil
	e.Invalidate()
}

// AddRule tells that r was put at the end of s, a sheet of the engine.
func (e *Engine) AddRule(s *sheet.Sheet, r sheet.Rule) {
	if e.index != nil {
		for i := range e.sources {
			if e.sources[i].sheet == s {
				e.index.add(e, i, []sheet.Rule{r})
			}
		}
		e.index.rank()
	}
	e.Invalidate()
}

// SetEnvironment changes the viewport and device that styles are for.
func (e *Engine) SetEnvironment(env sheet.Environment) {
	e.env = env
	e.index = nil
	e.Invalidate()
}

// Invalidate drops every computed style.
func (e *Engine) Invalidate() {
	e.styles = map[selector.Element]*Computed{}
	e.pseudos = map[pseudoKey]*Computed{}
	e.root = nil
	e.matcher.Reset()
}

// flatParent is the parent in the flat tree, which styles inherit through.
func flatParent(el selector.Element) selector.Element {
	if s := el.AssignedSlot(); s != nil {
		return s
	}
	if p := el.ParentElement(); p != nil {
		return p
	}
	return el.ShadowHost()
}

// maxTreeDepth stops a DOM with a parent cycle.
const maxTreeDepth = 100000

// Style returns the computed style of an element.
func (e *Engine) Style(el selector.Element) *Computed {
	if c := e.styles[el]; c != nil {
		return c
	}
	// Compute ancestors first, without recursion.
	chain := []selector.Element{el}
	var parent *Computed
	for p := flatParent(el); p != nil && len(chain) < maxTreeDepth; p = flatParent(p) {
		if c := e.styles[p]; c != nil {
			parent = c
			break
		}
		chain = append(chain, p)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		x := chain[i]
		parent = e.compute(x, "", parent)
		e.styles[x] = parent
	}
	return parent
}

// SetCheck sets a function that is called regularly while selectors are
// matched. It may panic to stop. Call Invalidate then.
func (e *Engine) SetCheck(f func()) { e.matcher.Check = f }

// HasContent reports whether any rule that applies to the pseudo-element
// declares content. Without one, ::before and ::after make no box, and the
// caller can skip computing their style.
func (e *Engine) HasContent(el selector.Element, pseudo string) bool {
	for _, b := range e.matched(el, pseudo) {
		for _, d := range b.decls {
			if d.Property != nil && (d.Property.Name == "content" || d.Property.Name == "all") {
				return true
			}
		}
	}
	return false
}

// PseudoStyle returns the style of a pseudo-element such as "::before".
func (e *Engine) PseudoStyle(el selector.Element, pseudo string) *Computed {
	k := pseudoKey{el, syntax.Lower(pseudo)}
	c := e.pseudos[k]
	if c == nil {
		c = e.compute(el, k.pseudo, e.Style(el))
		e.pseudos[k] = c
	}
	return c
}

// Custom returns a registration from @property, if the name has one.
func (e *Engine) registered(name string) *sheet.RegisteredProperty {
	e.build()
	return e.index.registered[name]
}

// FontFaces returns the @font-face rules that apply.
func (e *Engine) FontFaces() []*sheet.Descriptors {
	e.build()
	return e.index.fontFaces
}

// Keyframes returns the @keyframes rule with the name, or nil.
func (e *Engine) Keyframes(name string) *sheet.Keyframes {
	e.build()
	return e.index.keyframes[name]
}

var (
	directionID   = property.Lookup("direction").ID
	writingModeID = property.Lookup("writing-mode").ID
)
