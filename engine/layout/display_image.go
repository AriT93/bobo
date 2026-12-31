package layout

import (
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
)

func (p *painter) imageItem(b *box, border Rect, add func(DisplayItem)) {
	if p.l.v.opts.Image == nil || b.el == nil {
		return
	}
	url := ""
	switch b.el.Data {
	case "img":
		url, _ = b.el.GetAttribute("src")
	case "video":
		url, _ = b.el.GetAttribute("poster")
	case "input":
		t, _ := b.el.GetAttribute("type")
		if strings.EqualFold(t, "image") {
			url, _ = b.el.GetAttribute("src")
		}
	default:
		return
	}
	if url == "" {
		return
	}
	pic, ok := p.l.v.opts.Image(url, b.el)
	if !ok || pic == nil {
		return
	}
	nw, nh := pic.NaturalSize()
	if nw <= 0 || nh <= 0 || math.IsNaN(nw) || math.IsNaN(nh) {
		return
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
	source := Rect{0, 0, nw, nh}
	if fit == "cover" {
		sw, sh := content.W/w*nw, content.H/h*nh
		sx, sy := position(pos, sw, sh, nw, nh)
		source = Rect{sx, sy, sw, sh}
		dest = content
	}
	nearest := false
	rendering := paintValue(b.s, "image-rendering").Keyword()
	if rendering == "pixelated" || rendering == "crisp-edges" {
		nearest = true
	}
	add(DisplayItem{Kind: DisplayImage, Picture: pic, Source: source, Dest: b.port.m.rect(dest), RepeatBox: b.port.m.rect(content), Nearest: nearest})
}

func (p *painter) backgroundItems(b *box, border Rect, add func(DisplayItem)) {
	if p.l.v.opts.Image == nil || b.el == nil {
		return
	}
	images := paintValue(b.s, "background-image").Split()
	for i := len(images) - 1; i >= 0; i-- {
		if len(images[i]) != 1 || images[i][0].Kind != property.URL {
			continue
		}
		pic, ok := p.l.v.opts.Image(images[i][0].Str, b.el)
		if !ok || pic == nil {
			continue
		}
		nw, nh := pic.NaturalSize()
		if nw <= 0 || nh <= 0 {
			continue
		}
		origin := layerString(paintValue(b.s, "background-origin"), i, "padding-box")
		area := border
		if origin == "padding-box" || origin == "content-box" {
			area = inset(area, b.border)
		}
		if origin == "content-box" {
			area = inset(area, b.padding)
		}
		clip := layerString(paintValue(b.s, "background-clip"), i, "border-box")
		clipBox := border
		if clip == "padding-box" || clip == "content-box" {
			clipBox = inset(clipBox, b.border)
		}
		if clip == "content-box" {
			clipBox = inset(clipBox, b.padding)
		}
		w, h := backgroundSize(layerValue(paintValue(b.s, "background-size"), i), nw, nh, area.W, area.H)
		posX := layerString(paintValue(b.s, "background-position-x"), i, "0%")
		posY := layerString(paintValue(b.s, "background-position-y"), i, "0%")
		x, y := area.X+parsePosition(posX, area.W-w), area.Y+parsePosition(posY, area.H-h)
		repeat := strings.Fields(layerString(paintValue(b.s, "background-repeat"), i, "repeat"))
		rx, ry := true, true
		if len(repeat) > 0 {
			rx = repeat[0] != "no-repeat"
			ry = repeat[0] != "no-repeat"
		}
		if len(repeat) > 1 {
			ry = repeat[1] != "no-repeat"
		} else if len(repeat) == 1 && repeat[0] == "repeat-x" {
			ry = false
		} else if len(repeat) == 1 && repeat[0] == "repeat-y" {
			rx = false
		}
		stepX, stepY := 0.0, 0.0
		if rx {
			stepX = w
		}
		if ry {
			stepY = h
		}
		if w <= 0 || h <= 0 {
			continue
		}
		item := DisplayItem{Kind: DisplayImage, Picture: pic, Source: Rect{W: nw, H: nh}, Dest: b.port.m.rect(Rect{x, y, w, h}), RepeatBox: b.port.m.rect(clipBox), TileStep: b.port.m.rect(Rect{W: stepX, H: stepY})}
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
func layerString(v property.Value, i int, def string) string {
	part := layerValue(v, i)
	if len(part) == 0 {
		return def
	}
	return part.String()
}

func backgroundSize(v property.Value, nw, nh, bw, bh float64) (float64, float64) {
	parts := strings.Fields(v.String())
	if len(parts) == 1 && (parts[0] == "cover" || parts[0] == "contain") {
		s := math.Min(bw/nw, bh/nh)
		if parts[0] == "cover" {
			s = math.Max(bw/nw, bh/nh)
		}
		return nw * s, nh * s
	}
	if len(parts) == 0 || parts[0] == "auto" {
		return nw, nh
	}
	w, okW := sizeLength(parts[0], bw)
	h, okH := nw, false
	if len(parts) > 1 {
		h, okH = sizeLength(parts[1], bh)
	}
	if !okW {
		w = nw
	}
	if !okH {
		if w != nw {
			h = w * nh / nw
		} else {
			h = nh
		}
	}
	return w, h
}
func sizeLength(s string, base float64) (float64, bool) {
	if strings.HasSuffix(s, "%") {
		n, e := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		return base * n / 100, e == nil
	}
	for _, unit := range []string{"px", "em", "rem", "vw", "vh"} {
		if strings.HasSuffix(s, unit) {
			n, e := strconv.ParseFloat(strings.TrimSuffix(s, unit), 64)
			if unit != "px" {
				return 0, false
			}
			return n, e == nil
		}
	}
	n, e := strconv.ParseFloat(s, 64)
	return n, e == nil
}

func inset(r Rect, e edges) Rect {
	r.X += e[left]
	r.Y += e[top]
	r.W = max(r.W-e.horizontal(), 0)
	r.H = max(r.H-e.vertical(), 0)
	return r
}

// position resolves the two most common object-position forms, including percentages.
func position(v property.Value, imageW, imageH, boxW, boxH float64) (float64, float64) {
	parts := strings.Fields(v.String())
	x, y := "50%", "50%"
	if len(parts) > 0 {
		x = parts[0]
	}
	if len(parts) > 1 {
		y = parts[1]
	} else if x == "top" || x == "bottom" {
		y = x
		x = "50%"
	}
	return parsePosition(x, boxW-imageW), parsePosition(y, boxH-imageH)
}

func parsePosition(v string, room float64) float64 {
	if strings.HasSuffix(v, "%") {
		n, e := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if e == nil {
			return (room) * n / 100
		}
	}
	if strings.HasSuffix(v, "px") {
		n, e := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
		if e == nil {
			return n
		}
	}
	switch v {
	case "right", "bottom":
		return room
	case "center":
		return room / 2
	}
	return 0
}
