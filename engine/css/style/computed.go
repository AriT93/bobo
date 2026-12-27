package style

import (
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
type Computed struct {
	// inherited is shared with the parent until one of its values changes.
	inherited map[property.ID]property.Value
	own       map[property.ID]property.Value
	custom    *vars
	// lengths are what this element's relative units resolve against.
	lengths property.Lengths
	// parentDisplay is the display of the box parent.
	parentDisplay string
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
