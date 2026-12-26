package sheet

import (
	"math"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// Environment is what media queries test. The zero value is not useful; start
// from DefaultEnvironment.
type Environment struct {
	// Type is "screen" or "print".
	Type string
	// Width and Height are the viewport in CSS pixels.
	Width, Height float64
	// Resolution is in dots per CSS pixel.
	Resolution float64
	// Grid is set for a device that shows a character grid.
	Grid                bool
	Dark, ReducedMotion bool
	// Hover and Pointer describe the main pointing device. Pointer is
	// "none", "coarse" or "fine".
	Hover   bool
	Pointer string
	// Scripting is "none", "initial-only" or "enabled".
	Scripting string
}

// DefaultEnvironment is a light screen with a mouse and no scripting.
func DefaultEnvironment() Environment {
	return Environment{Type: "screen", Width: 1024, Height: 768, Resolution: 1, Hover: true, Pointer: "fine", Scripting: "none"}
}

// Query is one media query.
type Query struct {
	not  bool
	typ  string // "" when the query is only a condition
	cond *condition
	// bad queries never match and serialize as "not all".
	bad  bool
	text string
}

// MediaList is a comma separated list of media queries. An empty list always
// matches.
type MediaList []Query

// Matches reports whether any query of l holds.
func (l MediaList) Matches(env *Environment) bool {
	for _, q := range l {
		if q.matches(env) {
			return true
		}
	}
	return len(l) == 0
}

func (q *Query) matches(env *Environment) bool {
	if q.bad {
		return false
	}
	r := yes
	if q.typ != "" {
		r = truth(q.typ == "all" || q.typ == env.Type)
	}
	if q.cond != nil {
		r = min(r, q.cond.eval(env))
	}
	if q.not {
		r = -r
	}
	return r == yes
}

// String returns the list as written, with "not all" for invalid queries.
func (l MediaList) String() string {
	parts := make([]string, len(l))
	for i, q := range l {
		parts[i] = q.text
	}
	return strings.Join(parts, ", ")
}

// maxQueries bounds one media list.
const maxQueries = 256

// ParseMediaText reads a media list, such as a media attribute.
func ParseMediaText(s string) MediaList { return ParseMedia(syntax.ParseValues(s)) }

// ParseMedia reads a media list.
func ParseMedia(v []syntax.Value) MediaList {
	var out MediaList
	for _, part := range syntax.Split(v) {
		if len(out) == maxQueries {
			break
		}
		out = append(out, parseQuery(part))
	}
	return out
}

func parseQuery(v []syntax.Value) Query {
	bad := Query{bad: true, text: "not all"}
	q := Query{text: strings.ToLower(syntax.Serialize(v))}
	if c, ok := parseCondition(v, true, 0, mediaLeaf); ok {
		q.cond = c
		return q
	}
	words := func() {
		for len(v) > 0 && v[0].Type == syntax.Whitespace {
			v = v[1:]
		}
	}
	words()
	if len(v) > 0 && (v[0].Is("not") || v[0].Is("only")) {
		q.not = v[0].Is("not")
		v = v[1:]
		words()
	}
	if len(v) == 0 || v[0].Type != syntax.Ident {
		return bad
	}
	q.typ = syntax.Lower(v[0].Text)
	switch q.typ {
	case "not", "only", "and", "or", "layer":
		return bad
	}
	v = v[1:]
	words()
	if len(v) == 0 {
		return q
	}
	if !v[0].Is("and") {
		return bad
	}
	c, ok := parseCondition(v[1:], false, 0, mediaLeaf)
	if !ok {
		return bad
	}
	q.cond = c
	return q
}

func mediaLeaf(x syntax.Value, depth int) *condition {
	if x.Type != syntax.OpenParen {
		return &condition{op: '?'}
	}
	if c, ok := parseCondition(x.Args, true, depth, mediaLeaf); ok {
		return c
	}
	if f := parseFeature(x.Args); f != nil {
		return &condition{op: 't', test: f}
	}
	return &condition{op: '?'}
}

// feature is a test of one media feature.
type feature struct {
	name string
	// Each bound is compared as "feature op value". A boolean test has none.
	bounds []bound
}

type bound struct {
	op    string // "=", "<", "<=", ">" or ">="
	num   float64
	ident string
}

type featureKind uint8

const (
	kindLength featureKind = iota + 1
	kindRatio
	kindResolution
	kindInteger
	kindKeyword
)

var features = map[string]featureKind{
	"width": kindLength, "height": kindLength, "device-width": kindLength, "device-height": kindLength,
	"aspect-ratio": kindRatio, "device-aspect-ratio": kindRatio,
	"resolution": kindResolution, "-webkit-device-pixel-ratio": kindInteger,
	"color": kindInteger, "color-index": kindInteger, "monochrome": kindInteger, "grid": kindInteger,
	"horizontal-viewport-segments": kindInteger, "vertical-viewport-segments": kindInteger,
	"orientation": kindKeyword, "hover": kindKeyword, "any-hover": kindKeyword, "pointer": kindKeyword,
	"any-pointer": kindKeyword, "prefers-color-scheme": kindKeyword, "prefers-reduced-motion": kindKeyword,
	"prefers-reduced-transparency": kindKeyword, "prefers-reduced-data": kindKeyword,
	"prefers-contrast": kindKeyword, "forced-colors": kindKeyword, "inverted-colors": kindKeyword,
	"scripting": kindKeyword, "display-mode": kindKeyword, "update": kindKeyword,
	"overflow-block": kindKeyword, "overflow-inline": kindKeyword, "color-gamut": kindKeyword,
	"dynamic-range": kindKeyword, "video-dynamic-range": kindKeyword, "scan": kindKeyword,
}

func parseFeature(v []syntax.Value) *feature {
	// Split the parts at the comparison operators and the colon.
	var parts [][]syntax.Value
	var ops []string
	var cur []syntax.Value
	for i := 0; i < len(v); i++ {
		x := &v[i]
		var op string
		switch {
		case x.Type == syntax.Colon:
			op = ":"
		case x.IsDelim("<") || x.IsDelim(">"):
			op = x.Text
			if i+1 < len(v) && v[i+1].IsDelim("=") {
				op += "="
				i++
			}
		case x.IsDelim("="):
			op = "="
		default:
			if x.Type != syntax.Whitespace {
				cur = append(cur, *x)
			}
			continue
		}
		parts, ops, cur = append(parts, cur), append(ops, op), nil
	}
	parts = append(parts, cur)
	name := func(p []syntax.Value) string {
		if len(p) == 1 && p[0].Type == syntax.Ident {
			return syntax.Lower(p[0].Text)
		}
		return ""
	}
	value := func(f *feature, op string, p []syntax.Value) bool {
		b := bound{op: op}
		switch features[f.name] {
		case kindKeyword:
			b.ident = name(p)
			if b.ident == "" || op != "=" {
				return false
			}
		case kindRatio:
			switch {
			case len(p) == 1 && p[0].Type == syntax.Number && p[0].Num >= 0:
				b.num = p[0].Num
			case len(p) == 3 && p[0].Type == syntax.Number && p[1].IsDelim("/") && p[2].Type == syntax.Number:
				b.num = p[0].Num / p[2].Num
			default:
				return false
			}
		case kindInteger:
			if len(p) != 1 || p[0].Type != syntax.Number {
				return false
			}
			b.num = p[0].Num
		case kindResolution:
			n, ok := mediaNumber("<resolution>", p)
			if !ok {
				return false
			}
			b.num = n
		case kindLength:
			n, ok := mediaNumber("<length>", p)
			if !ok {
				return false
			}
			b.num = n
		default:
			return false
		}
		f.bounds = append(f.bounds, b)
		return true
	}
	flip := map[string]string{"<": ">", "<=": ">=", ">": "<", ">=": "<=", "=": "="}
	switch len(ops) {
	case 0:
		n := name(parts[0])
		if features[n] == 0 {
			return nil
		}
		return &feature{name: n}
	case 1:
		if ops[0] == ":" {
			n, op := name(parts[0]), "="
			switch {
			case strings.HasPrefix(n, "min-"):
				n, op = n[4:], ">="
			case strings.HasPrefix(n, "max-"):
				n, op = n[4:], "<="
			case strings.HasPrefix(n, "-webkit-min-"):
				n, op = "-webkit-"+n[12:], ">="
			case strings.HasPrefix(n, "-webkit-max-"):
				n, op = "-webkit-"+n[12:], "<="
			}
			f := &feature{name: n}
			if !value(f, op, parts[1]) {
				return nil
			}
			return f
		}
		if n := name(parts[0]); features[n] != 0 && features[n] != kindKeyword {
			f := &feature{name: n}
			if value(f, ops[0], parts[1]) {
				return f
			}
			return nil
		}
		f := &feature{name: name(parts[1])}
		if features[f.name] != kindKeyword && value(f, flip[ops[0]], parts[0]) {
			return f
		}
	case 2:
		f := &feature{name: name(parts[1])}
		same := ops[0] != ":" && ops[1] != ":" && ops[0] != "=" && ops[1] != "=" && ops[0][0] == ops[1][0]
		if same && features[f.name] != kindKeyword && value(f, flip[ops[0]], parts[0]) && value(f, ops[1], parts[2]) {
			return f
		}
	}
	return nil
}

// mediaNumber reads a length in pixels or a resolution in dppx. Font
// relative lengths use the initial font size.
func mediaNumber(grammar string, v []syntax.Value) (float64, bool) {
	s, ok := property.ParseSyntax(grammar)
	if !ok {
		return 0, false
	}
	x, ok := s.Match(v)
	if !ok || len(x) != 1 {
		return 0, false
	}
	n := x[0].Num
	unit := x[0].Str
	if x[0].Kind == property.MathValue {
		if x[0].Math.Op != 'v' {
			return 0, false
		}
		n, unit = x[0].Math.Num, x[0].Math.Unit
	}
	n, unit = property.Absolute(n, unit, &property.DefaultLengths)
	if unit != "px" && unit != "dppx" || math.IsNaN(n) {
		return 0, false
	}
	return n, true
}

func (f *feature) eval(env *Environment) tri {
	var actual float64
	var word string
	switch f.name {
	case "width", "device-width", "horizontal-viewport-segments":
		actual = env.Width
		if f.name == "horizontal-viewport-segments" {
			actual = 1
		}
	case "height", "device-height":
		actual = env.Height
	case "vertical-viewport-segments":
		actual = 1
	case "aspect-ratio", "device-aspect-ratio":
		actual = env.Width / env.Height
	case "resolution", "-webkit-device-pixel-ratio":
		actual = env.Resolution
	case "color":
		actual = 8
	case "color-index", "monochrome":
	case "grid":
		if env.Grid {
			actual = 1
		}
	case "orientation":
		word = "landscape"
		if env.Height >= env.Width {
			word = "portrait"
		}
	case "hover", "any-hover":
		word = pick(env.Hover, "hover", "none")
	case "pointer", "any-pointer":
		word = env.Pointer
	case "prefers-color-scheme":
		word = pick(env.Dark, "dark", "light")
	case "prefers-reduced-motion":
		word = pick(env.ReducedMotion, "reduce", "no-preference")
	case "prefers-reduced-transparency", "prefers-reduced-data", "prefers-contrast":
		word = "no-preference"
	case "forced-colors", "inverted-colors":
		word = "none"
	case "scripting":
		word = env.Scripting
	case "display-mode":
		word = "browser"
	case "update":
		word = pick(env.Type == "print", "none", "fast")
	case "overflow-block":
		word = pick(env.Type == "print", "paged", "scroll")
	case "overflow-inline":
		word = "scroll"
	case "color-gamut":
		word = "srgb"
	case "dynamic-range", "video-dynamic-range":
		word = "standard"
	case "scan":
		word = "progressive"
	}
	if f.bounds == nil {
		if features[f.name] == kindKeyword {
			return truth(word != "none" && word != "no-preference")
		}
		return truth(actual != 0)
	}
	for _, b := range f.bounds {
		ok := false
		switch {
		case b.ident != "":
			ok = b.ident == word
		case b.op == "=":
			ok = math.Abs(actual-b.num) < 1e-6
		case b.op == "<":
			ok = actual < b.num
		case b.op == "<=":
			ok = actual <= b.num
		case b.op == ">":
			ok = actual > b.num
		case b.op == ">=":
			ok = actual >= b.num
		}
		if !ok {
			return no
		}
	}
	return yes
}

func pick(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}
