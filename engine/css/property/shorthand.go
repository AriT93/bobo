package property

import (
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// set collects the longhand values of a shorthand, in longhand order.
type set map[string]Value

func (p *Property) declared(s set) []Declared {
	out := make([]Declared, len(p.Longhands))
	for i, id := range p.Longhands {
		l := longhands[id]
		v, ok := s[l.Name]
		if !ok {
			v = l.Initial()
		}
		out[i] = Declared{id, v}
	}
	return out
}

func captures(v Value, s set, rest *Value) {
	for _, it := range v {
		if it.Kind == capture {
			s[it.Str] = flat(it.Args)
		} else if rest != nil {
			*rest = append(*rest, it)
		}
	}
}

// refs builds the grammar "<'a'> || <'b'>".
func refs(names []string) string {
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = "<'" + n + "'>"
	}
	return strings.Join(parts, " || ")
}

func (p *Property) names() []string {
	out := make([]string, len(p.Longhands))
	for i, id := range p.Longhands {
		out[i] = longhands[id].Name
	}
	return out
}

func match(grammar string, v []syntax.Value, o Options) (Value, bool) {
	return matchGrammar(compile(grammar), v, o.Quirks)
}

// values splits v into its parts, without white space.
func parts(v []syntax.Value) []syntax.Value {
	var out []syntax.Value
	for _, x := range v {
		if x.Type != syntax.Whitespace {
			out = append(out, x)
		}
	}
	return out
}

func (p *Property) expand(v []syntax.Value, o Options) ([]Declared, bool) {
	s := set{}
	names := p.names()
	switch p.kind {
	case "all":
		return nil, false
	case "box", "pair":
		// Split into one to four or two values of the first longhand.
		l := longhands[p.Longhands[0]]
		g := "<'" + l.Name + "'>{1," + map[string]string{"box": "4", "pair": "2"}[p.kind] + "}"
		m, ok := matchGrammar(compile(g), v, o.Quirks && l.quirk != 0)
		if !ok || len(m) == 0 {
			return nil, false
		}
		var vals []Value
		for _, it := range m {
			vals = append(vals, flat(it.Args))
		}
		for i, id := range p.Longhands {
			j := i
			for j >= len(vals) {
				j = max(j-2, 0)
			}
			// Each longhand checks its own value: the grammars may differ.
			x, ok := longhands[id].parseLonghand(syntax.ParseValues(vals[j].String()), o)
			if !ok {
				return nil, false
			}
			s[names[i]] = x
		}
		return p.declared(s), true
	case "any":
		m, ok := match(refs(names), v, o)
		if !ok {
			return nil, false
		}
		captures(m, s, nil)
		return p.declared(s), true
	case "same":
		n := names[:3]
		m, ok := match(refs(n), v, o)
		if !ok {
			return nil, false
		}
		captures(m, s, nil)
		for i := 3; i < len(names); i++ {
			if x, ok := s[n[i%3]]; ok {
				s[names[i]] = x
			}
		}
		out := p.declared(s)
		if p.Name == "border" {
			// border also resets border-image.
			for _, id := range byName["border-image"].Longhands {
				out = append(out, Declared{id, longhands[id].Initial()})
			}
		}
		return out, true
	}
	ok := p.expandCustom(v, o, s)
	if !ok {
		return nil, false
	}
	return p.declared(s), true
}

