package style

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
)

var (
	//go:embed ua.css
	uaCSS string
	//go:embed quirks.css
	quirksCSS string

	uaSheet = sync.OnceValue(func() *sheet.Sheet { return sheet.Parse(uaCSS, sheet.Options{}) })
	// The quirks sheet is parsed in no-quirks mode: it needs no quirks.
	quirksSheet = sync.OnceValue(func() *sheet.Sheet { return sheet.Parse(quirksCSS, sheet.Options{}) })
)

func userAgentSheets(quirks bool) []*sheet.Sheet {
	if quirks {
		return []*sheet.Sheet{uaSheet(), quirksSheet()}
	}
	return []*sheet.Sheet{uaSheet()}
}

// attached returns the declarations that the element carries itself: its
// presentational hints and its style attribute.
func (e *Engine) attached(el selector.Element) (a attached) {
	if !e.opts.NoUserAgent && el.Namespace() == selector.HTMLNamespace {
		a.hints = hints(el, e.opts.Quirks)
	}
	a.style, _ = el.Attr("", "style")
	if a != (attached{}) {
		a.depth = treeDepth(el.ShadowHost())
	}
	return a
}

type attached struct {
	hints, style string
	depth        int
}

func (a attached) blocks(o sheet.Options) (out []*block) {
	// Hints count as author rules of no specificity, before all sheets.
	if decls := sheet.ParseStyleAttribute(a.hints, o); len(decls) > 0 {
		out = append(out, &block{decls: decls, origin: Author, depth: a.depth, layer: -1})
	}
	if decls := sheet.ParseStyleAttribute(a.style, o); len(decls) > 0 {
		out = append(out, &block{decls: decls, origin: Author, depth: a.depth, inline: true})
	}
	return out
}

// dimension reads an HTML dimension value and returns it as CSS.
func dimension(s string, nonzero bool) string {
	s = strings.TrimLeft(s, " \t\r\n\f")
	i := 0
	for i < len(s) && i < 9 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return ""
	}
	if i < len(s) && s[i] == '.' {
		j := i + 1
		for j < len(s) && j < i+7 && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i+1 {
			i = j
		}
	}
	n := s[:i]
	if nonzero && strings.Trim(n, "0.") == "" {
		return ""
	}
	if i < len(s) && s[i] == '%' {
		return n + "%"
	}
	return n + "px"
}

// legacyColor applies the rules for parsing a legacy color value.
func legacyColor(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "transparent" || len(s) > 128 {
		return ""
	}
	if property.IsNamedColor(s) {
		return s
	}
	hex := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' }
	if len(s) == 4 && s[0] == '#' && hex(s[1]) && hex(s[2]) && hex(s[3]) {
		return s
	}
	b := []byte(strings.TrimPrefix(s, "#"))
	for i := range b {
		if !hex(b[i]) {
			b[i] = '0'
		}
	}
	for len(b) == 0 || len(b)%3 != 0 {
		b = append(b, '0')
	}
	n := len(b) / 3
	parts := [3][]byte{b[:n], b[n : 2*n], b[2*n:]}
	for n > 8 {
		for i := range parts {
			parts[i] = parts[i][1:]
		}
		n--
	}
	for n > 2 && parts[0][0] == '0' && parts[1][0] == '0' && parts[2][0] == '0' {
		for i := range parts {
			parts[i] = parts[i][1:]
		}
		n--
	}
	out := "#"
	for _, p := range parts {
		if len(p) == 1 {
			out += "0" + string(p)
		} else {
			out += string(p[:2])
		}
	}
	return out
}

// quoted makes a CSS string from an attribute value.
func quoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\a `, "\r", `\d `, "\f", `\c `).Replace(s) + `"`
}

var listTypes = map[string]string{"1": "decimal", "a": "lower-alpha", "A": "upper-alpha", "i": "lower-roman", "I": "upper-roman"}

var fontSizeNames = [...]string{"x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large"}

