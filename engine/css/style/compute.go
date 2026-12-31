package style

import (
	"math"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
)

type syntaxValue = syntax.Value

func id(name string) property.ID { return property.Lookup(name).ID }

var (
	colorID      = id("color")
	fontSizeID   = id("font-size")
	fontWeightID = id("font-weight")
	lineHeightID = id("line-height")
	displayID    = id("display")
	positionID   = id("position")
	floatID      = id("float")
	overflowXID  = id("overflow-x")
	overflowYID  = id("overflow-y")
	schemeID     = id("color-scheme")
)

// pass computes the style of one element.
type pass struct {
	e      *Engine
	el     selector.Element
	pseudo string
	parent *Computed
	casc   cascaded
	// logical lists the logical properties that have declarations.
	logical []property.ID
	out     *Computed

	// state of each longhand: 1 in progress, 2 done.
	state  map[property.ID]uint8
	custom map[string]*customValue
	stack  []string
	cyclic map[string]bool
	// pending caches the parse of a substituted shorthand.
	pending  map[*sheet.Declaration][]property.Declared
	expanded int
}

// shared is a style and all that it was computed from, for elements alike.
type shared struct {
	c                  *Computed
	heritage           *heritage
	pseudo             string
	rootFont, rootLine float64
	attached           attached
	list               []match
	parentDisplay      string
	root               bool
}

func (s *shared) equal(t *shared, parent *Computed) bool {
	return s.heritage == t.heritage && s.pseudo == t.pseudo && s.rootFont == t.rootFont &&
		s.rootLine == t.rootLine && s.attached == t.attached && s.parentDisplay == t.parentDisplay && s.root == t.root && slices.Equal(s.list, t.list) &&
		!slices.ContainsFunc(s.c.taken, func(x taken) bool { return !parent.Value(x.id).Equal(x.v) })
}

func (s *shared) hash() uint64 {
	const prime = 1099511628211
	h := uint64(14695981039346656037)
	add := func(x uint64) { h = (h ^ x) * prime }
	text := func(s string) {
		for i := range len(s) {
			add(uint64(s[i]))
		}
	}
	if s.heritage != nil {
		add(uint64(s.heritage.id))
	}
	for _, m := range s.list {
		add(uint64(m.n.id))
	}
	text(s.pseudo)
	text(s.attached.hints)
	text(s.attached.style)
	return h
}

// maxShared bounds the styles that are kept for sharing.
const maxShared = 1 << 15

// compute returns the style of el or its pseudo-element from the rules in list.
// old is an earlier style of it, or nil.
func (e *Engine) compute(el selector.Element, pseudo string, parent, old *Computed, list []match) *Computed {
	key := shared{pseudo: pseudo, list: list, root: parent == nil && pseudo == ""}
	if parent != nil {
		key.heritage = parent.heritage
		if key.parentDisplay = parent.Value(displayID).Keyword(); key.parentDisplay == "contents" && pseudo == "" {
			key.parentDisplay = parent.parentDisplay
		}
	}
	if e.root != nil && !key.root {
		key.rootFont, key.rootLine = e.root.lengths.FontSize, e.root.lengths.LineHeight
	}
	if pseudo == "" {
		key.attached = e.attached(el)
	}
	// Only this is looked at.
	if !strings.HasSuffix(key.parentDisplay, "flex") && !strings.HasSuffix(key.parentDisplay, "grid") {
		key.parentDisplay = ""
	}
	h := key.hash()
	for _, s := range e.shared[h] {
		if s.equal(&key, parent) {
			if key.root {
				e.root = s.c
			}
			return s.c
		}
	}
	c := e.computeNew(&key, el, parent)
	// Children keep their styles when what they inherit is the same.
	switch {
	case old != nil && c.heritage != old.heritage && c.heritage.equal(old.heritage):
		c.heritage = old.heritage
	case parent != nil && c.heritage.equal(parent.heritage):
		c.heritage = parent.heritage
	}
	key.c, key.list = c, slices.Clone(list)
	if e.nshared >= maxShared {
		clear(e.shared)
		e.nshared = 0
	}
	if len(e.shared[h]) >= 64 {
		e.shared[h] = nil
	}
	e.shared[h] = append(e.shared[h], &key)
	e.nshared++
	return c
}

