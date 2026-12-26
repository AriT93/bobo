package property

import "strings"

// Lengths holds what relative units are measured against, in pixels.
type Lengths struct {
	FontSize, RootFontSize     float64
	LineHeight, RootLineHeight float64
	ViewportWidth              float64
	ViewportHeight             float64
	// ContainerWidth and ContainerHeight are the query container, or the
	// viewport.
	ContainerWidth, ContainerHeight float64
	Vertical                        bool
}

// DefaultLengths is the initial state of a 1024 by 768 viewport.
var DefaultLengths = Lengths{
	FontSize: 16, RootFontSize: 16, LineHeight: 18.4, RootLineHeight: 18.4,
	ViewportWidth: 1024, ViewportHeight: 768, ContainerWidth: 1024, ContainerHeight: 768,
}

// Absolute converts a dimension to its canonical unit: px, deg, s, hz or
// dppx. Units it does not know pass through.
func Absolute(n float64, unit string, l *Lengths) (float64, string) {
	n, unit = canonicalUnit(n, unit)
	if units[unit] != tLength || unit == "px" {
		return n, unit
	}
	w, h := l.ViewportWidth, l.ViewportHeight
	var u string
	if strings.HasPrefix(unit, "cq") {
		w, h = l.ContainerWidth, l.ContainerHeight
		u = unit[2:]
	} else {
		u = strings.TrimLeft(unit, "sld")
	}
	inline, block := w, h
	if l.Vertical {
		inline, block = h, w
	}
	// ex and ch are half the font size, cap 0.7 and ic the whole.
	switch unit {
	case "em":
		return n * l.FontSize, "px"
	case "rem":
		return n * l.RootFontSize, "px"
	case "ex", "ch":
		return n * l.FontSize / 2, "px"
	case "rex", "rch":
		return n * l.RootFontSize / 2, "px"
	case "cap":
		return n * l.FontSize * 0.7, "px"
	case "rcap":
		return n * l.RootFontSize * 0.7, "px"
	case "ic":
		return n * l.FontSize, "px"
	case "ric":
		return n * l.RootFontSize, "px"
	case "lh":
		return n * l.LineHeight, "px"
	case "rlh":
		return n * l.RootLineHeight, "px"
	}
	switch u {
	case "vw", "w":
		return n * w / 100, "px"
	case "vh", "h":
		return n * h / 100, "px"
	case "vi", "i":
		return n * inline / 100, "px"
	case "vb", "b":
		return n * block / 100, "px"
	case "vmin", "min":
		return n * min(w, h) / 100, "px"
	case "vmax", "max":
		return n * max(w, h) / 100, "px"
	}
	return n, unit
}

// Resolve folds m after resolve has converted each of its terms.
func (m *Math) Resolve(resolve func(float64, string) (float64, string)) *Math {
	return m.simplify(resolve)
}
