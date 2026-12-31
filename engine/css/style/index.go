package style

import (
	"slices"

	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// layer is a cascade layer. Unlayered rules belong to the root.
type layer struct {
	children []*layer
	named    map[string]*layer
	// rank is higher for stronger layers.
	rank int
}

func (l *layer) child(name []string) *layer {
	if len(name) == 0 {
		c := &layer{}
		l.children = append(l.children, c)
		return c
	}
	for _, n := range name {
		c := l.named[n]
		if c == nil {
			c = &layer{}
			if l.named == nil {
				l.named = map[string]*layer{}
			}
			l.named[n] = c
			l.children = append(l.children, c)
		}
		l = c
	}
	return l
}

// number ranks the layers: sublayers come before the rules of their parent.
func (l *layer) number(n int, depth int) int {
	if depth < 64 {
		for _, c := range l.children {
			n = c.number(n, depth+1)
		}
	}
	l.rank = n
	return n + 1
}

// scope is an @scope around a rule.
type scope struct {
	rule  *sheet.Scope
	outer *scope
}

// entry is one complex selector of a style rule.
type entry struct {
	sel        *selector.Complex
	decls      []sheet.Declaration
	origin     Origin
	base       string // of the sheet, for URLs
	host       selector.Element
	layer      *layer
	scope      *scope
	containers []*sheet.Container
	order      int
	id         int
	content    bool // it sets the content property
}

type bucket struct {
	ids, classes, tags map[string][]*entry
	rest, host         []*entry
	slotted, part      []*entry
}

type layerKey struct {
	origin Origin
	host   selector.Element
}

type index struct {
	// trees holds the rules of the author sheets by shadow host; the other
	// origins apply in every tree and are in shared.
	trees      map[selector.Element]*bucket
	shared     bucket
	layers     map[layerKey]*layer
	registered map[string]*sheet.RegisteredProperty
	keyframes  map[string]*sheet.Keyframes
	fontFaces  []*sheet.Descriptors
	size       int
	deps       selector.Dependencies
	// added collects new entries while AddRule runs.
	added *bucket
	// other is set for a rule that changes more than the elements it matches.
	other bool
}

// maxRules bounds how much of the sheets is used.
const maxRules = 1 << 19

func (e *Engine) build() {
	if e.index != nil {
		return
	}
	x := &index{
		trees: map[selector.Element]*bucket{}, layers: map[layerKey]*layer{},
		registered: map[string]*sheet.RegisteredProperty{}, keyframes: map[string]*sheet.Keyframes{},
	}
	e.index = x
	for i := range e.sources {
		e.sources[i].size = 0
	}
	for i := range e.sources {
		x.add(e, i, e.sources[i].sheet.Rules)
	}
	x.rank()
}

func (x *index) rank() {
	for _, l := range x.layers {
		l.number(0, 0)
	}
}

// add indexes rules at the end of source i. They come after all that it has.
func (x *index) add(e *Engine, i int, rules []sheet.Rule) {
	src := &e.sources[i]
	if !src.media.Matches(&e.env) {
		return
	}
	k := layerKey{src.origin, src.host}
	root := x.layers[k]
	if root == nil {
		root = &layer{}
		x.layers[k] = root
	}
	b := &x.shared
	if src.origin == Author {
		b = x.trees[src.host]
		if b == nil {
			b = &bucket{}
			x.trees[src.host] = b
		}
	}
	var walk func(rules []sheet.Rule, at entry, depth int)
	walk = func(rules []sheet.Rule, at entry, depth int) {
		if depth > syntax.MaxDepth {
			return
		}
		for _, r := range rules {
			switch r := r.(type) {
			case *sheet.Style:
				if len(r.Decls) > 0 {
					for _, c := range r.Match {
						if x.size >= maxRules {
							return
						}
						n := at
						n.sel, n.decls, n.order, n.id = c, r.Decls, i<<24|src.size, x.size
						n.content = slices.ContainsFunc(r.Decls, func(d sheet.Declaration) bool {
							return d.Property != nil && (d.Property.Name == "content" || d.Property.Name == "all")
						})
						x.size++
						src.size++
						x.deps.AddComplex(c, selector.ReachSelf)
						b.add(&n)
						if x.added != nil {
							x.added.add(&n)
						}
					}
				}
				walk(r.Nested, at, depth+1)
			case *sheet.Group:
				if r.Matches(&e.env) {
					walk(r.Rules, at, depth+1)
				}
			case *sheet.Layer:
				if !r.Block {
					for _, n := range r.Names {
						at.layer.child(n)
					}
					continue
				}
				n := at
				n.layer = at.layer.child(r.Names[0])
				walk(r.Rules, n, depth+1)
			case *sheet.Scope:
				n := at
				n.scope = &scope{r, at.scope}
				x.deps.Add(r.Start, selector.ReachAll)
				x.deps.Add(r.End, selector.ReachAll)
				x.other = true
				walk(r.Rules, n, depth+1)
			case *sheet.Container:
				n := at
				n.containers = append(n.containers[:len(n.containers):len(n.containers)], r)
				walk(r.Rules, n, depth+1)
			case *sheet.Import:
				if r.Sheet == nil || !r.Media.Matches(&e.env) {
					continue
				}
				n := at
				n.base = r.Base
				if r.Layer != nil {
					n.layer = at.layer.child(r.Layer)
				}
				walk(r.Sheet.Rules, n, depth+1)
			case *sheet.Descriptors:
				if r.At == "font-face" && r.Get("font-family") != "" && r.Get("src") != "" {
					x.fontFaces = append(x.fontFaces, r)
				}
			case *sheet.Keyframes:
				x.keyframes[r.Name] = r
			case *sheet.RegisteredProperty:
				x.registered[r.Name] = r
				x.other = true
			}
		}
	}
	walk(rules, entry{origin: src.origin, base: src.base, host: src.host, layer: root}, 0)
}

func (b *bucket) add(n *entry) {
	kind, name := n.sel.Key()
	push := func(m *map[string][]*entry) {
		if *m == nil {
			*m = map[string][]*entry{}
		}
		(*m)[name] = append((*m)[name], n)
	}
	switch kind {
	case selector.KeyID:
		push(&b.ids)
	case selector.KeyClass:
		push(&b.classes)
	case selector.KeyTag:
		push(&b.tags)
	case selector.KeyHost:
		b.host = append(b.host, n)
	case selector.KeySlotted:
		b.slotted = append(b.slotted, n)
	case selector.KeyPart:
		b.part = append(b.part, n)
	default:
		b.rest = append(b.rest, n)
	}
}

// candidates calls f for the rules of b that might match el in its own tree.
func (b *bucket) candidates(el selector.Element, f func(*entry)) {
	all := func(l []*entry) {
		for _, n := range l {
			f(n)
		}
	}
	all(b.rest)
	if id, ok := el.Attr("", "id"); ok && b.ids != nil {
		all(b.ids[syntax.Lower(id)])
	}
	if b.classes != nil {
		class, _ := el.Attr("", "class")
		if list := fields(class); len(list) > 0 {
			for i := range list {
				list[i] = syntax.Lower(list[i])
			}
			if len(list) > 1 {
				slices.Sort(list)
				list = slices.Compact(list)
			}
			for _, c := range list {
				all(b.classes[c])
			}
		}
	}
	if b.tags != nil {
		all(b.tags[syntax.Lower(el.LocalName())])
	}
}

// fields splits at HTML white space.
func fields(s string) []string {
	var out []string
	start := -1
	for i := 0; i <= len(s); i++ {
		space := i == len(s) || s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f'
		if space && start >= 0 {
			out = append(out, s[start:i])
			start = -1
		} else if !space && start < 0 {
			start = i
		}
	}
	return out
}