// computeNew cascades and computes every property.
func (e *Engine) computeNew(key *shared, el selector.Element, parent *Computed) *Computed {
	pseudo := key.pseudo
	all := append(blocks(key.list), key.attached.blocks(sheet.Options{Quirks: e.opts.Quirks})...)
	e.heritages++
	p := &pass{
		e: e, el: el, pseudo: pseudo, parent: parent, casc: cascade(all), out: &Computed{heritage: &heritage{id: e.heritages}},
		state: map[property.ID]uint8{}, custom: map[string]*customValue{}, cyclic: map[string]bool{},
	}
	out := p.out
	out.lengths = property.DefaultLengths
	env := &e.env
	out.lengths.ViewportWidth, out.lengths.ViewportHeight = env.Width, env.Height
	out.lengths.ContainerWidth, out.lengths.ContainerHeight = env.Width, env.Height
	if parent != nil {
		out.inherited = parent.inherited
		out.custom = parent.custom
		out.lengths.FontSize, out.lengths.LineHeight = parent.lengths.FontSize, parent.lengths.LineHeight
		out.parentDisplay = key.parentDisplay
	}
	root := key.root
	if e.root != nil && !root {
		out.lengths.RootFontSize, out.lengths.RootLineHeight = e.root.lengths.FontSize, e.root.lengths.LineHeight
	}

	// Every declared property, and every inherited one the parent changed.
	todo := []property.ID{fontSizeID, lineHeightID}
	for i := range p.casc.longhands {
		todo = append(todo, i)
	}
	slices.Sort(todo)
	for _, i := range todo {
		if _, ok := logicalMap[i]; ok {
			p.logical = append(p.logical, i)
		}
	}
	p.longhand(directionID)
	p.longhand(writingModeID)
	for _, i := range todo {
		p.longhand(i)
	}
	// Register what inherits, then what has declarations.
	names := make([]string, 0, len(p.casc.custom))
	for n := range p.casc.custom {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		p.variable(n)
	}
	// Registered properties have values without declarations, and those that
	// do not inherit must not show the parent's.
	for n := range e.index.registered {
		p.variable(n)
	}
	out.custom = out.custom.with(p.custom)
	p.fixups(root)
	out.fontSize, out.lineHeight = out.lengths.FontSize, out.lengths.LineHeight
	display := out.Value(displayID).Keyword()
	if display == "contents" {
		display = out.parentDisplay
	}
	out.flex = strings.HasSuffix(display, "flex") || strings.HasSuffix(display, "grid")
	if root {
		e.root = out
	}
	return out
}

// set stores a computed value, copying the inherited map if it changes.
func (p *pass) set(id property.ID, v property.Value) {
	prop := property.ByID(id)
	out := p.out
	if !prop.Inherited {
		if out.own == nil {
			out.own = map[property.ID]property.Value{}
		}
		out.own[id] = v
		return
	}
	old, ok := out.inherited[id]
	if ok && old.Equal(v) {
		return
	}
	// Writing to the parent's map would change the parent.
	if p.state[sharedMarker] == 0 {
		m := make(map[property.ID]property.Value, len(out.inherited)+4)
		for k, x := range out.inherited {
			m[k] = x
		}
		out.inherited = m
		p.state[sharedMarker] = 1
	}
	out.inherited[id] = v
}

// sharedMarker is a state key that no property has.
const sharedMarker = property.ID(math.MaxUint16)

func (p *pass) fromParent(id property.ID) property.Value {
	if p.parent == nil {
		return p.out.initial(property.ByID(id))
	}
	v := p.parent.Value(id)
	if !property.ByID(id).Inherited {
		p.out.taken = append(p.out.taken, taken{id, v})
	}
	return v
}