// hints translates presentational attributes to declarations.
func hints(el selector.Element, quirks bool) string {
	name := el.LocalName()
	var b strings.Builder
	add := func(prop, value string) {
		if value != "" {
			b.WriteString(prop + ":" + value + ";")
		}
	}
	attr := func(a string) (string, bool) { return el.Attr("", a) }
	lower := func(a string) string { v, _ := attr(a); return strings.ToLower(v) }
	is := func(names string) bool {
		return strings.Contains(" "+names+" ", " "+name+" ")
	}
	dim := func(a string, nonzero bool, props ...string) {
		if v, ok := attr(a); ok {
			for _, p := range props {
				add(p, dimension(v, nonzero))
			}
		}
	}
	color := func(a string, props ...string) {
		if v, ok := attr(a); ok {
			for _, p := range props {
				add(p, legacyColor(v))
			}
		}
	}

	if is("img input video embed object iframe marquee table td th") && (name != "input" || lower("type") == "image") {
		dim("width", name == "table" || name == "td" || name == "th", "width")
		if name != "table" {
			dim("height", name == "td" || name == "th", "height")
		} else {
			dim("height", false, "height")
		}
	}
	image := name == "input" && lower("type") == "image"
	if name == "img" || name == "video" || image {
		w, h := dimension(lower("width"), false), dimension(lower("height"), false)
		if strings.HasSuffix(w, "px") && strings.HasSuffix(h, "px") {
			add("aspect-ratio", "auto "+strings.TrimSuffix(w, "px")+" / "+strings.TrimSuffix(h, "px"))
		}
	}
	if name == "canvas" {
		// The canvas attributes only give the ratio.
		w, h := dimension(lower("width"), false), dimension(lower("height"), false)
		if strings.HasSuffix(w, "px") && strings.HasSuffix(h, "px") {
			add("aspect-ratio", "auto "+strings.TrimSuffix(w, "px")+" / "+strings.TrimSuffix(h, "px"))
		}
	}
	if is("img object embed marquee") || image {
		dim("hspace", false, "margin-left", "margin-right")
		dim("vspace", false, "margin-top", "margin-bottom")
	}
	if name == "img" || name == "object" || image {
		if v := dimension(lower("border"), true); v != "" {
			add("border-width", v)
			add("border-style", "solid")
		}
	}
	switch align := lower("align"); {
	case align == "":
	case is("p h1 h2 h3 h4 h5 h6"):
		switch align {
		case "left", "right", "center", "justify":
			add("text-align", align)
		}
	case is("div thead tbody tfoot tr td th"):
		switch align {
		case "absmiddle":
			if name != "div" {
				add("text-align", "center")
			}
		case "center", "middle":
			add("text-align", "-webkit-center")
		case "left", "right":
			add("text-align", "-webkit-"+align)
		case "justify":
			add("text-align", "justify")
		}
	case name == "caption" && align == "bottom":
		add("caption-side", "bottom")
	case is("img object embed iframe") || image:
		switch align {
		case "left", "right":
			add("float", align)
		case "top", "middle", "bottom", "baseline":
			add("vertical-align", align)
		case "texttop":
			add("vertical-align", "text-top")
		case "absmiddle", "abscenter":
			add("vertical-align", "middle")
		case "absbottom":
			add("vertical-align", "bottom")
		}
	case name == "table" || name == "hr":
		switch align {
		case "center":
			add("margin-left", "auto")
			add("margin-right", "auto")
		case "left":
			if name == "table" {
				add("float", "left")
			} else {
				add("margin-left", "0")
				add("margin-right", "auto")
			}
		case "right":
			if name == "table" {
				add("float", "right")
			} else {
				add("margin-left", "auto")
				add("margin-right", "0")
			}
		}
	}
	if name == "center" {
		add("text-align", "-webkit-center")
	}
	if is("thead tbody tfoot tr td th col colgroup") {
		switch v := lower("valign"); v {
		case "top", "middle", "bottom", "baseline":
			add("vertical-align", v)
		}
		// Cells took their dimensions above, ignoring zero.
		if is("thead tbody tfoot tr") {
			dim("height", false, "height")
		}
		if is("col colgroup") {
			dim("width", false, "width")
		}
	}
	if is("colgroup thead tbody tfoot tr") {
		b.WriteString(groupRules(el))
	}
	if is("body table thead tbody tfoot tr td th marquee") {
		color("bgcolor", "background-color")
		if v, _ := attr("background"); v != "" && name != "marquee" {
			add("background-image", "url("+quoted(v)+")")
		}
	}
	switch name {
	case "body":
		color("text", "color")
		// marginheight and friends, in the order the standard gives.
		// rightmargin and bottommargin are not in the standard, but
		// browsers read them.
		for _, m := range [][]string{{"margin-top", "marginheight", "topmargin"}, {"margin-right", "marginwidth", "rightmargin", "leftmargin"},
			{"margin-bottom", "marginheight", "bottommargin", "topmargin"}, {"margin-left", "marginwidth", "leftmargin"}} {
			for _, a := range m[1:] {
				if v, ok := attr(a); ok {
					add(m[0], dimension(v, false))
					break
				}
			}
		}
	case "font":
		color("color", "color")
		if v, _ := attr("face"); v != "" && !strings.ContainsAny(v, ";{}()") {
			add("font-family", v)
		}
		if v, ok := attr("size"); ok {
			v = strings.TrimLeft(v, " \t\r\n\f")
			sign := byte(0)
			if v != "" && (v[0] == '+' || v[0] == '-') {
				sign, v = v[0], v[1:]
			}
			n, digits := 0, 0
			for ; digits < len(v) && v[digits] >= '0' && v[digits] <= '9'; digits++ {
				n = min(n*10+int(v[digits]-'0'), 100)
			}
			if digits > 0 {
				switch sign {
				case '+':
					n += 3
				case '-':
					n = 3 - n
				}
				add("font-size", fontSizeNames[min(max(n, 1), 7)-1])
			}
		}
	case "hr":
		color("color", "color")
		dim("width", false, "width")
		_, solid := attr("color")
		if _, ok := attr("noshade"); ok {
			solid = true
		}
		if solid {
			add("border-style", "solid")
		}
		v, _ := attr("size")
		if n, ok := integer(v); ok && n >= 0 {
			switch {
			case solid:
				add("border-width", strconv.FormatFloat(float64(n)/2, 'f', -1, 64)+"px")
			case n == 1:
				add("border-bottom-width", "0")
			case n > 1:
				add("height", strconv.Itoa(n-2)+"px")
			}
		}
	case "table":
		rules := ruled[lower("rules")] != ""
		frame := frames[lower("frame")]
		if rules {
			add("border-style", "hidden")
			add("border-collapse", "collapse")
		}
		if rules || frame != "" {
			add("border-color", "black")
		}
		color("bordercolor", "border-color")
		dim("cellspacing", false, "border-spacing")
		dim("hspace", false, "margin-left", "margin-right")
		dim("vspace", false, "margin-top", "margin-bottom")
		if v, ok := attr("border"); ok {
			w := dimension(v, false)
			if w == "" {
				w = "1px"
			}
			add("border-width", w)
			if w != "0px" {
				add("border-style", "outset")
			}
		}
		add("border-style", frame)
	case "td", "th":
		if _, ok := attr("nowrap"); ok {
			add("white-space", "nowrap")
			// In quirks mode a fixed width lets the text wrap again.
			if v, _ := attr("width"); quirks && strings.HasSuffix(dimension(v, true), "px") {
				add("white-space", "normal")
			}
		}
		// The table's border and padding reach its cells.
		if t := table(el); t != nil {
			if v, ok := t.Attr("", "border"); ok && dimension(v, false) != "0px" {
				add("border-width", "1px")
				add("border-style", "inset")
			}
			if v, ok := t.Attr("", "cellpadding"); ok {
				add("padding", dimension(v, false))
			}
		}
		// rules= wins over the border drawn for border=.
		b.WriteString(cellRules(el))
	case "textarea":
		if n := dimension(lower("cols"), true); strings.HasSuffix(n, "px") {
			add("width", strings.TrimSuffix(n, "px")+"ch")
		}
		if n := dimension(lower("rows"), true); strings.HasSuffix(n, "px") {
			add("height", strings.TrimSuffix(n, "px")+"lh")
		}
		if lower("wrap") == "off" {
			add("white-space", "pre")
		}
	case "pre":
		if _, ok := attr("wrap"); ok {
			add("white-space", "pre-wrap")
		}
	case "br":
		switch lower("clear") {
		case "left":
			add("clear", "left")
		case "right":
			add("clear", "right")
		case "all", "both":
			add("clear", "both")
		}
	case "ol", "ul", "li":
		t, _ := attr("type")
		if v := listTypes[t]; v != "" && name != "ul" {
			add("list-style-type", v)
		} else if v := strings.ToLower(t); name != "ol" && (v == "none" || v == "disc" || v == "circle" || v == "square") {
			add("list-style-type", v)
		}
	}
	if name == "iframe" {
		// A value that is not a number counts as zero.
		if v, ok := attr("frameborder"); ok {
			if n, ok := integer(v); !ok || n == 0 {
				add("border-width", "0")
			}
		}
	}
	return b.String()
}

