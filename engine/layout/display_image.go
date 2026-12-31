package layout

import (
	"math"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/paint"
)

func (p *painter) imageItem(b *box, border Rect, radii [4][2]float64, add func(DisplayItem)) {
	if p.l.v.opts.Image == nil || b.el == nil {
		return
	}
	switch b.el.Data {
	case "img", "video":
	case "input":
		if t, _ := b.el.GetAttribute("type"); !strings.EqualFold(t, "image") {
			return
		}
	default:
		return
	}
	pic, ok := p.l.v.opts.Image("", b.el)
	if !ok || pic == nil {
		return
	}
	nw, nh := pic.NaturalSize()
	if nw <= 0 || nh <= 0 || math.IsNaN(nw) || math.IsNaN(nh) {
		return
	}
	source := Rect{0, 0, nw, nh}
	if size := p.l.v.opts.ImageSize; size != nil {
		// A picture of a higher density is smaller than its pixels.
		if w, h, ok := size(b.el); ok && w > 0 && h > 0 {
			nw, nh = w, h
		}
	}
	content := inset(inset(border, b.border), b.padding)
	if content.W <= 0 || content.H <= 0 {
		return
	}
	w, h := content.W, content.H
	fit := paintValue(b.s, "object-fit").Keyword()
	switch fit {
	case "fill", "":
		w, h = content.W, content.H
	case "contain", "cover", "scale-down":
		s := math.Min(w/nw, h/nh)
		if fit == "cover" {
			s = math.Max(w/nw, h/nh)
		} else if fit == "scale-down" {
			s = math.Min(s, 1)
		}
		w, h = nw*s, nh*s
	case "none":
		w, h = nw, nh
	}
	pos := paintValue(b.s, "object-position")
	x, y := position(pos, w, h, content.W, content.H)
	dest := Rect{content.X + x, content.Y + y, w, h}
	nearest := false
	rendering := paintValue(b.s, "image-rendering").Keyword()
	if rendering == "pixelated" || rendering == "crisp-edges" {
		nearest = true
	}
	add(DisplayItem{Kind: DisplayImage, Picture: pic, Source: source, Dest: b.port.displayRect(dest), RepeatBox: b.port.displayRect(content), Transform: b.port.displayMap(), Nearest: nearest, Radii: insetRadii(radii, [4]float64{b.border[top] + b.padding[top], b.border[right] + b.padding[right], b.border[bottom] + b.padding[bottom], b.border[left] + b.padding[left]})})
}

// backgroundItems adds the background images of b. With canvas, the root box,
// they cover the canvas and are positioned by the root's edges.
func (p *painter) backgroundItems(b *box, border Rect, radii [4][2]float64, add func(DisplayItem), canvas *box) {
	if b.el == nil {
		return
	}
	frame := b
	if canvas != nil {
		frame = canvas
	}
	images := paintValue(b.s, "background-image").Split()
	for i := len(images) - 1; i >= 0; i-- {
		if len(images[i]) != 1 {
			continue
		}
		var pic Picture
		var gradient property.Item
		if images[i][0].Kind == property.URL && p.l.v.opts.Image != nil {
			pic, _ = p.l.v.opts.Image(images[i][0].Str, b.el)
		} else if images[i][0].Kind == property.Function && gradientKind(images[i][0].Str) != "" {
			gradient = images[i][0]
		}
		if pic == nil && gradient.Kind != property.Function {
			continue
		}
		origin := layerValue(paintValue(b.s, "background-origin"), i).Keyword()
		area := border
		if origin == "padding-box" || origin == "content-box" {
			area = inset(area, frame.border)
		}
		if origin == "content-box" {
			area = inset(area, frame.padding)
		}
		clip := layerValue(paintValue(b.s, "background-clip"), i).Keyword()
		clipBox := border
		var cuts [4]float64
		if clip == "padding-box" || clip == "content-box" {
			clipBox = inset(clipBox, b.border)
			cuts = [4]float64(b.border)
		}
		if clip == "content-box" {
			clipBox = inset(clipBox, b.padding)
			for j := range cuts {
				cuts[j] += b.padding[j]
			}
		}
		if canvas != nil {
			clipBox = Rect{W: p.l.v.opts.Width, H: p.l.v.opts.Height}
		}
		if layerValue(paintValue(b.s, "background-attachment"), i).Keyword() == "fixed" {
			area = Rect{W: p.l.v.opts.Width, H: p.l.v.opts.Height}
		}
		nw, nh := area.W, area.H // gradients have no natural dimensions or aspect ratio
		if pic != nil {
			nw, nh = pic.NaturalSize()
			if nw <= 0 || nh <= 0 {
				continue
			}
		}
		if nw <= 0 || nh <= 0 {
			continue
		}
		size := layerValue(paintValue(b.s, "background-size"), i)
		w, h := backgroundSize(size, nw, nh, area.W, area.H)
		if pic == nil {
			w, h = backgroundSizeGradient(size, area.W, area.H)
		}
		if w <= 0 || h <= 0 {
			continue
		}
		x, y := area.X+axisPosition(layerValue(paintValue(b.s, "background-position-x"), i), area.W-w), area.Y+axisPosition(layerValue(paintValue(b.s, "background-position-y"), i), area.H-h)
		repeat := layerValue(paintValue(b.s, "background-repeat"), i)
		repX, repY := "repeat", "repeat"
		if len(repeat) > 0 {
			repX = repeat[0].Str
			repY = repX
		}
		if len(repeat) > 1 {
			repY = repeat[1].Str
		}
		if repX == "repeat-x" {
			repX, repY = "repeat", "no-repeat"
		}
		if repX == "repeat-y" {
			repX, repY = "no-repeat", "repeat"
		}
		if repX == "round" {
			n := math.Max(1, math.Round(area.W/w))
			w = area.W / n
			x = area.X
			size := layerValue(paintValue(b.s, "background-size"), i)
			if pic != nil && (len(size) < 2 || size[1].Str == "auto") {
				h = w * nh / nw
			}
		}
		if repY == "round" {
			n := math.Max(1, math.Round(area.H/h))
			h = area.H / n
			y = area.Y
			size := layerValue(paintValue(b.s, "background-size"), i)
			if pic != nil && repX != "round" && (len(size) == 0 || size[0].Str == "auto") {
				w = h * nw / nh
			}
		}
		stepX, stepY := repeatStep(repX, w, area.W), repeatStep(repY, h, area.H)
		if repX == "space" && stepX > 0 {
			x = area.X
		}
		if repY == "space" && stepY > 0 {
			y = area.Y
		}
		if w <= 0 || h <= 0 {
			continue
		}
		var source *paint.PaintSource
		if pic == nil {
			var ok bool
			source, ok = resolveGradient(gradient, b.s, w, h)
			if !ok {
				continue
			}
		}
		item := DisplayItem{Kind: DisplayImage, Picture: pic, Gradient: source, Source: Rect{W: nw, H: nh}, Dest: b.port.displayRect(Rect{x, y, w, h}), RepeatBox: b.port.displayRect(clipBox), TileStep: Rect{W: stepX, H: stepY}, Transform: b.port.displayMap(), Radii: insetRadii(radii, cuts)}
		add(item)
	}
}

