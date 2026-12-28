package layout

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
)

func px(x float64) string {
	x = round(x)
	if x == 0 {
		x = 0 // not -0
	}
	return syntax.FormatNumber(x) + "px"
}

// pseudoBox finds the box of a pseudo-element of el.
func (v *View) pseudoBox(el *dom.Node, pseudo string) *box {
	for _, b := range v.tree.of(el) {
		for _, k := range b.kids {
			if k.el == el && k.pseudo == pseudo && k.kind != kText {
				return k
			}
			// Anonymous blocks may hold it.
			if k.el == nil {
				for _, x := range k.kids {
					if x.el == el && x.pseudo == pseudo && x.kind != kText {
						return x
					}
				}
			}
		}
	}
	return nil
}

// resolvedBoxProperty lists the properties whose resolved value can depend on
// layout.
func resolvedBoxProperty(name string) bool {
	switch name {
	case "grid-template-columns", "grid-template-rows", "width", "height", "top", "right", "bottom", "left", "transform", "transform-origin", "perspective-origin":
		return true
	}
	return name == "margin" || name == "padding" || strings.HasPrefix(name, "margin-") || strings.HasPrefix(name, "padding-")
}

// ResolvedValue returns what getComputedStyle gives for a property of an
// element, or of its pseudo-element when pseudo is not empty (CSSOM §9). It
// returns "" for an element that is not in the document.
func (v *View) ResolvedValue(el *dom.Node, pseudo, name string) (string, error) {
	c := v.Style(el)
	if pseudo != "" && c != nil {
		pseudo = "::" + strings.TrimLeft(pseudo, ":")
		c = v.PseudoStyle(el, pseudo)
	}
	if c == nil {
		return "", nil
	}
	if !strings.HasPrefix(name, "--") {
		name = strings.ToLower(name)
	}
	if name == "line-height" {
		if s := v.styleOf(c); s.lineHeight >= 0 {
			return px(s.lineHeight), nil
		}
		return c.Get(name), nil
	}
	if !resolvedBoxProperty(name) {
		return c.Get(name), nil
	}
	if strings.HasPrefix(name, "margin-") || strings.HasPrefix(name, "padding-") {
		if s := c.Get(name); strings.HasSuffix(s, "px") && !strings.Contains(s, "(") {
			return s, nil // a fixed length is not rounded
		}
	}
	if err := v.Update(); err != nil {
		return "", err
	}
	var b *box
	if pseudo != "" {
		b = v.pseudoBox(el, pseudo)
	} else if boxes := v.tree.of(el); len(boxes) > 0 {
		b = boxes[0]
	}
	if b == nil || b.port == nil {
		return c.Get(name), nil
	}
	value, ok := v.used(b, name)
	if !ok {
		return c.Get(name), nil
	}
	return value, nil
}

// used returns the used value of a property of a box.
func (v *View) used(b *box, name string) (string, bool) {
	inline := b.kind == kInline
	sides := func(e edges) string {
		t, r, bt, l := px(e[top]), px(e[right]), px(e[bottom]), px(e[left])
		switch {
		case l != r:
			return t + " " + r + " " + bt + " " + l
		case bt != t:
			return t + " " + r + " " + bt
		case r != t:
			return t + " " + r
		}
		return t
	}
	switch name {
	case "grid-template-columns", "grid-template-rows":
		if b.grid != nil {
			axis := 0
			if name == "grid-template-rows" {
				axis = 1
			}
			return b.grid.axis[axis].used(), true
		}
	case "width":
		if inline {
			return "", false
		}
		w := b.w
		if !b.s.borderBox {
			w -= b.border.horizontal() + b.padding.horizontal()
		}
		return px(max(w, 0)), true
	case "height":
		if inline {
			return "", false
		}
		h := b.h
		if !b.s.borderBox {
			h -= b.border.vertical() + b.padding.vertical()
		}
		return px(max(h, 0)), true
	case "margin":
		return sides(b.margin), true
	case "padding":
		return sides(b.padding), true
	case "transform":
		if b.kind == kInline {
			return "", false
		}
		s := *b.s
		t, ok := transformOf(&s, b.w, b.h)
		if !ok || s.value("transform").Keyword() == "none" {
			return "", false
		}
		// Without the origin.
		o := s.value("transform-origin")
		ox, oy := b.w/2, b.h/2
		if len(o) >= 2 {
			ox, oy = lengthOf(o[:1]).or(b.w, 0), lengthOf(o[1:2]).or(b.h, 0)
		}
		t = translate(-ox, -oy).mul(t).mul(translate(ox, oy))
		var n []string
		for _, x := range []float64{t.a, t.b, t.c, t.d, t.e, t.f} {
			n = append(n, syntax.FormatNumber(x))
		}
		return "matrix(" + strings.Join(n, ", ") + ")", true
	case "transform-origin", "perspective-origin":
		o := b.s.value(name)
		if len(o) < 2 || inline {
			return "", false
		}
		out := px(lengthOf(o[:1]).or(b.w, 0)) + " " + px(lengthOf(o[1:2]).or(b.h, 0))
		if len(o) > 2 {
			out += " " + o[2:].String()
		}
		return out, true
	}
	for i, side := range sideNames {
		switch name {
		case "margin-" + side:
			return px(b.margin[i]), true
		case "padding-" + side:
			return px(b.padding[i]), true
		case side:
			return v.usedOffset(b, i)
		}
	}
	return "", false
}

// usedOffset returns the used value of top, right, bottom or left of a
// positioned box.
func (v *View) usedOffset(b *box, side int) (string, bool) {
	at := b.s.offset[side]
	switch b.s.position {
	case posRelative, posSticky:
		if at.kind == lFixed {
			p := b.parent
			for p != nil && (p.kind == kInline || p.s.c == nil) {
				p = p.parent
			}
			if at.math == nil && !at.share {
				return "", false // as it is
			}
			if p != nil {
				base := p.h - p.border.vertical() - p.padding.vertical()
				if side == left || side == right {
					base = p.w - p.border.horizontal() - p.padding.horizontal()
				}
				return px(at.or(base, 0)), true
			}
		}
		if b.s.position == posSticky {
			return "", false
		}
		return px([4]float64{b.relY, -b.relX, -b.relY, b.relX}[side]), true
	case posAbsolute, posFixed:
	default:
		return "", false
	}
	cb := Rect{0, 0, v.opts.Width, v.opts.Height}
	if p := b.containing(); p != nil {
		cb = p.paddingBox()
		if p == b.parent && p.grid != nil {
			cb = p.grid.containing(b, cb)
		}
	}
	if at.kind == lFixed {
		if at.math == nil && !at.share {
			return "", false
		}
		if side == left || side == right {
			return px(at.or(cb.W, 0)), true
		}
		return px(at.or(cb.H, 0)), true
	}
	m := b.margin
	return px([4]float64{b.ay - m[top] - cb.Y, cb.Right() - (b.ax + b.w + m[right]),
		cb.Bottom() - (b.ay + b.h + m[bottom]), b.ax - m[left] - cb.X}[side]), true
}
