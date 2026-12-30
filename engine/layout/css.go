package layout

import (
	"math"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/style"
)

// limit is the largest length in pixels. Larger values are cut to it, so that
// sums of hostile values stay finite.
const limit = 1e7

// clamp keeps a length finite and in range. NaN becomes zero.
func clamp(x float64) float64 {
	if x != x {
		return 0
	}
	return min(max(x, -limit), limit)
}

// none marks a size that is not given.
const none = -1

type lengthKind uint8

const (
	lAuto lengthKind = iota // auto, none or normal
	lFixed
	lMinContent
	lMaxContent
	lFitContent
	lStretch
	lContent
)

// length is a computed width, height, margin or offset.
type length struct {
	kind lengthKind
	fit  *length // argument to fit-content(<length-percentage>)
	// share is set for a percentage, which may be 0%.
	share   bool
	px, pct float64
	// math is set for min(), max() and the like, which are not linear.
	math *property.Math
}

func lengthOf(v property.Value) length {
	if len(v) == 0 {
		return length{}
	}
	switch it := v[0]; it.Kind {
	case property.Dimension:
		return length{kind: lFixed, px: clamp(it.Num)}
	case property.Number:
		return length{kind: lFixed, px: clamp(it.Num)}
	case property.Percentage:
		return length{kind: lFixed, pct: clamp(it.Num), share: true}
	case property.MathValue:
		return length{kind: lFixed, math: it.Math}
	case property.Keyword:
		switch it.Str {
		case "min-content", "-webkit-min-content":
			return length{kind: lMinContent}
		case "max-content", "-webkit-max-content":
			return length{kind: lMaxContent}
		case "fit-content", "-webkit-fit-content":
			return length{kind: lFitContent}
		case "stretch", "-webkit-fill-available", "-moz-available":
			return length{kind: lStretch}
		case "content":
			return length{kind: lContent}
		}
	case property.Function:
		if it.Str == "fit-content" && len(it.Args) > 0 {
			arg := lengthOf(it.Args)
			return length{kind: lFitContent, fit: &arg}
		}
	}
	return length{}
}

// percent reports whether the length depends on its containing block.
func (l length) percent() bool {
	return l.kind == lFixed && (l.share || l.math != nil && strings.Contains(l.math.String(), "%"))
}

// resolve returns the length against base. A negative base is indefinite, and
// then a percentage does not resolve.
func (l length) resolve(base float64) (float64, bool) {
	if l.kind != lFixed {
		return 0, false
	}
	if l.math != nil {
		bad := false
		m := l.math.Resolve(func(n float64, u string) (float64, string) {
			if u == "%" {
				if base < 0 {
					bad = true
				}
				return n * base / 100, "px"
			}
			return n, u
		})
		if bad || m.Op != 'v' {
			return 0, false
		}
		return clamp(m.Num), true
	}
	if l.share {
		if base < 0 {
			return 0, false
		}
		return clamp(l.px + l.pct*base/100), true
	}
	return l.px, true
}

// or resolves the length, with a default for auto and indefinite percentages.
func (l length) or(base, def float64) float64 {
	if v, ok := l.resolve(base); ok {
		return v
	}
	return def
}

var propertyIDs = map[string]property.ID{}

var propertyNames = []string{
	"display", "position", "float", "clear", "box-sizing", "width", "height", "min-width", "min-height",
	"max-width", "max-height", "margin-top", "margin-right", "margin-bottom", "margin-left", "padding-top",
	"padding-right", "padding-bottom", "padding-left", "border-top-width", "border-right-width",
	"border-bottom-width", "border-left-width", "top", "right", "bottom", "left", "overflow-x", "overflow-y",
	"visibility", "font-family", "font-size", "font-weight", "font-style", "line-height", "white-space-collapse",
	"text-wrap-mode", "word-break", "overflow-wrap", "text-align", "text-align-last", "text-indent",
	"text-transform", "direction", "letter-spacing", "word-spacing", "tab-size", "vertical-align", "z-index",
	"writing-mode", "text-orientation",
	"opacity", "aspect-ratio", "content", "content-visibility", "pointer-events", "list-style-type",
	"list-style-position", "flex-direction", "flex-wrap", "flex-grow", "flex-shrink", "flex-basis", "order",
	"grid-template-columns", "grid-template-rows", "grid-template-areas", "grid-auto-columns", "grid-auto-rows", "grid-auto-flow",
	"grid-column-start", "grid-column-end", "grid-row-start", "grid-row-end", "justify-items", "justify-self",
	"justify-content", "align-items", "align-self", "align-content", "row-gap", "column-gap", "border-collapse",
	"border-spacing", "table-layout", "caption-side", "border-top-style", "border-right-style",
	"border-bottom-style", "border-left-style", "transform", "translate", "rotate", "scale", "transform-origin",
	"perspective", "filter", "contain", "contain-intrinsic-width", "contain-intrinsic-height", "will-change", "quotes", "isolation", "column-count", "column-width",
}