// candidates merges the declarations of a physical property with those of
// the logical properties that map to it.
func (p *pass) candidates(id property.ID) []candidate {
	l := p.casc.longhands[id]
	wm, dir := "", ""
	merged := false
	for _, other := range p.logical {
		if wm == "" {
			wm, dir = p.out.Value(writingModeID).Keyword(), p.out.Value(directionID).Keyword()
		}
		if physicalID(other, wm, dir) == id {
			if !merged {
				l, merged = slices.Clone(l), true
			}
			l = append(l, p.casc.longhands[other]...)
		}
	}
	if merged {
		slices.SortStableFunc(l, func(a, b candidate) int { return a.seq - b.seq })
	}
	return l
}

// longhand computes one property, once.
func (p *pass) longhand(id property.ID) {
	if _, ok := logicalMap[id]; ok {
		id = physicalID(id, p.out.Value(writingModeID).Keyword(), p.out.Value(directionID).Keyword())
	}
	if p.state[id] != 0 {
		return
	}
	p.state[id] = 1
	defer func() { p.state[id] = 2 }()
	prop := property.ByID(id)
	list := p.candidates(id)
	var v property.Value
	base := ""
	for len(list) > 0 {
		c := list[0]
		v, base = c.value, c.block.base
		if c.decl.Pending != nil {
			v = p.resolvePending(c.decl, id)
		}
		k := v.Keyword()
		if k != "revert" && k != "revert-layer" {
			break
		}
		list, v = rollBack(list, k), nil
	}
	switch v.Keyword() {
	case "inherit":
		p.set(id, p.fromParent(id))
		return
	case "initial":
		v = prop.Initial()
	case "unset":
		v = nil
	}
	if v == nil {
		if prop.Inherited {
			// An inherited line-height given as a number stays a number, and
			// everything else is already computed.
			if id == lineHeightID {
				p.lineHeight()
			}
			if id == fontSizeID {
				p.out.lengths.FontSize = p.parentFontSize()
			}
			return
		}
		if p.out.own[id] == nil {
			v = prop.Initial()
		}
	}
	p.set(id, p.value(prop, v, base))
	if id == fontSizeID {
		if x, ok := p.out.Value(id).Pixels(); ok {
			p.out.lengths.FontSize = x
			if p.parent == nil && p.pseudo == "" {
				p.out.lengths.RootFontSize = x
			}
		}
	}
	if id == lineHeightID {
		p.lineHeight()
	}
}

// lineHeight sets the length that lh stands for.
func (p *pass) lineHeight() {
	v := p.out.Value(lineHeightID)
	size := p.out.lengths.FontSize
	switch {
	case len(v) == 1 && v[0].Kind == property.Number:
		p.out.lengths.LineHeight = v[0].Num * size
	case v.Keyword() == "normal":
		p.out.lengths.LineHeight = size * 1.15
	default:
		if x, ok := v.Pixels(); ok {
			p.out.lengths.LineHeight = x
		}
	}
	if p.parent == nil && p.pseudo == "" {
		p.out.lengths.RootLineHeight = p.out.lengths.LineHeight
	}
}

func (p *pass) parentFontSize() float64 {
	if p.parent == nil {
		return property.DefaultLengths.FontSize
	}
	return p.parent.lengths.FontSize
}

// resolvePending substitutes a declaration with var() and parses it. An
// invalid result acts as unset.
func (p *pass) resolvePending(d *sheet.Declaration, id property.ID) property.Value {
	set, ok := p.pending[d]
	if !ok {
		// Mark it first: a cycle through font-size ends here.
		if p.pending == nil {
			p.pending = map[*sheet.Declaration][]property.Declared{}
		}
		p.pending[d] = nil
		if v, ok := p.substitute(d.Pending); ok {
			set, _ = d.Property.Parse(v, property.Options{Quirks: p.e.opts.Quirks})
		}
		p.pending[d] = set
	}
	// A logical declaration maps to id.
	for _, x := range set {
		if x.ID == id || d.Property.ID == x.ID && !d.Property.IsShorthand() {
			return x.Value
		}
	}
	for _, x := range set {
		if _, ok := logicalMap[x.ID]; ok && physicalID(x.ID, p.out.Value(writingModeID).Keyword(), p.out.Value(directionID).Keyword()) == id {
			return x.Value
		}
	}
	return property.Kw("unset")
}

