package layout

import (
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
)

func attrNumber(el *dom.Node, name string, def float64) float64 {
	a, ok := el.GetAttribute(name)
	if !ok {
		return def
	}
	a = strings.TrimSpace(a)
	end := 0
	for end < len(a) && (a[end] >= '0' && a[end] <= '9' || a[end] == '.') {
		end++
	}
	x, err := strconv.ParseFloat(a[:end], 64)
	if err != nil || strings.HasPrefix(a[end:], "%") {
		return def
	}
	return clamp(x)
}

// natural returns the size a replaced element has of itself, and -1 for a
// side it does not have. naturalRatio also returns the ratio.
func (l *layouter) natural(b *box) (float64, float64) {
	w, h, _ := l.naturalRatio(b)
	return w, h
}

// maxOptions bounds the options that the width of a select looks at.
const maxOptions = 2000

func (l *layouter) naturalRatio(b *box) (w, h, ratio float64) {
	el := b.el
	m := l.v.opts.Measurer
	f := b.s.font
	fm := m.Metrics(f)
	line := b.s.lineHeight
	if line < 0 {
		line = fm.Ascent + fm.Descent + fm.LineGap
	}
	text := func(s string) float64 {
		s = s[:min(len(s), 1000)]
		l.step(len(s) / 64)
		return clamp(m.Advance(strings.Join(strings.Fields(s), " "), f))
	}
	both := func(w, h float64) (float64, float64, float64) {
		if w > 0 && h > 0 {
			return w, h, w / h
		}
		return w, h, 0
	}
	image := func() (float64, float64, bool) {
		if l.v.opts.ImageSize == nil {
			return 0, 0, false
		}
		w, h, ok := l.v.opts.ImageSize(el)
		return clamp(max(w, 0)), clamp(max(h, 0)), ok
	}
	input := ""
	if el.Data == "input" {
		t, _ := el.GetAttribute("type")
		input = strings.ToLower(t)
	}
	switch el.Data {
	case "img":
		if w, h, ok := image(); ok {
			return both(w, h)
		}
		// A broken image shows its alternative text.
		if alt, _ := el.GetAttribute("alt"); alt != "" {
			return text(alt), line, 0
		}
		return 0, 0, 0
	case "video":
		if w, h, ok := image(); ok {
			return both(w, h)
		}
		return 300, 150, 0
	case "canvas":
		w, h = attrNumber(el, "width", 300), attrNumber(el, "height", 150)
		return both(w, h)
	case "audio":
		return 300, 54, 0
	case "svg":
		w, h = attrNumber(el, "width", -1), attrNumber(el, "height", -1)
		if v, ok := el.GetAttribute("viewBox"); ok {
			if p := strings.Fields(strings.ReplaceAll(v, ",", " ")); len(p) == 4 {
				vw, e1 := strconv.ParseFloat(p[2], 64)
				vh, e2 := strconv.ParseFloat(p[3], 64)
				if e1 == nil && e2 == nil && vw > 0 && vh > 0 {
					ratio = clamp(vw / vh)
				}
			}
		}
		switch {
		case w >= 0 && h >= 0:
			_, _, r := both(w, h)
			if ratio == 0 {
				ratio = r
			}
		case w >= 0 && ratio > 0:
			h = w / ratio
		case h >= 0 && ratio > 0:
			w = h * ratio
		case ratio == 0:
			if w < 0 {
				w = 300
			}
			if h < 0 {
				h = 150
			}
		}
		return w, h, ratio
	case "textarea":
		cols, rows := max(attrNumber(el, "cols", 20), 1), max(attrNumber(el, "rows", 2), 1)
		return clamp(cols * m.Advance("0", f)), clamp(rows * line), 0
	case "progress":
		return 10 * f.Size, f.Size, 0
	case "meter":
		return 5 * f.Size, f.Size, 0
	case "select":
		widest, n := 0.0, 0
		for c := el.FirstChild; c != nil && n < maxOptions; c = c.Next(el) {
			if c.Type == dom.ElementNode && c.Data == "option" {
				label, ok := c.GetAttribute("label")
				if !ok {
					label = c.TextContent()
				}
				widest = max(widest, text(label))
				n++
			}
		}
		rows := attrNumber(el, "size", 0)
		if rows == 0 && el.HasAttribute("multiple") {
			rows = 4
		}
		if rows > 1 {
			return widest + 4, clamp(rows * line), 0
		}
		return widest + 20, line, 0
	case "input":
		switch input {
		case "checkbox", "radio":
			return 13, 13, 0
		case "range":
			return 129, 16, 0
		case "color":
			return 44, 23, 0
		case "image":
			if w, h, ok := image(); ok {
				if w == 0 && h == 0 {
					return 300, 150, 0
				}
				return both(w, h)
			}
			alt, hasAlt := el.GetAttribute("alt")
			if hasAlt {
				return text(alt), line, 0
			}
			if src, hasSrc := el.GetAttribute("src"); hasSrc && src != "" {
				return text("Submit"), line, 0
			}
			return 0, line, 0
		case "button", "submit", "reset":
			label, ok := el.GetAttribute("value")
			if !ok {
				label = map[string]string{"submit": "Submit", "reset": "Reset"}[input]
			}
			return text(label), line, 0
		case "file":
			return text("Choose File No file chosen"), line, 0
		}
		size := max(attrNumber(el, "size", 20), 1)
		return clamp(math.Floor(size * f.Size * 0.574)), line, 0
	}
	// iframe, embed and object.
	return 300, 150, 0
}