func init() {
	for _, n := range propertyNames {
		if p := property.Lookup(n); p != nil {
			propertyIDs[n] = p.ID
			for int(p.ID) >= len(layoutProperties) {
				layoutProperties = append(layoutProperties, false)
			}
			layoutProperties[p.ID] = true
		}
	}
}

// sides in the order of the CSS shorthands.
const (
	top = iota
	right
	bottom
	left
)

var sideNames = [4]string{"top", "right", "bottom", "left"}

const (
	posStatic uint8 = iota
	posRelative
	posAbsolute
	posFixed
	posSticky
)

const (
	noFloat uint8 = iota
	floatLeft
	floatRight
)

const clearBoth = floatLeft | floatRight

const (
	horizontalTB uint8 = iota
	verticalRL
	verticalLR
	sidewaysRL
	sidewaysLR
)

// inner display types.
const (
	dNone uint8 = iota
	dContents
	dFlow
	dFlowRoot
	dFlex
	dGrid
	dTable
	dRowGroup
	dHeaderGroup
	dFooterGroup
	dRow
	dCell
	dColGroup
	dCol
	dCaption
)

// sty is the part of a computed style that layout reads for every box.
type sty struct {
	c                    *style.Computed // nil for anonymous boxes
	inline, listItem     bool
	display              uint8
	position, float      uint8
	clear                uint8
	borderBox            bool
	width, height        length
	minW, minH           length
	maxW, maxH           length
	margin, padding      [4]length
	border               [4]float64
	offset               [4]length
	overflowX, overflowY string
	hidden, collapse     bool // visibility

	font                    Font
	lineHeight              float64 // none for normal
	preserveSpace           bool
	preserveBreaks, noWrap  bool
	breakSpaces             bool
	breakAll, keepAll       bool
	anywhere                bool
	textAlign, alignLast    string
	indent                  length
	transform               string
	rtl                     bool
	writingMode             uint8
	textOrientation         string
	letterSpacing, wordGap  float64
	tabSize                 float64
	tabPx                   bool
	valign                  string
	valignLen               length
	zAuto                   bool
	z                       int
	opacity                 float64
	ratio                   float64 // width over height, or 0
	ratioAuto               bool
	noPointer               bool
	contentHidden, isolated bool
	sizeContained           bool
	fixes                   bool // see containsFixed
	transformed             bool // it may have a transform
}

func (s *sty) value(name string) property.Value {
	id, ok := propertyIDs[name]
	if !ok {
		return nil
	}
	if s.c == nil {
		return property.ByID(id).Initial()
	}
	return s.c.Value(id)
}

func (s *sty) kw(name string) string { return s.value(name).Keyword() }

// words returns the keywords of a value.
func words(v property.Value) []string {
	var out []string
	for _, it := range v {
		if it.Kind == property.Keyword || it.Kind == property.Ident {
			out = append(out, it.Str)
		}
	}
	return out
}

// lastWord drops modifiers such as safe, unsafe, first and last.
func (s *sty) lastWord(name string) string {
	w := words(s.value(name))
	if len(w) == 0 {
		return ""
	}
	return w[len(w)-1]
}

func (s *sty) number(name string, def float64) float64 {
	v := s.value(name)
	if len(v) == 1 && (v[0].Kind == property.Number || v[0].Kind == property.Percentage) {
		return clamp(v[0].Num)
	}
	return def
}

func (s *sty) length(name string) length { return lengthOf(s.value(name)) }