var fontSizes = map[string]float64{
	"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18,
	"x-large": 24, "xx-large": 32, "xxx-large": 48,
}

var borderWidths = map[property.ID]property.ID{}

func init() {
	for _, s := range []string{"top", "right", "bottom", "left"} {
		borderWidths[id("border-"+s+"-width")] = id("border-" + s + "-style")
	}
	borderWidths[id("outline-width")] = id("outline-style")
	borderWidths[id("column-rule-width")] = id("column-rule-style")
}

// signed lists the properties whose calc() results may be negative.
var signed = []string{"margin", "inset", "top", "right", "bottom", "left", "text-indent", "letter-spacing",
	"word-spacing", "vertical-align", "z-index", "order", "outline-offset", "text-underline-offset",
	"transform", "translate", "rotate", "scale", "background-position", "object-position",
	"perspective-origin", "animation-delay", "transition-delay", "box-shadow", "text-shadow",
	"text-decoration-thickness", "counter-", "grid-row", "grid-column"}

// value turns a specified value into the computed one. base is that of URLs.
func (p *pass) value(prop *property.Property, v property.Value, base string) property.Value {
	id := prop.ID
	lengths := p.out.lengths
	percent := math.NaN()
	switch id {
	case fontSizeID:
		lengths.FontSize = p.parentFontSize()
		lengths.LineHeight = lengths.FontSize * 1.15
		if p.parent != nil {
			lengths.LineHeight = p.parent.lengths.LineHeight
		}
		size := lengths.FontSize
		switch k := v.Keyword(); k {
		case "larger":
			return property.Px(size * 1.2)
		case "smaller":
			return property.Px(size / 1.2)
		case "math":
			return property.Px(size)
		case "":
			percent = size / 100
		default:
			return property.Px(fontSizes[k])
		}
	case lineHeightID:
		p.longhand(fontSizeID)
		lengths = p.out.lengths
		percent = lengths.FontSize / 100
	case fontWeightID:
		parent := 400.0
		if p.parent != nil {
			if x := p.parent.Value(id); len(x) == 1 {
				parent = x[0].Num
			}
		}
		n := func(x float64) property.Value { return property.Value{{Kind: property.Number, Num: x}} }
		switch v.Keyword() {
		case "normal":
			return n(400)
		case "bold":
			return n(700)
		case "bolder":
			switch {
			case parent < 350:
				return n(400)
			case parent < 550:
				return n(700)
			}
			return n(max(parent, 900))
		case "lighter":
			switch {
			case parent < 550:
				return n(min(parent, 100))
			case parent < 750:
				return n(400)
			}
			return n(700)
		}
	default:
		p.longhand(fontSizeID)
		lengths.FontSize, lengths.LineHeight = p.out.lengths.FontSize, p.out.lengths.LineHeight
		lengths.RootFontSize, lengths.RootLineHeight = p.out.lengths.RootFontSize, p.out.lengths.RootLineHeight
		if relative(v, "lh") {
			p.longhand(lineHeightID)
			lengths.LineHeight = p.out.lengths.LineHeight
		}
	}
	lengths.Vertical = strings.HasPrefix(p.out.Value(writingModeID).Keyword(), "vertical")
	dark := p.e.env.Dark && id != schemeID && hasWord(p.out.Value(p.schemeFirst(id)), "dark")
	c := converter{lengths: &lengths, percent: percent, dark: dark, base: base, resolve: p.e.opts.ResolveURL,
		positive: !slices.ContainsFunc(signed, func(s string) bool { return strings.HasPrefix(prop.Name, s) })}
	if hasFunction(v, "color-mix") {
		// In color itself currentcolor is the parent's color.
		current := p.fromParent(colorID)
		if id != colorID {
			p.longhand(colorID)
			current = p.out.Value(colorID)
		}
		if len(current) == 1 && current[0].Kind == property.ColorValue {
			c.current = current[0].Color
		}
	}
	out := c.convert(v)
	out = positions(prop, out)

	switch id {
	case colorID:
		if len(out) == 1 && out[0].Kind == property.ColorValue && out[0].Color.IsCurrent() {
			return p.fromParent(id)
		}
	case fontSizeID:
		if x, ok := out.Pixels(); ok {
			return property.Px(max(x, 0))
		}
	case lineHeightID:
		if len(out) == 1 && out[0].Kind == property.Percentage {
			return property.Px(out[0].Num * lengths.FontSize / 100)
		}
	}
	return out
}

