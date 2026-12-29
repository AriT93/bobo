package web

import (
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/dom"
	"golang.org/x/net/html/atom"
)

const space = " \t\n\r\f"

type candidate struct {
	src     string
	density float64
}

func imageType(s string) bool {
	switch lower(strings.TrimSpace(strings.SplitN(s, ";", 2)[0])) {
	case "", "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/svg+xml", "image/x-icon", "image/vnd.microsoft.icon":
		return true
	}
	return false
}

func selectImage(n *dom.Node, env sheet.Environment) candidate {
	img := n
	if p := n.Parent; p != nil && p.Is(atom.Picture) {
		for s := p.FirstChild; s != nil && s != n; s = s.NextSibling {
			if !s.Is(atom.Source) || !imageType(getAttr(s, "type")) || !sheet.ParseMediaText(getAttr(s, "media")).Matches(&env) {
				continue
			}
			sizes := getAttr(s, "sizes")
			if _, hasSizes := s.GetAttributeNS("", "sizes"); !hasSizes {
				sizes = getAttr(img, "sizes")
			}
			if c := selectSource(s, env, sizes, img); c.src != "" {
				return c
			}
		}
	}
	return selectSource(n, env, getAttr(n, "sizes"), img)
}

func selectSource(n *dom.Node, env sheet.Environment, sizes string, img *dom.Node) candidate {
	set := getAttr(n, "srcset")
	var best candidate
	var widths, one bool
	var slot float64
	choose := func(c candidate) {
		if best.src == "" || best.density < env.Resolution && c.density > best.density || c.density >= env.Resolution && c.density < best.density {
			best = c
		}
	}
	for set != "" {
		set = strings.TrimLeft(set, space+",")
		i := strings.IndexAny(set, space)
		if i < 0 {
			i = len(set)
		}
		src := set[:i]
		set = set[i:]
		desc := ""
		if strings.HasSuffix(src, ",") {
			src = strings.TrimRight(src, ",")
		} else {
			desc, set, _ = strings.Cut(set, ",")
			desc = strings.Trim(desc, space)
		}
		if src == "" {
			continue
		}
		density := 1.0
		if v, ok := strings.CutSuffix(desc, "w"); ok {
			width, err := strconv.ParseUint(v, 10, 32)
			if err != nil || width == 0 {
				continue
			}
			if !widths {
				slot = sourceSize(sizes, env, img)
			}
			widths = true
			density = float64(width) / max(slot, 0.01)
		} else if v, ok := strings.CutSuffix(desc, "x"); ok {
			x, err := strconv.ParseFloat(v, 64)
			if err != nil || x <= 0 || math.IsInf(x, 0) || math.IsNaN(x) {
				continue
			}
			density = x
		} else if desc != "" {
			continue
		}
		one = one || density == 1
		choose(candidate{src, density})
	}
	if src := getAttr(n, "src"); n.Is(atom.Img) && src != "" && !widths && !one {
		choose(candidate{src, 1})
	}
	return best
}

func sourceSize(s string, env sheet.Environment, img *dom.Node) float64 {
	lengths := property.DefaultLengths
	lengths.ViewportWidth, lengths.ViewportHeight = env.Width, env.Height
	s = stripCSSComments(s)
	for part := range strings.SplitSeq(s, ",") {
		part = strings.Trim(part, space)
		if lower(part) == "auto" {
			if allowsAutoSizes(img) {
				if width, rendered := renderedImageWidth(img); rendered {
					return width
				}
			}
			continue
		}
		i := strings.LastIndexAny(part, space) + 1
		length := lower(part[i:])
		if length == "0" {
			return 0
		}
		j := strings.IndexFunc(length, func(r rune) bool { return r != '.' && (r < '0' || r > '9') })
		if j <= 0 {
			continue
		}
		value, err := strconv.ParseFloat(length[:j], 64)
		if err != nil || math.IsInf(value, 0) {
			continue
		}
		px, unit := property.Absolute(value, length[j:], &lengths)
		if unit == "px" && (i == 0 || sheet.ParseMediaText(part[:i]).Matches(&env)) {
			return px
		}
	}
	return env.Width
}

func stripCSSComments(s string) string {
	if !strings.Contains(s, "/*") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && (s[i] != '*' || s[i+1] != '/') {
				i++
			}
			if i+1 == len(s) {
				break
			}
			i += 2
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func allowsAutoSizes(img *dom.Node) bool {
	if img == nil {
		return false
	}
	n, ok := img.Wrapper.(*node)
	if !ok || lower(n.attr("loading")) != "lazy" {
		return false
	}
	sizes := strings.TrimSpace(lower(n.attr("sizes")))
	return sizes == "auto" || strings.HasPrefix(sizes, "auto,")
}

func renderedImageWidth(img *dom.Node) (float64, bool) {
	n, ok := img.Wrapper.(*node)
	if !ok {
		return 0, false
	}
	if !img.Connected() {
		if n.image != nil {
			n.image.hasAutoSize = false
			n.image.lastAutoSize = 0
		}
		return 0, false
	}
	boxes, err := n.w.view().ClientRects(img)
	if err == nil && len(boxes) != 0 {
		_, _, content, err := n.w.view().Size(img)
		if err == nil {
			if n.image == nil {
				n.image = &image{}
			}
			n.image.lastAutoSize, n.image.hasAutoSize = content.W, true
			return content.W, true
		}
	}
	if n.image == nil {
		return 0, false
	}
	return n.image.lastAutoSize, n.image.hasAutoSize
}