func parseDisplay(v property.Value) (inline, listItem bool, inner uint8) {
	inner = dFlow
	outerGiven := false
	for _, w := range words(v) {
		switch w {
		case "none":
			return false, false, dNone
		case "contents":
			return false, false, dContents
		case "inline":
			inline, outerGiven = true, true
		case "block", "run-in":
			outerGiven = true
		case "flow-root":
			inner = dFlowRoot
		case "inline-block":
			inline, inner, outerGiven = true, dFlowRoot, true
		case "flex":
			inner = dFlex
		case "-webkit-box":
			inner = dFlowRoot
		case "-webkit-inline-box":
			inline, inner = true, dFlowRoot
		case "inline-flex":
			inline, inner = true, dFlex
		case "grid":
			inner = dGrid
		case "inline-grid":
			inline, inner = true, dGrid
		case "table":
			inner = dTable
		case "inline-table":
			inline, inner = true, dTable
		case "list-item":
			listItem = true
		case "table-row-group":
			inner = dRowGroup
		case "table-header-group":
			inner = dHeaderGroup
		case "table-footer-group":
			inner = dFooterGroup
		case "table-row":
			inner = dRow
		case "table-cell":
			inner = dCell
		case "table-column-group":
			inner = dColGroup
		case "table-column":
			inner = dCol
		case "table-caption":
			inner = dCaption
		case "ruby", "ruby-base", "ruby-text", "ruby-base-container", "ruby-text-container", "math":
			inline = !outerGiven || inline
		}
	}
	return
}

// extract reads the style of an element from its computed values.
func extract(c *style.Computed) *sty {
	s := &sty{c: c}
	s.inline, s.listItem, s.display = parseDisplay(s.value("display"))
	s.position = map[string]uint8{"relative": posRelative, "absolute": posAbsolute, "fixed": posFixed, "sticky": posSticky, "-webkit-sticky": posSticky}[s.kw("position")]
	switch s.kw("float") {
	case "left", "inline-start":
		s.float = floatLeft
	case "right", "inline-end":
		s.float = floatRight
	}
	switch s.kw("clear") {
	case "left", "inline-start":
		s.clear = floatLeft
	case "right", "inline-end":
		s.clear = floatRight
	case "both":
		s.clear = clearBoth
	}
	s.borderBox = s.kw("box-sizing") == "border-box"
	s.width, s.height = s.length("width"), s.length("height")
	s.minW, s.minH = s.length("min-width"), s.length("min-height")
	s.maxW, s.maxH = s.length("max-width"), s.length("max-height")
	for i, n := range sideNames {
		s.margin[i] = s.length("margin-" + n)
		s.padding[i] = s.length("padding-" + n)
		s.offset[i] = s.length(n)
		if x, ok := s.value("border-" + n + "-width").Pixels(); ok {
			s.border[i] = clamp(max(x, 0))
		}
	}
	s.overflowX, s.overflowY = s.kw("overflow-x"), s.kw("overflow-y")
	switch s.kw("visibility") {
	case "hidden":
		s.hidden = true
	case "collapse":
		s.hidden, s.collapse = true, true
	}
	if z := s.value("z-index"); len(z) == 1 && z[0].Kind == property.Number {
		s.z = int(clamp(z[0].Num))
	} else {
		s.zAuto = true
	}
	s.opacity = 1
	if v := s.value("opacity"); len(v) == 1 && (v[0].Kind == property.Number || v[0].Kind == property.Percentage) {
		s.opacity = v[0].Num
		if v[0].Kind == property.Percentage {
			s.opacity /= 100
		}
	}
	var nums []float64
	for _, it := range s.value("aspect-ratio") {
		switch {
		case it.Kind == property.Number:
			nums = append(nums, it.Num)
		case it.Str == "auto":
			s.ratioAuto = true
		}
	}
	if len(nums) == 1 {
		nums = append(nums, 1)
	}
	if len(nums) == 2 && nums[0] > 0 && nums[1] > 0 {
		s.ratio = clamp(nums[0] / nums[1])
	}
	s.noPointer = s.kw("pointer-events") == "none"
	s.contentHidden = s.kw("content-visibility") == "hidden"
	s.isolated = s.kw("isolation") == "isolate"
	s.sizeContained = slices.ContainsFunc(words(s.value("contain")), func(w string) bool { return w == "size" || w == "strict" })
	s.fixes = s.findFixes()
	for _, n := range []string{"transform", "translate", "rotate", "scale"} {
		s.transformed = s.transformed || s.kw(n) != "none"
	}
	s.inherited()
	s.valign = "baseline"
	if v := s.value("vertical-align"); v.Keyword() != "" {
		s.valign = v.Keyword()
	} else if len(v) > 0 {
		s.valign, s.valignLen = "length", lengthOf(v)
	}
	return s
}