// integer applies the rules for parsing integers. Large values are capped.
func integer(s string) (int, bool) {
	s = strings.TrimLeft(s, " \t\r\n\f")
	sign := 1
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	n, i := 0, 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = min(n*10+int(s[i]-'0'), 1_000_000)
	}
	return sign * n, i > 0
}

// ruled maps a rules= value to the style of the cell borders.
var ruled = map[string]string{"none": "none", "groups": "none", "rows": "none", "cols": "none solid", "all": "solid"}

// frames maps a frame= value to the style of the table border.
var frames = map[string]string{
	"void": "hidden", "above": "outset hidden hidden hidden", "below": "hidden hidden outset hidden",
	"hsides": "outset hidden outset hidden", "lhs": "hidden hidden hidden outset", "rhs": "hidden outset hidden hidden",
	"vsides": "hidden outset", "box": "outset", "border": "outset",
}

// rulesOf returns the rules= value of the table of el, in lower case.
func rulesOf(el selector.Element) string {
	if t := table(el); t != nil {
		v, _ := t.Attr("", "rules")
		return strings.ToLower(v)
	}
	return ""
}

// cellRules gives the borders that rules= puts on a cell.
func cellRules(el selector.Element) string {
	style := ruled[rulesOf(el)]
	if style == "" {
		return ""
	}
	return "border-width:1px;border-style:" + style + ";border-color:black;"
}

// groupRules gives the borders that rules= puts between groups and rows.
func groupRules(el selector.Element) string {
	switch name, rules := el.LocalName(), rulesOf(el); {
	case rules == "groups" && name == "colgroup":
		return "border-inline-width:1px;border-inline-style:solid;"
	case rules == "groups" && name != "tr", rules == "rows" && name == "tr":
		return "border-block-width:1px;border-block-style:solid;"
	}
	return ""
}

// table returns the table of a cell, row or group.
func table(el selector.Element) selector.Element {
	for i := 0; i < 3; i++ {
		if el = el.ParentElement(); el == nil {
			return nil
		}
		if el.LocalName() == "table" {
			return el
		}
	}
	return nil
}