// schemeFirst computes color-scheme before colors look at it.
func (p *pass) schemeFirst(id property.ID) property.ID {
	if id != schemeID {
		p.longhand(schemeID)
	}
	return schemeID
}

func hasWord(v property.Value, w string) bool {
	for _, it := range v {
		if it.Str == w {
			return true
		}
	}
	return false
}

func hasFunction(v property.Value, name string) bool {
	for _, it := range v {
		if it.Kind == property.Function && (it.Str == name || hasFunction(it.Args, name)) {
			return true
		}
	}
	return false
}

// relative reports whether v uses a unit that ends in suffix.
func relative(v property.Value, suffix string) bool {
	for _, it := range v {
		switch {
		case it.Kind == property.Dimension && strings.HasSuffix(it.Str, suffix):
			return true
		case it.Kind == property.MathValue && strings.Contains(it.Math.String(), suffix):
			return true
		case relative(it.Args, suffix):
			return true
		}
	}
	return false
}

type converter struct {
	lengths  *property.Lengths
	percent  float64 // pixels per percent, or NaN to keep percentages
	dark     bool
	positive bool
	base     string
	resolve  func(base, ref string) string
	// current stands for currentcolor inside color-mix().
	current *property.Color
}

// convert makes lengths absolute, folds math and resolves keyword colors.
func (c *converter) convert(v property.Value) property.Value {
	out := make(property.Value, 0, len(v))
	for _, it := range v {
		switch it.Kind {
		case property.Dimension:
			if it.Str != "fr" {
				it.Num, it.Str = property.Absolute(it.Num, it.Str, c.lengths)
			}
		case property.Percentage:
			if !math.IsNaN(c.percent) {
				it = property.Item{Kind: property.Dimension, Str: "px", Num: it.Num * c.percent}
			}
		case property.MathValue:
			m := it.Math.Resolve(func(n float64, u string) (float64, string) {
				if u == "%" && !math.IsNaN(c.percent) {
					return n * c.percent, "px"
				}
				if u == "" || u == "%" {
					return n, u
				}
				return property.Absolute(n, u, c.lengths)
			})
			if m.Op == 'v' {
				n := m.Num
				switch {
				case math.IsNaN(n):
					n = 0
				case c.positive:
					n = max(n, 0)
				}
				n = min(max(n, -maxNumber), maxNumber)
				switch m.Unit {
				case "":
					it = property.Item{Kind: property.Number, Num: n}
				case "%":
					it = property.Item{Kind: property.Percentage, Num: n}
				default:
					it = property.Item{Kind: property.Dimension, Str: m.Unit, Num: n}
				}
			} else {
				it.Math = m
			}
		case property.ColorValue:
			it.Color = it.Color.Resolve(c.dark)
		case property.URL:
			if c.resolve != nil && it.Str != "" && !strings.HasPrefix(it.Str, "#") {
				it.Str = c.resolve(c.base, it.Str)
			}
		case property.Function:
			if it.Str == "color-mix" {
				it.Args = c.convert(it.Args)
				if c.current != nil {
					for i, a := range it.Args {
						if a.Kind == property.ColorValue && a.Color.IsCurrent() {
							it.Args[i].Color = c.current
						}
					}
				}
				if m, ok := property.MixColors(it.Args); ok {
					it = property.Item{Kind: property.ColorValue, Color: m}
				}
				out = append(out, it)
				continue
			}
			if it.Str == "light-dark" {
				if parts := it.Args.Split(); len(parts) == 2 {
					i := 0
					if c.dark {
						i = 1
					}
					out = append(out, c.convert(parts[i])...)
					continue
				}
			}
			it.Args = c.convert(it.Args)
		}
		out = append(out, it)
	}
	return out
}

