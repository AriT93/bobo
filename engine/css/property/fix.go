package property

import (
	"slices"
	"strings"
)

// fixes checks and normalizes a longhand value after its grammar matched.
var fixes = map[string]func(Value) (Value, bool){
	"display":               fixDisplay,
	"font-family":           fixFamily,
	"grid-template-areas":   fixAreas,
	"grid-row-start":        fixLine,
	"grid-row-end":          fixLine,
	"grid-column-start":     fixLine,
	"grid-column-end":       fixLine,
	"grid-template-rows":    fixTracks,
	"grid-template-columns": fixTracks,
}

func fixDisplay(v Value) (Value, bool) {
	outside, inside, item := "", "", false
	for _, it := range v {
		switch it.Str {
		case "block", "inline", "run-in":
			outside = it.Str
		case "flow", "flow-root", "table", "flex", "grid", "ruby":
			inside = it.Str
		case "list-item":
			item = true
		default:
			return v, true
		}
	}
	if inside == "" {
		inside = "flow"
	}
	if outside == "" {
		outside = "block"
		if inside == "ruby" {
			outside = "inline"
		}
	}
	if item {
		var out []string
		if outside != "block" {
			out = append(out, outside)
		}
		if inside != "flow" {
			out = append(out, inside)
		}
		return Kw(strings.Join(append(out, "list-item"), " ")), true
	}
	short := map[string]string{
		"block flow": "block", "inline flow": "inline", "run-in flow": "run-in",
		"block flow-root": "flow-root", "inline flow-root": "inline-block",
		"block table": "table", "inline table": "inline-table", "block flex": "flex",
		"inline flex": "inline-flex", "block grid": "grid", "inline grid": "inline-grid",
		"inline ruby": "ruby",
	}
	s := outside + " " + inside
	if x := short[s]; x != "" {
		s = x
	}
	return Kw(s), true
}

var genericFamilies = []string{"serif", "sans-serif", "cursive", "fantasy", "monospace", "system-ui", "math", "emoji", "fangsong", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded"}

func fixFamily(v Value) (Value, bool) {
	if len(v) == 1 && v[0].Kind == String {
		return v, true
	}
	if len(v) == 1 && slices.Contains(genericFamilies, strings.ToLower(v[0].Str)) {
		return Kw(strings.ToLower(v[0].Str)), true
	}
	words := make([]string, len(v))
	for i := range v {
		words[i] = Value{v[i]}.String()
	}
	return Kw(strings.Join(words, " ")), true
}

func fixLine(v Value) (Value, bool) {
	for _, it := range v {
		if it.Kind == Number && it.Num == 0 {
			return nil, false
		}
	}
	return v, true
}

// fixTracks drops empty line name lists.
func fixTracks(v Value) (Value, bool) {
	out := make(Value, 0, len(v))
	for _, it := range v {
		if it.Kind == Brackets && len(it.Args) == 0 {
			continue
		}
		if it.Kind == Function {
			it.Args, _ = fixTracks(it.Args)
		}
		out = append(out, it)
	}
	return out, true
}

// maxAreaCells bounds the size of a grid template.
const maxAreaCells = 100000

// fixAreas checks that the rows of a template have equal length and that
// every named area is a rectangle.
func fixAreas(v Value) (Value, bool) {
	if v.Keyword() == "none" {
		return v, true
	}
	type box struct{ x0, y0, x1, y1, n int }
	areas := map[string]*box{}
	out := make(Value, len(v))
	width, cells := 0, 0
	for y, row := range v {
		var names []string
		s := row.Str
		for i := 0; i < len(s); {
			c := s[i]
			j := i + 1
			switch {
			case c == ' ' || c == '\t' || c == '\n':
				i++
				continue
			case c == '.':
				for j < len(s) && s[j] == '.' {
					j++
				}
				names = append(names, ".")
			case nameByte(c):
				for j < len(s) && nameByte(s[j]) {
					j++
				}
				names = append(names, s[i:j])
			default:
				return nil, false
			}
			i = j
		}
		if y == 0 {
			width = len(names)
		}
		cells += len(names)
		if len(names) == 0 || len(names) != width || cells > maxAreaCells {
			return nil, false
		}
		for x, n := range names {
			if n == "." {
				continue
			}
			b := areas[n]
			if b == nil {
				b = &box{x, y, x, y, 0}
				areas[n] = b
			}
			b.x0, b.x1, b.y1 = min(b.x0, x), max(b.x1, x), max(b.y1, y)
			b.n++
		}
		out[y] = Item{Kind: String, Str: strings.Join(names, " ")}
	}
	for _, b := range areas {
		if b.n != (b.x1-b.x0+1)*(b.y1-b.y0+1) {
			return nil, false
		}
	}
	return out, true
}

func nameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80
}