func layerValue(v property.Value, i int) property.Value {
	parts := v.Split()
	if len(parts) == 0 {
		return nil
	}
	return parts[min(i, len(parts)-1)]
}

func backgroundSize(v property.Value, nw, nh, bw, bh float64) (float64, float64) {
	if len(v) == 1 && (v.Keyword() == "cover" || v.Keyword() == "contain") {
		s := math.Min(bw/nw, bh/nh)
		if v.Keyword() == "cover" {
			s = math.Max(bw/nw, bh/nh)
		}
		return nw * s, nh * s
	}
	w, h := nw, nh
	var okW, okH bool
	if len(v) > 0 {
		w, okW = lengthOf(v[:1]).resolve(bw)
	}
	if len(v) > 1 {
		h, okH = lengthOf(v[1:2]).resolve(bh)
	}
	if !okW && okH {
		w = h * nw / nh
	}
	if okW && !okH {
		h = w * nh / nw
	}
	if !okW && !okH {
		w, h = nw, nh
	}
	return max(w, 0), max(h, 0)
}
func repeatStep(kind string, tile, area float64) float64 {
	switch kind {
	case "repeat", "round":
		return tile
	case "space":
		n := math.Floor(area / tile)
		if n >= 2 {
			return (area - tile) / (n - 1)
		}
	}
	return 0
}

func inset(r Rect, e edges) Rect {
	r.X += e[left]
	r.Y += e[top]
	r.W = max(r.W-e.horizontal(), 0)
	r.H = max(r.H-e.vertical(), 0)
	return r
}

func backgroundColorBox(b *box, border Rect) (Rect, [4]float64) {
	var cuts [4]float64
	v := paintValue(b.s, "background-clip").Split()
	clip := "border-box"
	if len(v) > 0 {
		clip = v[len(v)-1].Keyword()
	}
	if clip == "padding-box" || clip == "content-box" {
		border = inset(border, b.border)
		cuts = [4]float64(b.border)
	}
	if clip == "content-box" {
		border = inset(border, b.padding)
		for i := range cuts {
			cuts[i] += b.padding[i]
		}
	}
	return border, cuts
}

func hasBackgroundImage(b *box) bool {
	for _, layer := range paintValue(b.s, "background-image").Split() {
		if len(layer) == 1 && (layer[0].Kind == property.URL || layer[0].Kind == property.Function && gradientKind(layer[0].Str) != "") {
			return true
		}
	}
	return false
}

// position resolves the computed position axes, including side offsets.
func position(v property.Value, imageW, imageH, boxW, boxH float64) (float64, float64) {
	x, y := .5*(boxW-imageW), .5*(boxH-imageH)
	if len(v) > 0 {
		x = axisPosition(v[:1], boxW-imageW)
	}
	if len(v) > 1 {
		y = axisPosition(v[1:2], boxH-imageH)
	}
	return x, y
}

func axisPosition(v property.Value, room float64) float64 {
	if len(v) == 0 {
		return 0
	}
	switch v.Keyword() {
	case "center":
		return room / 2
	case "right", "bottom":
		return room
	}
	switch v[0].Kind {
	case property.Percentage:
		return room * v[0].Num / 100
	case property.MathValue:
		if v[0].Math != nil {
			m := v[0].Math.Resolve(func(n float64, unit string) (float64, string) {
				if unit == "%" {
					return n * room / 100, "px"
				}
				return n, unit
			})
			if m.Op == 'v' {
				return clamp(m.Num)
			}
		}
	}
	return lengthOf(v).or(math.Abs(room), 0)
}
