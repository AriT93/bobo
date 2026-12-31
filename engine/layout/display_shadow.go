package layout

import (
	"image/color"
	"math"

	"github.com/AriT93/bobo/engine/css/property"
)

// Shadow is one CSS shadow. A box shadow is drawn from the item's Rect, Radii
// and BorderWidths, a text shadow from its Glyphs or, without any, its Rect.
type Shadow struct {
	Color              color.NRGBA
	X, Y, Blur, Spread float64
	Inset, Text        bool
}

func shadows(s *sty, name string) []*Shadow {
	var out []*Shadow
	for _, part := range paintValue(s, name).Split() {
		if len(part) == 0 || part.Keyword() == "none" {
			continue
		}
		v := &Shadow{Color: displayColor(s, "color"), Text: name == "text-shadow"}
		var lengths []float64
		valid := true
		for _, it := range part {
			switch {
			case it.Str == "inset" && name == "box-shadow":
				v.Inset = true
			case it.Kind == property.ColorValue && it.Color != nil:
				if !it.Color.IsCurrent() {
					r, g, b, a := it.Color.SRGB()
					v.Color = color.NRGBA{uint8(math.Round(r)), uint8(math.Round(g)), uint8(math.Round(b)), uint8(math.Round(a * 255))}
				}
			default:
				n, ok := lengthOf(property.Value{it}).resolve(0)
				if !ok {
					valid = false
				} else {
					lengths = append(lengths, n)
				}
			}
		}
		if !valid || len(lengths) < 2 || len(lengths) > 4 || name == "text-shadow" && len(lengths) > 3 {
			continue
		}
		v.X, v.Y = lengths[0], lengths[1]
		if len(lengths) > 2 {
			v.Blur = lengths[2]
		}
		if len(lengths) > 3 {
			v.Spread = lengths[3]
		}
		if v.Color.A == 0 || v.Blur < 0 || !finiteShadow(v.X, v.Y, v.Blur, v.Spread) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func finiteShadow(v ...float64) bool {
	for _, n := range v {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return false
		}
	}
	return true
}

func (p *painter) shadowItems(b *box, r Rect, radii [4][2]float64, inset bool, add func(DisplayItem)) {
	if b.kind == kBreak || r.W <= 0 || r.H <= 0 {
		return
	}
	list := shadows(b.s, "box-shadow")
	for i := len(list) - 1; i >= 0; i-- { // first declared shadow is on top
		v := list[i]
		if v.Inset != inset {
			continue
		}
		add(DisplayItem{Kind: DisplayShadow, Shadow: v, Rect: b.port.displayRect(r), Radii: radii, BorderWidths: b.border, Transform: b.port.displayMap()})
	}
}
