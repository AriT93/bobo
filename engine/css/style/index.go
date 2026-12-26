package style

import (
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
	host       selector.Element
	layer      *layer
	scope      *scope
	containers []*sheet.Container
	order      int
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
	fontFaces  []*sheet.FontFace
	order      int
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
	applies := func(media []sheet.MediaList) bool {
		for _, m := range media {
			if !m.Matches(&e.env) {
				return false
			}
		}
		return true
	}
	for _, src := range e.sources {
		if !src.media.Matches(&e.env) {
			continue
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
		var load func(s *sheet.Sheet, at entry, depth int)
		walk = func(rules []sheet.Rule, at entry, depth int) {
			if depth > syntax.MaxDepth {
				return
			}
			for _, r := range rules {
				switch r := r.(type) {
				case *sheet.Style:
					if len(r.Decls) > 0 {
						for _, c := range r.Match {
							if x.order >= maxRules {
								return
							}
							n := at
							n.sel, n.decls, n.order = c, r.Decls, x.order
							x.order++
							b.add(&n)
						}
					}
					walk(r.Nested, at, depth+1)
				case *sheet.Group:
					if r.Media.Matches(&e.env) {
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
					if r.Layer != nil {
						n.layer = at.layer.child(r.Layer)
					}
					load(r.Sheet, n, depth+1)
				}
			}
		}
		load = func(s *sheet.Sheet, at entry, depth int) {
			for _, f := range s.FontFaces {
				if applies(f.Media) {
					x.fontFaces = append(x.fontFaces, f.Item)
				}
			}
			for _, f := range s.Keyframes {
				if applies(f.Media) {
					x.keyframes[f.Item.Name] = f.Item
				}
			}
			for _, f := range s.Properties {
				if applies(f.Media) {
					x.registered[f.Item.Name] = f.Item
				}
			}
			walk(s.Rules, at, depth)
		}
		load(src.sheet, entry{origin: src.origin, host: src.host, layer: root}, 0)
	}
	for _, l := range x.layers {
		l.number(0, 0)
	}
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
		seen := map[string]bool{}
		for _, c := range fields(class) {
			if c = syntax.Lower(c); !seen[c] {
				seen[c] = true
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
