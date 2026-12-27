package style

import (
	"maps"
	"reflect"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
)

// customValue is the computed value of a custom property.
type customValue struct {
	tokens  []syntaxValue
	text    string
	invalid bool
}

// vars is a set of custom properties layered over the parent's.
type vars struct {
	own    map[string]*customValue
	parent *vars
	depth  int
}

func (v *vars) get(name string) *customValue {
	for ; v != nil; v = v.parent {
		if x, ok := v.own[name]; ok {
			return x
		}
	}
	return nil
}

// maxLayers keeps lookups short in deep trees.
const maxLayers = 16

// with returns v plus own, flattening long chains.
func (v *vars) with(own map[string]*customValue) *vars {
	if len(own) == 0 {
		return v
	}
	if v == nil {
		return &vars{own: own}
	}
	if v.depth < maxLayers {
		return &vars{own: own, parent: v, depth: v.depth + 1}
	}
	var chain []*vars
	for x := v; x != nil; x = x.parent {
		chain = append(chain, x)
	}
	all := map[string]*customValue{}
	for i := len(chain) - 1; i >= 0; i-- {
		for k, x := range chain[i].own {
			all[k] = x
		}
	}
	for k, x := range own {
		all[k] = x
	}
	return &vars{own: all}
}

// Computed is the computed style of an element or pseudo-element.
//
// Elements whose styles are the same can share one.
type Computed struct {
	*heritage
	// Layout is for the user of the engine.
	Layout any
	own    map[property.ID]property.Value
	// lengths are what this element's relative units resolve against.
	lengths property.Lengths
	// parentDisplay is the display of the box parent.
	parentDisplay string
	// taken are the values of the parent that properties which do not inherit
	// were told to take.
	taken []taken
}

type taken struct {
	id property.ID
	v  property.Value
}

// heritage is the part of a style that children depend on.
type heritage struct {
	id int
	// inherited is shared with the parent until one of its values changes.
	inherited            map[property.ID]property.Value
	custom               *vars
	fontSize, lineHeight float64
	flex                 bool // children are flex or grid items
}

func (h *heritage) equal(k *heritage) bool {
	return h == k || h.fontSize == k.fontSize && h.lineHeight == k.lineHeight && h.flex == k.flex && h.custom.equal(k.custom) &&
		(sameMap(h.inherited, k.inherited) || maps.EqualFunc(h.inherited, k.inherited, property.Value.Equal))
}

func (v *vars) equal(w *vars) bool {
	return v == w || v != nil && w != nil && v.parent == w.parent &&
		maps.EqualFunc(v.own, w.own, func(a, b *customValue) bool { return a == b || a.text == b.text && a.invalid == b.invalid })
}

func sameMap(a, b map[property.ID]property.Value) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

// Differs reports whether one of the properties in the set, which IDs index,
// has another value in d.
func (c *Computed) Differs(d *Computed, set []bool) bool {
	in := func(a, b *Computed, m, n map[property.ID]property.Value) bool {
		for id, v := range m {
			if int(id) < len(set) && set[id] {
				if w, ok := n[id]; !ok && !v.Equal(b.Value(id)) || ok && !v.Equal(w) {
					return true
				}
			}
		}
		return false
	}
	return c != d && (in(c, d, c.own, d.own) || in(d, c, d.own, c.own) ||
		!sameMap(c.inherited, d.inherited) && (in(c, d, c.inherited, d.inherited) || in(d, c, d.inherited, c.inherited)))
}

// Value returns the computed value of a longhand. Logical properties give
// the value of the physical property they map to.
func (c *Computed) Value(id property.ID) property.Value {
	id = c.physical(id)
	p := property.ByID(id)
	m := c.own
	if p.Inherited {
		m = c.inherited
	}
	if v, ok := m[id]; ok {
		return v
	}
	return c.initial(p)
}

// Get returns a property as getComputedStyle does. It takes longhands,
// shorthands and custom properties, and returns "" for anything else.
func (c *Computed) Get(name string) string {
	if strings.HasPrefix(name, "--") {
		if v := c.custom.get(name); v != nil && !v.invalid {
			return v.text
		}
		return ""
	}
	p := property.Lookup(strings.ToLower(name))
	if p == nil {
		return ""
	}
	if !p.IsShorthand() {
		return c.resolved(p.ID).String()
	}
	if p.Name == "all" {
		return ""
	}
	// These shorthands leave out a color that follows the text.
	if p.Name == "text-decoration" || p.Name == "text-emphasis" {
		return p.Serialize(c.Value)
	}
	return p.Serialize(c.resolved)
}

// Keyword returns the keyword value of a longhand, or "".
func (c *Computed) Keyword(name string) string {
	if p := property.Lookup(name); p != nil && !p.IsShorthand() {
		return c.Value(p.ID).Keyword()
	}
	return ""
}

// FontSize returns the computed font size in pixels.
func (c *Computed) FontSize() float64 { return c.lengths.FontSize }

// LineHeight returns the pixels that 1lh stands for.
func (c *Computed) LineHeight() float64 { return c.lengths.LineHeight }

// resolved replaces currentcolor in a computed value with the color.
func (c *Computed) resolved(id property.ID) property.Value {
	v := c.Value(id)
	for i := range v {
		if v[i].Kind == property.ColorValue && v[i].Color.IsCurrent() {
			current := c.Value(colorID)
			if len(current) != 1 || current[0].Kind != property.ColorValue {
				return v
			}
			out := append(property.Value(nil), v...)
			for j := i; j < len(out); j++ {
				if out[j].Kind == property.ColorValue && out[j].Color.IsCurrent() {
					out[j] = current[0]
				}
			}
			return out
		}
	}
	return v
}