// inherited reads the inherited properties, which anonymous boxes and text
// share with their parent.
func (s *sty) inherited() {
	size := 16.0
	if s.c != nil {
		size = s.c.FontSize()
	}
	s.font = Font{Family: s.value("font-family").String(), Size: min(max(clamp(size), 0), 10000), Weight: int(s.number("font-weight", 400))}
	if k := s.value("font-style"); len(k) > 0 && k[0].Str != "normal" {
		s.font.Italic = true
	}
	s.lineHeight = none
	if v := s.value("line-height"); len(v) == 1 {
		switch v[0].Kind {
		case property.Number:
			s.lineHeight = clamp(max(v[0].Num*s.font.Size, 0))
		case property.Dimension:
			s.lineHeight = clamp(max(v[0].Num, 0))
		case property.MathValue:
			if n := v[0].Math; n.Op == 'v' && n.Unit == "" {
				s.lineHeight = clamp(max(n.Num*s.font.Size, 0))
			}
		}
	}
	switch s.kw("white-space-collapse") {
	case "preserve":
		s.preserveSpace, s.preserveBreaks = true, true
	case "break-spaces":
		s.preserveSpace, s.preserveBreaks, s.breakSpaces = true, true, true
	case "preserve-breaks":
		s.preserveBreaks = true
	case "preserve-spaces":
		s.preserveSpace = true
	}
	s.noWrap = s.kw("text-wrap-mode") == "nowrap"
	switch s.kw("word-break") {
	case "break-all":
		s.breakAll = true
	case "keep-all":
		s.keepAll = true
	case "break-word":
		s.anywhere = true
	}
	switch s.kw("overflow-wrap") {
	case "anywhere", "break-word":
		s.anywhere = true
	}
	s.textAlign = s.lastWord("text-align")
	s.alignLast = s.kw("text-align-last")
	if v := s.value("text-indent"); len(v) > 0 {
		s.indent = lengthOf(v[:1])
	}
	s.transform = strings.Join(words(s.value("text-transform")), " ")
	s.rtl = s.kw("direction") == "rtl"
	s.textOrientation = s.kw("text-orientation")
	switch s.kw("writing-mode") {
	case "vertical-rl":
		s.writingMode = verticalRL
	case "vertical-lr":
		s.writingMode = verticalLR
	case "sideways-rl":
		s.writingMode = sidewaysRL
	case "sideways-lr":
		s.writingMode = sidewaysLR
	}
	s.letterSpacing = s.length("letter-spacing").or(s.font.Size, 0)
	s.wordGap = s.length("word-spacing").or(s.font.Size, 0)
	s.tabSize = 8
	if v := s.value("tab-size"); len(v) == 1 {
		s.tabSize, s.tabPx = clamp(max(v[0].Num, 0)), v[0].Kind == property.Dimension
	}
}

// anonymous returns the style of an anonymous box inside one with style p.
func anonymous(p *sty, display uint8, inline bool) *sty {
	zero := [4]length{{kind: lFixed}, {kind: lFixed}, {kind: lFixed}, {kind: lFixed}}
	return &sty{inline: inline, display: display, margin: zero, lineHeight: p.lineHeight, font: p.font,
		preserveSpace: p.preserveSpace, preserveBreaks: p.preserveBreaks, noWrap: p.noWrap,
		breakSpaces: p.breakSpaces, breakAll: p.breakAll, keepAll: p.keepAll, anywhere: p.anywhere,
		textAlign: p.textAlign, alignLast: p.alignLast, indent: p.indent, transform: p.transform, rtl: p.rtl, writingMode: p.writingMode,
		textOrientation: p.textOrientation,
		letterSpacing:   p.letterSpacing, wordGap: p.wordGap, tabSize: p.tabSize, tabPx: p.tabPx,
		hidden: p.hidden, noPointer: p.noPointer, valign: "baseline", zAuto: true, opacity: 1,
		overflowX: "visible", overflowY: "visible"}
}

// positioned reports whether the box leaves the flow.
func (s *sty) outOfFlow() bool { return s.position == posAbsolute || s.position == posFixed }

// scrolls reports whether the box clips and scrolls its content.
func (s *sty) scrolls() bool {
	return s.overflowX != "visible" && s.overflowX != "clip" || s.overflowY != "visible" && s.overflowY != "clip"
}

func (s *sty) clips() bool { return s.overflowX != "visible" || s.overflowY != "visible" }

// containsFixed reports whether the box is the containing block of fixed and
// absolute descendants whatever its position is (CSS Transforms 1 §3).
func (s *sty) containsFixed() bool { return s.fixes }

func (s *sty) findFixes() bool {
	for _, n := range []string{"transform", "translate", "rotate", "scale", "perspective", "filter"} {
		if v := s.value(n); len(v) > 0 && v.Keyword() != "none" {
			return true
		}
	}
	return slices.ContainsFunc(words(s.value("contain")), func(x string) bool { return x == "layout" || x == "paint" || x == "strict" || x == "content" })
}

func round(x float64) float64 { return math.Round(x*64) / 64 }
