package property

import (
	"math"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// Color is a color value.
type Color struct {
	// Name is set for named colors, system colors, transparent and
	// currentcolor, which keep their keyword until computed.
	Name string
	// Space is "rgb", "lab", "lch", "oklab", "oklch" or a color() space.
	// RGB channels run from 0 to 255.
	Space string
	C     [3]float64
	A     float64
	// None marks channels written as none; bit 3 is alpha.
	None uint8
}

// IsCurrent reports whether c is currentcolor.
func (c *Color) IsCurrent() bool { return c.Name == "currentcolor" }

// RGBA returns sRGB channels from 0 to 255 and alpha from 0 to 1. It is only
// exact for rgb colors, which include all legacy syntax.
func (c *Color) RGBA() (r, g, b, a float64) {
	if c.Space != "rgb" {
		return 0, 0, 0, c.A
	}
	return c.C[0], c.C[1], c.C[2], c.A
}

func alphaString(a float64) string {
	// Browsers keep about 8 bits of legacy alpha.
	r := math.Round(a*100) / 100
	if math.Round(r*255) != math.Round(a*255) {
		r = math.Round(a*1000) / 1000
	}
	return syntax.FormatNumber(r)
}

// String serializes c per CSS Color.
func (c *Color) String() string {
	if c.Name != "" {
		return c.Name
	}
	n := func(i int) string {
		if c.None&(1<<i) != 0 {
			return "none"
		}
		return syntax.FormatNumber(c.C[i])
	}
	if c.Space == "rgb" {
		ch := func(v float64) string { return strconv.Itoa(int(math.Round(min(max(v, 0), 255)))) }
		s := ch(c.C[0]) + ", " + ch(c.C[1]) + ", " + ch(c.C[2])
		if c.A < 1 {
			return "rgba(" + s + ", " + alphaString(c.A) + ")"
		}
		return "rgb(" + s + ")"
	}
	s := n(0) + " " + n(1) + " " + n(2)
	switch {
	case c.None&8 != 0:
		s += " / none"
	case c.A < 1:
		s += " / " + syntax.FormatNumber(c.A)
	}
	switch c.Space {
	case "lab", "lch", "oklab", "oklch":
		return c.Space + "(" + s + ")"
	}
	return "color(" + c.Space + " " + s + ")"
}

var namedColors = map[string]uint32{}

func init() {
	const list = "aliceblue f0f8ff antiquewhite faebd7 aqua 00ffff aquamarine 7fffd4 azure f0ffff beige f5f5dc bisque ffe4c4 black 000000 blanchedalmond ffebcd blue 0000ff blueviolet 8a2be2 brown a52a2a burlywood deb887 cadetblue 5f9ea0 chartreuse 7fff00 chocolate d2691e coral ff7f50 cornflowerblue 6495ed cornsilk fff8dc crimson dc143c cyan 00ffff darkblue 00008b darkcyan 008b8b darkgoldenrod b8860b darkgray a9a9a9 darkgreen 006400 darkgrey a9a9a9 darkkhaki bdb76b darkmagenta 8b008b darkolivegreen 556b2f darkorange ff8c00 darkorchid 9932cc darkred 8b0000 darksalmon e9967a darkseagreen 8fbc8f darkslateblue 483d8b darkslategray 2f4f4f darkslategrey 2f4f4f darkturquoise 00ced1 darkviolet 9400d3 deeppink ff1493 deepskyblue 00bfff dimgray 696969 dimgrey 696969 dodgerblue 1e90ff firebrick b22222 floralwhite fffaf0 forestgreen 228b22 fuchsia ff00ff gainsboro dcdcdc ghostwhite f8f8ff gold ffd700 goldenrod daa520 gray 808080 green 008000 greenyellow adff2f grey 808080 honeydew f0fff0 hotpink ff69b4 indianred cd5c5c indigo 4b0082 ivory fffff0 khaki f0e68c lavender e6e6fa lavenderblush fff0f5 lawngreen 7cfc00 lemonchiffon fffacd lightblue add8e6 lightcoral f08080 lightcyan e0ffff lightgoldenrodyellow fafad2 lightgray d3d3d3 lightgreen 90ee90 lightgrey d3d3d3 lightpink ffb6c1 lightsalmon ffa07a lightseagreen 20b2aa lightskyblue 87cefa lightslategray 778899 lightslategrey 778899 lightsteelblue b0c4de lightyellow ffffe0 lime 00ff00 limegreen 32cd32 linen faf0e6 magenta ff00ff maroon 800000 mediumaquamarine 66cdaa mediumblue 0000cd mediumorchid ba55d3 mediumpurple 9370db mediumseagreen 3cb371 mediumslateblue 7b68ee mediumspringgreen 00fa9a mediumturquoise 48d1cc mediumvioletred c71585 midnightblue 191970 mintcream f5fffa mistyrose ffe4e1 moccasin ffe4b5 navajowhite ffdead navy 000080 oldlace fdf5e6 olive 808000 olivedrab 6b8e23 orange ffa500 orangered ff4500 orchid da70d6 palegoldenrod eee8aa palegreen 98fb98 paleturquoise afeeee palevioletred db7093 papayawhip ffefd5 peachpuff ffdab9 peru cd853f pink ffc0cb plum dda0dd powderblue b0e0e6 purple 800080 rebeccapurple 663399 red ff0000 rosybrown bc8f8f royalblue 4169e1 saddlebrown 8b4513 salmon fa8072 sandybrown f4a460 seagreen 2e8b57 seashell fff5ee sienna a0522d silver c0c0c0 skyblue 87ceeb slateblue 6a5acd slategray 708090 slategrey 708090 snow fffafa springgreen 00ff7f steelblue 4682b4 tan d2b48c teal 008080 thistle d8bfd8 tomato ff6347 turquoise 40e0d0 violet ee82ee wheat f5deb3 white ffffff whitesmoke f5f5f5 yellow ffff00 yellowgreen 9acd32"
	f := strings.Fields(list)
	for i := 0; i+1 < len(f); i += 2 {
		n, _ := strconv.ParseUint(f[i+1], 16, 32)
		namedColors[f[i]] = uint32(n)
	}
}

// System colors, light and dark.
var systemColors = map[string][2]uint32{
	"canvas": {0xffffff, 0x121212}, "canvastext": {0x000000, 0xffffff},
	"linktext": {0x0000ee, 0x9e9eff}, "visitedtext": {0x551a8b, 0xd0adf0},
	"activetext": {0xff0000, 0xff9e9e}, "buttonface": {0xefefef, 0x6b6b6b},
	"buttontext": {0x000000, 0xffffff}, "buttonborder": {0x767676, 0x767676},
	"field": {0xffffff, 0x3b3b3b}, "fieldtext": {0x000000, 0xffffff},
	"highlight": {0xb5d5ff, 0x3b5a86}, "highlighttext": {0x000000, 0xffffff},
	"selecteditem": {0x0064e1, 0x0064e1}, "selecteditemtext": {0xffffff, 0xffffff},
	"mark": {0xffff00, 0xffff00}, "marktext": {0x000000, 0x000000},
	"graytext": {0x808080, 0x808080}, "accentcolor": {0x0075ff, 0x99c8ff},
	"accentcolortext": {0xffffff, 0x000000},
}

func rgb(n uint32, a float64) *Color {
	return &Color{Space: "rgb", C: [3]float64{float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n & 255)}, A: a}
}