func (p *Property) expandCustom(v []syntax.Value, o Options, s set) bool {
	switch p.Name {
	case "font-synthesis":
		m, ok := match("none | weight || style || small-caps || position", v, o)
		if !ok {
			return false
		}
		for _, n := range []string{"weight", "style", "small-caps", "position"} {
			val := Kw("none")
			for _, it := range m {
				if it.Str == n {
					val = Kw("auto")
				}
			}
			s["font-synthesis-"+n] = val
		}
		return true
	case "white-space":
		if m, ok := match("normal | pre | pre-wrap | pre-line", v, o); ok {
			c := map[string][2]string{"normal": {"collapse", "wrap"}, "pre": {"preserve", "nowrap"},
				"pre-wrap": {"preserve", "wrap"}, "pre-line": {"preserve-breaks", "wrap"}}[m.Keyword()]
			s["white-space-collapse"], s["text-wrap-mode"] = Kw(c[0]), Kw(c[1])
			return true
		}
		m, ok := match("<'white-space-collapse'> || <'text-wrap-mode'> || <'white-space-trim'>", v, o)
		captures(m, s, nil)
		return ok
	case "list-style":
		// none may mean the image, the type or both.
		nones := 0
		var rest []syntax.Value
		for _, x := range parts(v) {
			if x.Is("none") {
				nones++
				continue
			}
			rest = append(rest, x, syntax.Value{Token: syntax.Token{Type: syntax.Whitespace, Raw: " "}})
		}
		if nones > 2 {
			return false
		}
		if len(rest) > 0 {
			m, ok := match(refs(p.names()), rest, o)
			if !ok {
				return false
			}
			captures(m, s, nil)
		}
		for _, n := range []string{"list-style-image", "list-style-type"} {
			if nones > 0 && s[n] == nil {
				s[n] = Kw("none")
				if n == "list-style-type" {
					nones = 0
				}
			}
		}
		// Every none must have found a longhand.
		return nones == 0 || s["list-style-type"].Keyword() == "none" || s["list-style-image"].Keyword() == "none" && rest != nil && len(parts(v)) > 0
	case "flex":
		if m, ok := match("none", v, o); ok && len(m) == 1 {
			s["flex-grow"], s["flex-shrink"], s["flex-basis"] = num(0), num(0), Kw("auto")
			return true
		}
		m, ok := match("[ <'flex-grow'> <'flex-shrink'>? ] || <'flex-basis'>", v, o)
		if !ok {
			return false
		}
		captures(m, s, nil)
		if s["flex-grow"] == nil {
			s["flex-grow"] = num(1)
		}
		if s["flex-basis"] == nil {
			s["flex-basis"] = Value{{Kind: Percentage}}
		}
		return true
	case "border-radius":
		m, ok := match("<length-percentage [0,]>{1,4} [ / <length-percentage [0,]>{1,4} ]?", v, o)
		if !ok {
			return false
		}
		var h, ver Value
		cur := &h
		for _, it := range m {
			if it.Kind == Slash {
				cur = &ver
				continue
			}
			*cur = append(*cur, it)
		}
		if ver == nil {
			ver = h
		}
		four := func(x Value, i int) Item {
			for i >= len(x) {
				i = max(i-2, 0)
			}
			return x[i]
		}
		for i, n := range p.names() {
			a, b := four(h, i), four(ver, i)
			if (Value{a}).Equal(Value{b}) {
				s[n] = Value{a}
			} else {
				s[n] = Value{a, b}
			}
		}
		return true
	case "border-image":
		m, ok := match("<'border-image-source'> || [ <'border-image-slice'> [ / <'border-image-width'> | / <'border-image-width'>? / <'border-image-outset'> ]? ] || <'border-image-repeat'>", v, o)
		captures(m, s, nil)
		return ok
	case "background-position":
		var x, y []Value
		for _, layer := range syntax.Split(v) {
			m, ok := match("<bg-position>", layer, o)
			if !ok {
				return false
			}
			a, b := positionAxes(m)
			x, y = append(x, a), append(y, b)
		}
		if x == nil {
			return false
		}
		s["background-position-x"], s["background-position-y"] = join(x), join(y)
		return true
	case "background":
		return p.expandLayers(v, o, s, true)
	case "transition", "animation":
		return p.expandLayers(v, o, s, false)
	case "font":
		return expandFont(v, o, s)
	case "font-variant":
		if m, ok := match("normal | none", v, o); ok {
			if m.Keyword() == "none" {
				s["font-variant-ligatures"] = Kw("none")
			}
			return true
		}
		// Each keyword belongs to exactly one longhand.
		for _, x := range parts(v) {
			found := false
			for _, id := range p.Longhands {
				l := longhands[id]
				val, ok := l.parseLonghand([]syntax.Value{x}, o)
				if ok && val.Keyword() != "normal" && val.Keyword() != "none" {
					s[l.Name] = append(s[l.Name], val...)
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		for n, val := range s {
			x, ok := byName[n].parseLonghand(syntax.ParseValues(val.String()), o)
			if !ok {
				return false
			}
			s[n] = x
		}
		return len(s) > 0
	case "container":
		m, ok := match("<'container-name'> [ / <'container-type'> ]?", v, o)
		captures(m, s, nil)
		return ok
	case "grid-row", "grid-column", "grid-area":
		names := p.names()
		g := "<grid-line> [ / <grid-line> ]?"
		if p.Name == "grid-area" {
			g = "<grid-line> [ / <grid-line> ]{0,3}"
		}
		if _, ok := match(g, v, o); !ok {
			return false
		}
		var lines []Value
		start := 0
		for i := 0; i <= len(v); i++ {
			if i == len(v) || v[i].IsDelim("/") {
				x, ok := byName[names[0]].parseLonghand(v[start:i], o)
				if !ok {
					return false
				}
				lines = append(lines, x)
				start = i + 1
			}
		}
		// A missing line copies a custom name from its opposite.
		for i, n := range names {
			switch {
			case i < len(lines):
				s[n] = lines[i]
			default:
				from := s[names[max(i-len(names)/2, 0)]]
				if len(from) == 1 && from[0].Kind == Ident {
					s[n] = from
				}
			}
		}
		return true
	case "grid-template", "grid":
		return p.expandGrid(v, o, s)
	}
	return false
}

func num(n float64) Value { return Value{{Kind: Number, Num: n}} }

func (p *Property) expandGrid(v []syntax.Value, o Options, s set) bool {
	if m, ok := match("none", v, o); ok && len(m) == 1 {
		return true
	}
	if m, ok := match("<'grid-template-rows'> / <'grid-template-columns'>", v, o); ok {
		captures(m, s, nil)
		return true
	}
	// Named areas with their row sizes.
	if m, ok := match("[ <line-names>? <string> <track-size>? <line-names>? ]+ [ / <track-list> ]?", v, o); ok {
		var areas, rows, cols Value
		slash, sized := false, true
		for _, it := range m {
			switch {
			case slash:
				cols = append(cols, it)
			case it.Kind == Slash:
				slash = true
			case it.Kind == String:
				if !sized {
					rows = append(rows, Item{Kind: Keyword, Str: "auto"})
				}
				areas, sized = append(areas, it), false
			case it.Kind == Brackets:
				if n := len(rows); n > 0 && rows[n-1].Kind == Brackets && sized {
					rows[n-1].Args = append(slices.Clone(rows[n-1].Args), it.Args...)
				} else {
					if !sized {
						rows = append(rows, Item{Kind: Keyword, Str: "auto"})
						sized = true
					}
					rows = append(rows, it)
				}
			default:
				rows, sized = append(rows, it), true
			}
		}
		if !sized {
			rows = append(rows, Item{Kind: Keyword, Str: "auto"})
		}
		x, ok := fixAreas(areas)
		if !ok {
			return false
		}
		s["grid-template-areas"] = x
		s["grid-template-rows"], _ = fixTracks(rows)
		if cols != nil {
			s["grid-template-columns"], _ = fixTracks(cols)
		}
		return true
	}
	if p.Name != "grid" {
		return false
	}
	for _, g := range []string{
		"<'grid-template-rows'> / [ auto-flow && dense? ] <'grid-auto-columns'>?",
		"[ auto-flow && dense? ] <'grid-auto-rows'>? / <'grid-template-columns'>",
	} {
		m, ok := match(g, v, o)
		if !ok {
			continue
		}
		var rest Value
		captures(m, s, &rest)
		flow := "row"
		if g[1] == '\'' {
			flow = "column"
		}
		for _, it := range rest {
			if it.Str == "dense" {
				flow += " dense"
				if flow == "row dense" {
					flow = "dense"
				}
			}
		}
		x, ok := byName["grid-auto-flow"].parseLonghand(syntax.ParseValues(flow), o)
		s["grid-auto-flow"] = x
		return ok
	}
	return false
}

// positionAxes splits a normalized position into its two axes.
func positionAxes(v Value) (x, y Value) {
	switch len(v) {
	case 2:
		return v[:1], v[1:]
	case 3, 4:
		n := 1
		if v[1].Kind != Keyword {
			n = 2
		}
		return v[:n], v[n:]
	}
	return v, v
}

const bgLayer = "<'background-image'> || <bg-position> [ / <'background-size'> ]? || <'background-repeat'> || <'background-attachment'> || <'background-origin'> || <'background-clip'>"

func (p *Property) expandLayers(v []syntax.Value, o Options, s set, background bool) bool {
	layers := syntax.Split(v)
	if layers == nil {
		return false
	}
	lists := map[string][]Value{}
	for i, layer := range layers {
		var g string
		switch {
		case background && i == len(layers)-1:
			g = bgLayer + " || <'background-color'>"
		case background:
			g = bgLayer
		case p.Name == "transition":
			g = "<'transition-property'> || <'transition-duration'> || <'transition-timing-function'> || <'transition-delay'> || <'transition-behavior'>"
		default:
			g = refs(p.names())
		}
		m, ok := match(g, layer, o)
		if !ok {
			return false
		}
		got := set{}
		var rest Value
		captures(m, got, &rest)
		if background {
			// What is left is the position and perhaps the slash.
			var pos Value
			for _, it := range rest {
				if it.Kind != Slash {
					pos = append(pos, it)
				}
			}
			if pos != nil {
				got["background-position-x"], got["background-position-y"] = positionAxes(pos)
			}
			// One box sets origin and clip.
			if got["background-origin"] != nil && got["background-clip"] == nil {
				got["background-clip"] = got["background-origin"]
			}
			if c := got["background-color"]; c != nil {
				s["background-color"] = c
			}
		}
		for _, n := range p.names() {
			if n == "background-color" {
				continue
			}
			x := got[n]
			if x == nil {
				x = byName[n].Initial()
			}
			lists[n] = append(lists[n], x)
		}
		if p.Name == "transition" && len(layers) > 1 && got["transition-property"].Keyword() == "none" {
			return false
		}
	}
	for n, l := range lists {
		s[n] = join(l)
	}
	return true
}

var systemFonts = []string{"caption", "icon", "menu", "message-box", "small-caption", "status-bar"}

func expandFont(v []syntax.Value, o Options, s set) bool {
	if m, ok := match(strings.Join(systemFonts, " | "), v, o); ok && len(m) == 1 {
		s["font-family"] = Kw(m.Keyword())
		s["font-size"] = Px(13)
		return true
	}
	// The family list is what follows the size and line height.
	g := "[ <'font-style'> || small-caps || <'font-weight'> || [ normal | ultra-condensed | extra-condensed | condensed | semi-condensed | semi-expanded | expanded | extra-expanded | ultra-expanded ] ]? <'font-size'> [ / <'line-height'> ]? <'font-family'>"
	comma := len(v)
	for i := range v {
		if v[i].Type == syntax.Comma {
			comma = i
			break
		}
	}
	m, ok := match(g, v[:comma], o)
	if !ok {
		return false
	}
	var rest Value
	captures(m, s, &rest)
	for _, it := range rest {
		switch it.Str {
		case "small-caps":
			s["font-variant-caps"] = Kw(it.Str)
		case "normal", "":
		default:
			s["font-stretch"] = Kw(it.Str)
		}
	}
	families := []Value{s["font-family"]}
	if comma < len(v) {
		more, ok := byName["font-family"].parseLonghand(v[comma+1:], o)
		if !ok {
			return false
		}
		families = append(families, more)
	}
	s["font-family"] = join(families)
	return true
}

// Serialize writes the value of a shorthand from the values of its longhands.
// It returns "" when the shorthand cannot express them.
func (p *Property) Serialize(get func(ID) Value) string {
	if !p.IsShorthand() {
		return get(p.ID).String()
	}
	s := set{}
	names := p.names()
	vals := make([]Value, len(p.Longhands))
	wide, allSame := 0, true
	for i, id := range p.Longhands {
		v := get(id)
		if len(v) == 0 {
			return ""
		}
		vals[i], s[names[i]] = v, v
		if IsWide(v.Keyword()) {
			wide++
		}
		allSame = allSame && v.Equal(vals[0])
	}
	if wide > 0 {
		if wide == len(vals) && allSame {
			return vals[0].String()
		}
		return ""
	}
	str := func(i int) string { return vals[i].String() }
	// omit writes the values that differ from the initial ones.
	omit := func(idx []int) string {
		var out []string
		for _, i := range idx {
			if !vals[i].Equal(longhands[p.Longhands[i]].Initial()) {
				out = append(out, str(i))
			}
		}
		if out == nil {
			i := idx[0]
			if strings.HasSuffix(names[i], "-width") && len(idx) > 1 {
				i = idx[0]
			}
			return str(i)
		}
		return strings.Join(out, " ")
	}
	all := make([]int, len(vals))
	for i := range all {
		all[i] = i
	}
	switch p.kind {
	case "all":
		if allSame && IsWide(vals[0].Keyword()) {
			return str(0)
		}
		return ""
	case "pair":
		if str(0) == str(1) {
			return str(0)
		}
		return str(0) + " " + str(1)
	case "box":
		out := []string{str(0), str(1), str(2), str(3)}
		for len(out) > 1 && out[len(out)-1] == out[max(len(out)-3, 0)] {
			out = out[:len(out)-1]
		}
		return strings.Join(out, " ")
	case "any":
		return omit(all)
	case "same":
		for i := 3; i < len(vals); i++ {
			if str(i) != str(i%3) {
				return ""
			}
		}
		return omit(all[:3])
	}
	switch p.Name {
	case "font-synthesis":
		var out []string
		for i, n := range []string{"weight", "style", "small-caps", "position"} {
			if str(i) == "auto" {
				out = append(out, n)
			}
		}
		if out == nil {
			return "none"
		}
		return strings.Join(out, " ")
	case "white-space":
		if str(2) == "none" {
			switch str(0) + " " + str(1) {
			case "collapse wrap":
				return "normal"
			case "preserve nowrap":
				return "pre"
			case "preserve wrap":
				return "pre-wrap"
			case "preserve-breaks wrap":
				return "pre-line"
			}
		}
		return omit(all)
	case "list-style":
		if str(1) == "none" && str(2) == "none" {
			if str(0) == "outside" {
				return "none"
			}
			return str(0) + " none"
		}
		return omit(all)
	case "flex":
		return str(0) + " " + str(1) + " " + str(2)
	case "border-radius":
		var h, v []string
		for _, x := range vals {
			h = append(h, x[:1].String())
			v = append(v, x[len(x)-1:].String())
		}
		short := func(l []string) string {
			for len(l) > 1 && l[len(l)-1] == l[max(len(l)-3, 0)] {
				l = l[:len(l)-1]
			}
			return strings.Join(l, " ")
		}
		a, b := short(h), short(v)
		if a == b {
			return a
		}
		return a + " / " + b
	case "border-image":
		out := omit([]int{0})
		if str(0) == "none" {
			out = ""
		}
		slice, width, outset := str(1), str(2), str(3)
		if slice != "100%" || width != "1" || outset != "0" {
			if out != "" {
				out += " "
			}
			out += slice
			if outset != "0" {
				if width != "1" {
					out += " / " + width + " / " + outset
				} else {
					out += " / / " + outset
				}
			} else if width != "1" {
				out += " / " + width
			}
		}
		if str(4) != "stretch" {
			out = strings.TrimSpace(out + " " + str(4))
		}
		if out == "" {
			return "none"
		}
		return out
	case "background-position":
		x, y := vals[0].Split(), vals[1].Split()
		if len(x) != len(y) {
			return ""
		}
		var out []string
		for i := range x {
			out = append(out, x[i].String()+" "+y[i].String())
		}
		return strings.Join(out, ", ")
	case "background", "transition", "animation":
		return p.serializeLayers(vals, names)
	case "font":
		return serializeFont(s)
	case "font-variant":
		if str(0) == "none" {
			for _, v := range vals[1:] {
				if v.Keyword() != "normal" {
					return ""
				}
			}
			return "none"
		}
		var out []string
		for i := range vals {
			if str(i) != "normal" {
				if str(i) == "none" {
					return ""
				}
				out = append(out, str(i))
			}
		}
		if out == nil {
			return "normal"
		}
		return strings.Join(out, " ")
	case "container":
		if str(1) == "normal" {
			return str(0)
		}
		return str(0) + " / " + str(1)
	case "grid-row", "grid-column", "grid-area":
		// Drop lines that the shorthand would fill in by itself.
		n := len(vals)
		for n > 1 {
			from := vals[max(n-1-len(vals)/2, 0)]
			implied := str(n-1) == "auto"
			if len(from) == 1 && from[0].Kind == Ident {
				implied = vals[n-1].Equal(from)
			}
			if !implied {
				break
			}
			n--
		}
		var out []string
		for i := range n {
			out = append(out, str(i))
		}
		return strings.Join(out, " / ")
	case "grid-template", "grid":
		return serializeGrid(vals)
	}
	return ""
}

// serializeGrid writes grid-template or grid from rows, columns, areas and,
// for grid, the auto flow and track sizes.
func serializeGrid(vals []Value) string {
	rows, cols, areas := vals[0], vals[1], vals[2]
	flow, autoRows, autoCols := "row", "auto", "auto"
	if len(vals) > 3 {
		flow, autoRows, autoCols = vals[3].String(), vals[4].String(), vals[5].String()
	}
	template := areas.Keyword() != "none" || rows.Keyword() != "none" || cols.Keyword() != "none"
	if flow != "row" || autoRows != "auto" || autoCols != "auto" {
		if areas.Keyword() != "none" {
			return ""
		}
		dense := ""
		if strings.Contains(flow, "dense") {
			dense = " dense"
		}
		auto := func(size string) string {
			if size != "auto" {
				return "auto-flow" + dense + " " + size
			}
			return "auto-flow" + dense
		}
		switch {
		case strings.HasPrefix(flow, "column"):
			if cols.Keyword() == "none" && autoRows == "auto" {
				return rows.String() + " / " + auto(autoCols)
			}
		case cols.Keyword() == "none" && rows.Keyword() != "none":
		case rows.Keyword() == "none" && autoCols == "auto":
			return auto(autoRows) + " / " + cols.String()
		}
		return ""
	}
	if !template {
		return "none"
	}
	if areas.Keyword() == "none" {
		return rows.String() + " / " + cols.String()
	}
	// Areas are written row by row with the sizes and line names.
	var out []string
	row := 0
	for _, it := range rows {
		switch {
		case it.Kind == Brackets:
			out = append(out, Value{it}.String())
		case it.Kind == Function && it.Str == "repeat" || it.Kind == Keyword && it.Str == "none":
			return ""
		default:
			if row >= len(areas) {
				return ""
			}
			out = append(out, Value{areas[row]}.String())
			if it.Kind != Keyword || it.Str != "auto" {
				out = append(out, Value{it}.String())
			}
			row++
		}
	}
	if row != len(areas) {
		return ""
	}
	s := strings.Join(out, " ")
	if cols.Keyword() != "none" {
		s += " / " + cols.String()
	}
	return s
}

func (p *Property) serializeLayers(vals []Value, names []string) string {
	lists := map[string][]Value{}
	n := 0
	for i, name := range names {
		if name == "background-color" {
			continue
		}
		l := vals[i].Split()
		if n == 0 {
			n = len(l)
		} else if len(l) != n {
			return ""
		}
		lists[name] = l
	}
	var out []string
	for i := range n {
		var layer []string
		add := func(name string) {
			if v := lists[name][i]; !v.Equal(byName[name].Initial()) {
				layer = append(layer, v.String())
			}
		}
		if p.Name == "background" {
			add("background-image")
			x, y := lists["background-position-x"][i], lists["background-position-y"][i]
			size := lists["background-size"][i]
			hasSize := size.String() != "auto"
			if hasSize || x.String() != "0%" || y.String() != "0%" {
				pos := x.String() + " " + y.String()
				if hasSize {
					pos += " / " + size.String()
				}
				layer = append(layer, pos)
			}
			add("background-repeat")
			add("background-attachment")
			o, c := lists["background-origin"][i].String(), lists["background-clip"][i].String()
			if o != "padding-box" || c != "border-box" {
				if o == c {
					layer = append(layer, o)
				} else {
					layer = append(layer, o, c)
				}
			}
			if i == n-1 {
				if c := vals[slices.Index(names, "background-color")]; c.String() != "transparent" {
					layer = append(layer, c.String())
				}
			}
			if layer == nil {
				layer = []string{"none"}
			}
		} else {
			time := 0
			for _, name := range names {
				switch name {
				case "transition-duration", "animation-duration":
					// The duration comes before the delay, so a delay needs it.
					delay := strings.Replace(name, "duration", "delay", 1)
					if !lists[name][i].Equal(byName[name].Initial()) || !lists[delay][i].Equal(byName[delay].Initial()) {
						layer = append(layer, lists[name][i].String())
						time++
					}
				case "transition-delay", "animation-delay":
					add(name)
				default:
					add(name)
				}
			}
			if layer == nil {
				first := "animation-name"
				if p.Name == "transition" {
					first = "transition-property"
				}
				layer = []string{lists[first][i].String()}
			}
		}
		out = append(out, strings.Join(layer, " "))
	}
	return strings.Join(out, ", ")
}

func serializeFont(s set) string {
	get := func(n string) string { return s[n].String() }
	family := get("font-family")
	if slices.Contains(systemFonts, family) {
		return family
	}
	// The other longhands must be at their initial values.
	for _, id := range byName["font"].Longhands[7:] {
		l := longhands[id]
		if !s[l.Name].Equal(l.Initial()) {
			return ""
		}
	}
	var out []string
	for _, n := range []string{"font-style", "font-variant-caps", "font-weight", "font-stretch"} {
		v := get(n)
		if v == "normal" || n == "font-weight" && v == "400" {
			continue
		}
		if n == "font-variant-caps" && v != "small-caps" || n == "font-stretch" && strings.HasSuffix(v, "%") {
			return ""
		}
		out = append(out, v)
	}
	size := get("font-size")
	if lh := get("line-height"); lh != "normal" {
		size += " / " + lh
	}
	return strings.Join(append(out, size, family), " ")
}
