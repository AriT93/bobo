package web

import (
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"golang.org/x/net/html/atom"
)

const space = " \t\n\r\f"

type candidate struct {
	src      string
	density  float64
	width    uint64
	hasWidth bool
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
	candidates := parseSrcset(getAttr(n, "srcset"))
	var best candidate
	var widths, one bool
	var slot float64
	choose := func(c candidate) {
		if best.src == "" || best.density < env.Resolution && c.density > best.density || c.density >= env.Resolution && c.density < best.density {
			best = c
		}
	}
	for _, c := range candidates {
		density := c.density
		if c.hasWidth {
			if !widths {
				slot = sourceSize(sizes, env, img)
			}
			widths = true
			if slot == 0 {
				density = math.Inf(1)
			} else {
				density = float64(c.width) / slot
			}
		}
		one = one || density == 1
		c.density = density
		choose(c)
	}
	if src := getAttr(n, "src"); n.Is(atom.Img) && src != "" && !widths && !one {
		choose(candidate{src: src, density: 1})
	}
	return best
}

// parseSrcset follows the URL and descriptor tokenization used by the HTML
// image candidate parser. Commas in URLs stay in the URL token (notably for
// data URLs); descriptor commas split candidates only outside parentheses.
func parseSrcset(input string) []candidate {
	var out []candidate
	for pos := 0; pos < len(input); {
		for pos < len(input) && (isSpace(input[pos]) || input[pos] == ',') {
			pos++
		}
		if pos == len(input) {
			break
		}
		start := pos
		for pos < len(input) && !isSpace(input[pos]) {
			pos++
		}
		url := input[start:pos]
		if strings.HasSuffix(url, ",") {
			url = strings.TrimRight(url, ",")
			if url != "" {
				out = append(out, candidate{src: url, density: 1})
			}
			continue
		}
		if url == "" {
			continue
		}
		var descriptors []string
		var current strings.Builder
		state := byte(0) // descriptor, parens, or after descriptor
		for pos < len(input) {
			ch := input[pos]
			switch state {
			case 0:
				switch {
				case isSpace(ch):
					if current.Len() != 0 {
						descriptors = append(descriptors, current.String())
						current.Reset()
					}
					state = 2
				case ch == ',':
					if current.Len() != 0 {
						descriptors = append(descriptors, current.String())
					}
					pos++
					goto candidateDone
				case ch == '(':
					current.WriteByte(ch)
					state = 1
				default:
					current.WriteByte(ch)
				}
			case 1:
				current.WriteByte(ch)
				if ch == ')' {
					state = 0
				}
			case 2:
				if !isSpace(ch) {
					state = 0
					continue
				}
			}
			pos++
		}
		if current.Len() != 0 {
			descriptors = append(descriptors, current.String())
		}
	candidateDone:
		if c, ok := parseSrcsetCandidate(url, descriptors); ok {
			out = append(out, c)
		}
	}
	return out
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func parseSrcsetCandidate(url string, descriptors []string) (candidate, bool) {
	c := candidate{src: url, density: 1}
	var hasDensity, hasHeight bool
	for _, descriptor := range descriptors {
		if v, ok := strings.CutSuffix(descriptor, "w"); ok {
			if c.hasWidth || hasDensity || v == "" || strings.Trim(v, "0123456789") != "" {
				return candidate{}, false
			}
			width, err := strconv.ParseUint(v, 10, 64)
			if err != nil || width == 0 {
				return candidate{}, false
			}
			c.width, c.hasWidth = width, true
		} else if v, ok := strings.CutSuffix(descriptor, "h"); ok {
			if hasHeight || hasDensity || v == "" || strings.Trim(v, "0123456789") != "" {
				return candidate{}, false
			}
			height, err := strconv.ParseUint(v, 10, 64)
			if err != nil || height == 0 {
				return candidate{}, false
			}
			hasHeight = true
		} else if v, ok := strings.CutSuffix(descriptor, "x"); ok {
			if hasDensity || c.hasWidth || hasHeight {
				return candidate{}, false
			}
			density, ok := parseSrcsetDensity(v)
			if !ok {
				return candidate{}, false
			}
			c.density, hasDensity = density, true
		} else {
			return candidate{}, false
		}
	}
	if hasHeight && !c.hasWidth {
		return candidate{}, false
	}
	return c, true
}

func parseSrcsetDensity(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	i := 0
	if s[0] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		fraction := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			fraction++
		}
		if fraction == 0 {
			return 0, false
		}
		digits += fraction
	}
	if digits == 0 {
		return 0, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return 0, false
		}
	}
	if i != len(s) {
		return 0, false
	}
	d, err := strconv.ParseFloat(s, 64)
	return d, err == nil && !math.IsInf(d, 0) && !math.IsNaN(d) && d >= 0
}

func sourceSize(s string, env sheet.Environment, img *dom.Node) float64 {
	lengths := property.DefaultLengths
	lengths.ViewportWidth, lengths.ViewportHeight = env.Width, env.Height
	for _, part := range syntax.Split(syntax.ParseValues(s)) {
		if len(part) == 1 && part[0].Is("auto") {
			if allowsAutoSizes(img) {
				if width, rendered := renderedImageWidth(img); rendered {
					return width
				}
			}
			continue
		}
		if len(part) == 0 {
			continue
		}
		i := len(part) - 1
		length, ok := sourceSizeLength.Match(part[i:])
		if !ok || len(length) != 1 {
			continue
		}
		item := length[0]
		var px float64
		var unit string
		switch item.Kind {
		case property.Dimension:
			px, unit = property.Absolute(item.Num, item.Str, &lengths)
		case property.MathValue:
			m := item.Math.Resolve(func(n float64, u string) (float64, string) {
				return property.Absolute(n, u, &lengths)
			})
			if m.Op == 'v' {
				px, unit = m.Num, m.Unit
			}
		}
		if unit != "px" || px < 0 || math.IsNaN(px) || math.IsInf(px, 0) {
			continue
		}
		if i == 0 || part[i-1].Type == syntax.Whitespace && sheet.ParseMediaText(syntax.Serialize(syntax.Trim(part[:i]))).Matches(&env) {
			return px
		}
	}
	return env.Width
}

var sourceSizeLength, _ = property.ParseSyntax("<length>")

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