// Resolve turns keyword colors into their channels. currentcolor stays.
func (c *Color) Resolve(dark bool) *Color {
	if c.Name == "" || c.IsCurrent() {
		return c
	}
	if c.Name == "transparent" {
		return rgb(0, 0)
	}
	if n, ok := namedColors[c.Name]; ok {
		return rgb(n, 1)
	}
	i := 0
	if dark {
		i = 1
	}
	return rgb(systemColors[c.Name][i], 1)
}

// parseColor parses a color. quirk allows hex colors without "#".
func parseColor(v *syntax.Value) (*Color, bool) {
	switch v.Type {
	case syntax.Ident:
		n := syntax.Lower(v.Text)
		_, named := namedColors[n]
		_, system := systemColors[n]
		if named || system || n == "transparent" || n == "currentcolor" {
			return &Color{Name: n, A: 1}, true
		}
	case syntax.Hash:
		return hexColor(v.Text)
	case syntax.Function:
		return colorFunction(v)
	}
	return nil, false
}

func hexColor(s string) (*Color, bool) {
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return nil, false
	}
	x := uint32(n)
	a := uint32(255)
	switch len(s) {
	case 3, 4:
		if len(s) == 4 {
			a = x & 15 * 17
			x >>= 4
		}
		x = (x>>8&15)*17<<16 | (x>>4&15)*17<<8 | (x&15)*17
	case 6:
	case 8:
		a = x & 255
		x >>= 8
	default:
		return nil, false
	}
	return rgb(x, float64(a)/255), true
}

type channel struct {
	n       float64
	percent bool
	number  bool
	none    bool
}

// component reads a number, percentage, angle (in degrees), none or a math
// function.
func component(v *syntax.Value, angle bool) (channel, bool) {
	switch v.Type {
	case syntax.Number:
		return channel{n: v.Num, number: true}, true
	case syntax.Percentage:
		return channel{n: v.Num, percent: true}, !angle
	case syntax.Dimension:
		u := syntax.Lower(v.Text)
		if angle && units[u] == tAngle {
			n, _ := canonicalUnit(v.Num, u)
			return channel{n: n}, true
		}
	case syntax.Ident:
		if v.Is("none") {
			return channel{none: true}, true
		}
	case syntax.Function:
		m, t, ok := parseMath(v, 0)
		if !ok || m.Op != 'v' {
			return channel{}, false
		}
		n := m.Num
		if math.IsNaN(n) {
			n = 0
		}
		switch t {
		case tNumber:
			return channel{n: n, number: true}, true
		case tPercent:
			return channel{n: n, percent: true}, !angle
		case tAngle:
			return channel{n: n}, angle
		}
	}
	return channel{}, false
}

