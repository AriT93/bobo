package style

import "github.com/AriT93/bobo/engine/css/property"

var percentKeywords = map[string]float64{"left": 0, "top": 0, "center": 50, "right": 100, "bottom": 100}

// positions turns position keywords into percentages.
func positions(prop *property.Property, v property.Value) property.Value {
	switch prop.Name {
	case "background-position-x", "background-position-y":
		var out property.Value
		for i, layer := range v.Split() {
			if i > 0 {
				out = append(out, property.Item{Kind: property.Comma})
			}
			out = append(out, axis(layer)...)
		}
		return out
	case "object-position", "perspective-origin":
		if len(v) == 2 {
			return append(axis(v[:1]), axis(v[1:])...)
		}
		if len(v) > 2 {
			n := 1
			if v[1].Kind != property.Keyword {
				n = 2
			}
			return append(axis(v[:n]), axis(v[n:])...)
		}
	case "transform-origin":
		var z property.Value
		if len(v) == 3 {
			v, z = v[:2], v[2:]
		}
		if len(v) == 1 {
			center := property.Item{Kind: property.Keyword, Str: "center"}
			if k := v[0].Str; k == "top" || k == "bottom" {
				v = property.Value{center, v[0]}
			} else {
				v = property.Value{v[0], center}
			}
		}
		if len(v) == 2 {
			if v[0].Str == "top" || v[0].Str == "bottom" || v[1].Str == "left" || v[1].Str == "right" {
				v = property.Value{v[1], v[0]}
			}
			return append(append(axis(v[:1]), axis(v[1:])...), z...)
		}
	}
	return v
}

// axis computes one axis of a position: a keyword, a length, or a side with
// an offset from it.
func axis(v property.Value) property.Value {
	percent := func(n float64) property.Value {
		return property.Value{{Kind: property.Percentage, Num: n}}
	}
	if len(v) == 0 {
		return v
	}
	side, known := percentKeywords[v[0].Str]
	if v[0].Kind != property.Keyword || !known {
		return property.Value{v[0]}
	}
	if len(v) == 1 {
		return percent(side)
	}
	off := v[1]
	switch {
	case side == 0:
		return property.Value{off}
	case off.Kind == property.Percentage:
		return percent(100 - off.Num)
	}
	term := off.Math
	if off.Kind == property.Dimension {
		term = &property.Math{Op: 'v', Num: off.Num, Unit: off.Str}
	}
	if term == nil {
		return property.Value{off}
	}
	m := &property.Math{Op: '+', Kids: []*property.Math{
		{Op: 'v', Num: 100, Unit: "%"},
		{Op: '*', Kids: []*property.Math{{Op: 'v', Num: -1}, term}},
	}}
	m = m.Resolve(func(n float64, u string) (float64, string) { return n, u })
	return property.Value{{Kind: property.MathValue, Math: m}}
}
