// Package style computes the styles of elements: it runs the cascade over a
// set of style sheets and turns the winning declarations into computed
// values.
//
// An Engine caches what it computes. After a change to the tree, to attributes or
// to element states call Invalidate, and every style is computed again on demand.
// Or ask Dependencies what the change can reach, and call Restyle and Forget. An Engine is not safe for concurrent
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
	// ResolveURL resolves a URL of a computed value. base is that of the sheet
	// with the declaration, or "" for the document's. It may be nil.
	ResolveURL func(base, ref string) string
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
	base  string // for URLs, or "" for the document's
	size  int    // of its rules in the index
}

// Engine computes styles.
type Engine struct {
	opts    Options
	env     sheet.Environment
	sources []source
	index   *index
	matcher selector.Matcher

	styles map[selector.Element]Styles
	// pseudos are those that are not in styles.
	pseudos map[selector.Element]map[string]*Computed
	// shared finds the style of an element that is alike.
	shared             map[uint64][]*shared
	nshared, heritages int
	found              matches
	// root is the computed style of the document element, for rem and rlh.
	root *Computed
}

// Styles are the styles of an element. Those of ::before and ::after are nil
// when no rule sets their content.
type Styles struct{ Element, Before, After *Computed }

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
	e.unshare()
	e.Invalidate()
}

func (e *Engine) unshare() { e.shared, e.nshared = map[uint64][]*shared{}, 0 }

// AddSheet appends a sheet in document order. host is the shadow host when
// the sheet belongs to a shadow tree. media is the media attribute of the
// element that brought the sheet in, or "". base is the sheet's URL when its
// URLs are relative to that. Load imports before adding.
func (e *Engine) AddSheet(s *sheet.Sheet, origin Origin, host selector.Element, media, base string) {
	var m sheet.MediaList
	if media != "" {
		m = sheet.ParseMediaText(media)
	}
	e.sources = append(e.sources, source{sheet: s, origin: origin, host: host, media: m, base: base})
	e.index = nil
	e.unshare()
	e.Invalidate()
}

// AddedRule is a rule at the end of a sheet of the engine.
type AddedRule struct {
	Sheet *sheet.Sheet
	Rule  sheet.Rule
}

// AddRules adds rules that were put at the end of their sheets. It returns the
// elements whose styles are known and may be others now, or true for all.
func (e *Engine) AddRules(list []AddedRule) (some []selector.Element, all bool) {
	x := e.index
	if x == nil {
		e.Invalidate()
		return nil, true
	}
	x.added, x.other = &bucket{}, false
	for _, a := range list {
		for i := range e.sources {
			if e.sources[i].sheet == a.Sheet {
				x.add(e, i, []sheet.Rule{a.Rule})
			}
		}
	}
	b := x.added
	x.added = nil
	x.rank()
	if x.other {
		e.unshare()
	}
	if x.other || b.host != nil || b.slotted != nil || b.part != nil || b.rest != nil {
		return nil, true
	}
	if b.ids == nil && b.classes == nil && b.tags == nil {
		return nil, false
	}
	for el := range e.styles {
		hit := false
		b.candidates(el, func(*entry) { hit = true })
		if hit {
			some = append(some, el)
		}
	}
	return some, false
}

// Dependencies tells what the selectors of all sheets look at.
func (e *Engine) Dependencies() *selector.Dependencies {
	e.build()
	return &e.index.deps
}

// SetEnvironment changes the viewport and device that styles are for.
func (e *Engine) SetEnvironment(env sheet.Environment) {
	e.env = env
	e.index = nil
	e.unshare()
	e.Invalidate()
}

// Invalidate drops every computed style.
func (e *Engine) Invalidate() {
	e.styles = map[selector.Element]Styles{}
	e.pseudos = map[selector.Element]map[string]*Computed{}
	e.root = nil
	e.matcher.Reset()
}

// ResetMatches drops what matching found out about the tree, but no style. Call
// it after a change, before Restyle.
func (e *Engine) ResetMatches() { e.matcher.Reset() }

// Known returns the styles of an element if they were computed.
func (e *Engine) Known(el selector.Element) (Styles, bool) {
	s, ok := e.styles[el]
	return s, ok
}

// Forget drops the styles of an element. Drop those of all below it too.
func (e *Engine) Forget(el selector.Element) {
	delete(e.styles, el)
	delete(e.pseudos, el)
}

// Restyle computes the styles of an element again. Those of its ancestors must be
// up to date.
func (e *Engine) Restyle(el selector.Element) Styles {
	old := e.styles[el]
	delete(e.pseudos, el)
	var parent *Computed
	if p := flatParent(el); p != nil {
		parent = e.Style(p)
	}
	s := e.style(el, parent, old)
	e.styles[el] = s
	return s
}

// ChildrenKeep reports whether children of an element whose style was c and is d
// keep theirs. Those that UsesParent is true for do not.
func (c *Computed) ChildrenKeep(d *Computed) bool { return c.heritage == d.heritage }

// UsesParent reports whether a property that does not inherit took the value of
// the parent.
func (c *Computed) UsesParent() bool { return len(c.taken) > 0 }

func (e *Engine) style(el selector.Element, parent *Computed, old Styles) (s Styles) {
	m := e.match(el, "")
	s.Element = e.compute(el, "", parent, old.Element, m.el)
	if m.content[0] {
		s.Before = e.compute(el, "::before", s.Element, old.Before, m.before)
	}
	if m.content[1] {
		s.After = e.compute(el, "::after", s.Element, old.After, m.after)
	}
	return s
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
	return e.Styles(el).Element
}

// Styles returns the styles of an element.
func (e *Engine) Styles(el selector.Element) Styles {
	if s, ok := e.styles[el]; ok {
		return s
	}
	// Compute ancestors first, without recursion.
	chain := []selector.Element{el}
	var parent *Computed
	for p := flatParent(el); p != nil && len(chain) < maxTreeDepth; p = flatParent(p) {
		if s, ok := e.styles[p]; ok {
			parent = s.Element
			break
		}
		chain = append(chain, p)
	}
	var s Styles
	for i := len(chain) - 1; i >= 0; i-- {
		s = e.style(chain[i], parent, Styles{})
		e.styles[chain[i]] = s
		parent = s.Element
	}
	return s
}

// SetCheck sets a function that is called regularly while selectors are
// matched. It may panic to stop. Call Invalidate then.
func (e *Engine) SetCheck(f func()) { e.matcher.Check = f }

// PseudoStyle returns the style of a pseudo-element such as "::before".
func (e *Engine) PseudoStyle(el selector.Element, pseudo string) *Computed {
	pseudo = syntax.Lower(pseudo)
	s := e.Styles(el)
	switch {
	case pseudo == "::before" && s.Before != nil:
		return s.Before
	case pseudo == "::after" && s.After != nil:
		return s.After
	}
	c := e.pseudos[el][pseudo]
	if c == nil {
		c = e.compute(el, pseudo, s.Element, nil, e.match(el, pseudo).el)
		if e.pseudos[el] == nil {
			e.pseudos[el] = map[string]*Computed{}
		}
		if len(e.pseudos[el]) < 32 { // a script chooses the names
			e.pseudos[el][pseudo] = c
		}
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