var colorSpaces = map[string]bool{
	"srgb": true, "srgb-linear": true, "display-p3": true, "a98-rgb": true, "prophoto-rgb": true,
	"rec2020": true, "xyz": true, "xyz-d50": true, "xyz-d65": true,
}

func colorFunction(v *syntax.Value) (*Color, bool) {
	name := syntax.Lower(v.Text)
	var args []*syntax.Value
	commas, slash := 0, -1
	for i := range v.Args {
		switch a := &v.Args[i]; {
		case a.Type == syntax.Whitespace:
		case a.Type == syntax.Comma:
			if commas != len(args)-1 {
				return nil, false
			}
			commas++
		case a.IsDelim("/"):
			if slash >= 0 {
				return nil, false
			}
			slash = len(args)
		default:
			args = append(args, a)
		}
	}
	space := ""
	switch name {
	case "rgb", "rgba":
		name, space = "rgb", "rgb"
	case "hsl", "hsla":
		name, space = "hsl", "rgb"
	case "hwb":
		space = "rgb"
	case "lab", "lch", "oklab", "oklch":
		space = name
	case "color":
		if len(args) == 0 || args[0].Type != syntax.Ident || !colorSpaces[syntax.Lower(args[0].Text)] {
			return nil, false
		}
		space = syntax.Lower(args[0].Text)
		if space == "xyz" {
			space = "xyz-d65"
		}
		args = args[1:]
		slash--
	default:
		return nil, false
	}
	legacy := commas > 0
	if legacy {
		if name != "rgb" && name != "hsl" || slash >= 0 || commas != len(args)-1 {
			return nil, false
		}
		if len(args) == 4 {
			slash = 3
		}
	}
	if len(args) != 3 && !(len(args) == 4 && slash == 3) || len(args) == 3 && slash >= 0 && slash != 3 {
		return nil, false
	}
	c := &Color{Space: space, A: 1}
	var ch [3]channel
	for i := range ch {
		hue := (name == "hsl" || name == "hwb") && i == 0 || (name == "lch" || name == "oklch") && i == 2
		x, ok := component(args[i], hue)
		if !ok || legacy && x.none {
			return nil, false
		}
		ch[i] = x
	}
	if len(args) == 4 {
		a, ok := component(args[3], false)
		if !ok || legacy && a.none {
			return nil, false
		}
		if a.percent {
			a.n /= 100
		}
		c.A = min(max(a.n, 0), 1)
		if a.none {
			c.A, c.None = 0, 8
		}
	}
	switch name {
	case "rgb":
		if legacy && (ch[0].percent != ch[1].percent || ch[1].percent != ch[2].percent) {
			return nil, false
		}
		for i, x := range ch {
			if x.percent {
				x.n = x.n * 255 / 100
			}
			c.C[i] = min(max(x.n, 0), 255)
		}
		c.None &^= 8
	case "hsl", "hwb":
		if legacy && (!ch[1].percent || !ch[2].percent) {
			return nil, false
		}
		h := math.Mod(ch[0].n, 360)
		if h < 0 {
			h += 360
		}
		a, b := min(max(ch[1].n/100, 0), 1), min(max(ch[2].n/100, 0), 1)
		if name == "hsl" {
			c.C = hsl(h, a, b)
		} else if a+b >= 1 {
			g := a / (a + b) * 255
			c.C = [3]float64{g, g, g}
		} else {
			c.C = hsl(h, 1, 0.5)
			for i := range c.C {
				c.C[i] = c.C[i]*(1-a-b) + a*255
			}
		}
		c.None = 0
	default:
		// The percentage that equals 1 for each channel.
		ref := [3]float64{1, 1, 1}
		switch name {
		case "lab":
			ref = [3]float64{100, 125, 125}
		case "lch":
			ref = [3]float64{100, 150, 1}
		case "oklab":
			ref = [3]float64{1, 0.4, 0.4}
		case "oklch":
			ref = [3]float64{1, 0.4, 1}
		}
		for i, x := range ch {
			if x.percent {
				x.n = x.n * ref[i] / 100
			}
			if x.none {
				c.None |= 1 << i
			}
			c.C[i] = x.n
		}
		if name != "color" {
			top := 100.0
			if name[0] == 'o' {
				top = 1
			}
			c.C[0] = min(max(c.C[0], 0), top)
			if name[len(name)-2:] == "ch" {
				c.C[1] = max(c.C[1], 0)
				c.C[2] = math.Mod(math.Mod(c.C[2], 360)+360, 360)
			}
		}
	}
	return c, true
}

func hsl(h, s, l float64) [3]float64 {
	f := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		a := s * min(l, 1-l)
		return (l - a*max(-1, min(k-3, 9-k, 1))) * 255
	}
	return [3]float64{f(0), f(8), f(4)}
}

// IsNamedColor reports whether the lowercase name is a named color.
func IsNamedColor(name string) bool {
	_, ok := namedColors[name]
	return ok
}
