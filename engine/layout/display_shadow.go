package layout

import (
	"image/color"
	"math"

	"github.com/AriT93/bobo/engine/css/property"
)

// DisplayShadowData describes one CSS shadow in viewport coordinates.
type DisplayShadowData struct {
	Box                Rect
	Radii              [4][2]float64
	BorderWidths       [4]float64
	Color              color.NRGBA
	X, Y, Blur, Spread float64
	Inset, Text        bool
	Glyphs             []DisplayGlyph
	Decorations        []Rect
}

func shadows(s *sty, name string) []*DisplayShadowData {
	var out []*DisplayShadowData
	for _, part := range paintValue(s, name).Split() {
		if len(part) == 0 || part.Keyword() == "none" {
			continue
		}
		v := &DisplayShadowData{Color: displayColor(s, "color")}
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
		if v.Blur < 0 || !finiteShadow(v.X, v.Y, v.Blur, v.Spread) {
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
		if v.Inset != inset || v.Color.A == 0 {
			continue
		}
		v.Box = b.port.m.rect(r)
		v.Radii = radii
		v.BorderWidths = b.border
		add(DisplayItem{Kind: DisplayShadow, Shadow: v})
	}
}