// replacedSize returns the border box size of a replaced box (CSS 2 §10.3.2,
// §10.4 and §10.6.2).
func (l *layouter) replacedSize(b *box, cbW, cbH float64) (float64, float64) {
	s := b.s
	if cbW < 0 {
		l.edges(b, 0)
	}
	pbw := b.padding.horizontal() + b.border.horizontal()
	pbh := b.padding.vertical() + b.border.vertical()
	nw, nh, ratio := l.naturalRatio(b)
	if s.sizeContained {
		nw, nh, ratio = l.containedSize(b, "contain-intrinsic-width"), l.containedSize(b, "contain-intrinsic-height"), 0
	}
	if s.ratio > 0 && !(s.ratioAuto && ratio > 0) {
		ratio = s.ratio
	}
	content := func(n length, base, pb, room float64, width bool) (float64, bool) {
		if n.kind == lStretch && base >= 0 {
			return max(base-room-pb, 0), true
		}
		if v, ok := sized(n, base, pb, s.borderBox); ok {
			return v - pb, true
		}
		if contentKeyword(n) && nw >= 0 && base == cbW {
			if width {
				if _, definite := sized(s.height, cbH, pbh, s.borderBox); definite {
					return 0, false
				}
			}
			return nw, true
		}
		return 0, false
	}
	bound := func(n length, base, pb, room, def float64, width bool) float64 {
		if width && contentKeyword(n) && ratio > 0 {
			if h, definite := sized(s.height, cbH, pbh, s.borderBox); definite {
				return max(h-pbh, 0) * ratio
			}
		}
		if !width && contentKeyword(n) && nh >= 0 {
			return nh
		}
		if v, ok := content(n, base, pb, room, width); ok {
			return v
		}
		return def
	}
	minW, maxW := bound(s.minW, cbW, pbw, b.margin.horizontal(), 0, true), bound(s.maxW, cbW, pbw, b.margin.horizontal(), limit, true)
	minH, maxH := bound(s.minH, cbH, pbh, b.margin.vertical(), 0, false), bound(s.maxH, cbH, pbh, b.margin.vertical(), limit, false)
	maxW, maxH = max(maxW, minW), max(maxH, minH)
	cw := func(x float64) float64 { return min(max(x, minW), maxW) }
	chh := func(x float64) float64 { return min(max(x, minH), maxH) }
	w, hasW := content(s.width, cbW, pbw, b.margin.horizontal(), true)
	h, hasH := content(s.height, cbH, pbh, b.margin.vertical(), false)
	switch {
	case hasW && hasH:
		w, h = cw(w), chh(h)
	case hasW:
		w = cw(w)
		if ratio > 0 {
			h = w / ratio
		} else if h = nh; h < 0 {
			h = 150
		}
		h = chh(h)
	case hasH:
		h = chh(h)
		if ratio > 0 {
			w = h * ratio
		} else if w = nw; w < 0 {
			w = 300
		}
		w = cw(w)
	default:
		w, h = nw, nh
		switch {
		case w < 0 && ratio > 0:
			w = max(cbW-b.margin.horizontal()-pbw, 0)
			h = w / ratio
		case w < 0:
			w, h = 300, 150
		}
		// An explicit preferred aspect ratio replaces the natural ratio when
		// resolving the automatic size. Apply it before min/max constraints so
		// a height limit can transfer to width (CSS Sizing 4 §5.2).
		if ratio > 0 && w > 0 {
			h = w / ratio
		}
		h = max(h, 0)
		// Keep the ratio while meeting the bounds (the table of §10.4).
		if ratio > 0 && w > 0 && h > 0 {
			switch {
			case w > maxW && h > maxH:
				if maxW/w <= maxH/h {
					w, h = maxW, max(minH, maxW*h/w)
				} else {
					w, h = max(minW, maxH*w/h), maxH
				}
			case w < minW && h < minH:
				if minW/w <= minH/h {
					w, h = min(maxW, minH*w/h), minH
				} else {
					w, h = minW, min(maxH, minW*h/w)
				}
			case w < minW && h > maxH:
				w, h = minW, maxH
			case w > maxW && h < minH:
				w, h = maxW, minH
			case w > maxW:
				w, h = maxW, max(maxW*h/w, minH)
			case w < minW:
				w, h = minW, min(minW*h/w, maxH)
			case h > maxH:
				w, h = max(maxH*w/h, minW), maxH
			case h < minH:
				w, h = min(minH*w/h, maxW), minH
			}
		} else {
			w, h = cw(w), chh(h)
		}
	}
	return clamp(w + pbw), clamp(h + pbh)
}

// replacedHeight is the border box height of a replaced box that was given a
// width: its ratio decides if height is auto.
func (l *layouter) replacedHeight(b *box, w, cbW, cbH float64) float64 {
	_, h := l.replacedSize(b, cbW, cbH)
	ratio := b.s.ratio
	if ratio == 0 {
		_, _, ratio = l.naturalRatio(b)
	}
	if ratio <= 0 || !isAuto(b.s.height) {
		return h
	}
	inner := max(w-b.padding.horizontal()-b.border.horizontal(), 0)
	return limitHeight(b, inner/ratio+b.padding.vertical()+b.border.vertical(), cbH)
}

// isButton reports whether the box is an input that shows a label.
func isButton(b *box) bool {
	if b.el == nil || b.el.Data != "input" {
		return false
	}
	t, _ := b.el.GetAttribute("type")
	switch strings.ToLower(t) {
	case "button", "submit", "reset":
		return true
	}
	return false
}