// maxNumber is what infinity becomes in a computed value.
const maxNumber = 33554400

// blockify turns an inline level display into a block level one.
func blockify(d string) string {
	switch d {
	case "inline", "inline-block", "run-in", "table-row-group", "table-header-group", "table-footer-group",
		"table-row", "table-cell", "table-column-group", "table-column", "table-caption",
		"ruby-base", "ruby-text", "ruby-base-container", "ruby-text-container":
		return "block"
	case "inline-table":
		return "table"
	case "inline-flex":
		return "flex"
	case "inline-grid":
		return "grid"
	case "ruby":
		return "block ruby"
	case "inline list-item":
		return "list-item"
	case "-webkit-inline-box":
		return "-webkit-box"
	case "inline math":
		return "block math"
	}
	return d
}

// fixups applies the rules that tie computed values to each other.
func (p *pass) fixups(root bool) {
	out := p.out
	// Border and outline widths depend on their styles.
	for width, st := range borderWidths {
		v := out.Value(width)
		n, ok := v.Pixels()
		if !ok {
			n = map[string]float64{"thin": 1, "medium": 3, "thick": 5}[v.Keyword()]
		}
		switch s := out.Value(st).Keyword(); {
		case s == "none" || s == "hidden":
			n = 0
		case n >= 1:
			n = math.Floor(n)
		case n > 0:
			n = 1
		}
		if w := property.Px(n); !w.Equal(v) {
			p.set(width, w)
		}
	}
	position := out.Value(positionID).Keyword()
	float := out.Value(floatID).Keyword()
	display := out.Value(displayID).Keyword()
	absolute := position == "absolute" || position == "fixed"
	if display != "none" && display != "contents" {
		if absolute && float != "none" {
			p.set(floatID, property.Kw("none"))
			float = "none"
		}
		parent := out.parentDisplay
		item := p.pseudo == "" || p.pseudo == "::before" || p.pseudo == "::after"
		if root || absolute || float != "none" || item && (strings.HasSuffix(parent, "flex") || strings.HasSuffix(parent, "grid")) {
			if b := blockify(display); b != display {
				p.set(displayID, property.Kw(b))
			}
		}
	}
	// One scrolling axis makes the other scroll too.
	x, y := out.Value(overflowXID).Keyword(), out.Value(overflowYID).Keyword()
	other := map[string]string{"visible": "auto", "clip": "hidden"}
	scrolls := func(s string) bool { return other[s] == "" }
	if scrolls(y) && !scrolls(x) {
		p.set(overflowXID, property.Kw(other[x]))
	}
	if scrolls(x) && !scrolls(y) {
		p.set(overflowYID, property.Kw(other[y]))
	}
}

// initial is the computed value of a property that nothing sets.
func (c *Computed) initial(p *property.Property) property.Value {
	if v := initialComputed[p.ID]; v != nil {
		return v
	}
	return p.Initial()
}

// initialComputed holds the initial values that computing changes.
var initialComputed = map[property.ID]property.Value{}

func init() {
	for width := range borderWidths {
		initialComputed[width] = property.Px(0)
	}
	c := converter{lengths: &property.DefaultLengths, percent: math.NaN()}
	for _, name := range []string{"color", "background-color", "transform-origin", "perspective-origin", "object-position"} {
		p := property.Lookup(name)
		initialComputed[p.ID] = c.convert(p.Initial())
	}
	initialComputed[fontSizeID] = property.Px(16)
	initialComputed[fontWeightID] = property.Value{{Kind: property.Number, Num: 400}}
}
