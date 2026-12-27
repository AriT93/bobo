package layout

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/bidi"
)

type itemKind uint8

const (
	iText itemKind = iota
	iTab
	iOpen // the start of an inline box
	iClose
	iAtomic
	iBreak // a forced line break
	iFloat
	iOut // where a box out of flow would have been
)

// item is one piece of an inline formatting context, in logical order.
type item struct {
	b    *box
	text string
	// w is the width, and space the part of it that is white space at the
	// end, which hangs or goes away at the end of a line.
	w, space float64
	kind     itemKind
	// after is set where a line may break after the item.
	after bool
	level uint8 // bidi embedding level
}

type inlineContent struct {
	items []item
	bidi  bool
}

// flatten lists the inline content of a block container.
func flatten(b *box, out []item) []item {
	for _, k := range b.kids {
		switch {
		case k.kind != kText && k.s.outOfFlow():
			out = append(out, item{b: k, kind: iOut})
		case k.kind != kText && k.s.float != noFloat:
			out = append(out, item{b: k, kind: iFloat})
		case k.kind == kText:
			out = append(out, item{b: k, kind: iText, text: k.text})
		case k.kind == kBreak:
			out = append(out, item{b: k, kind: iBreak})
		case k.kind == kInline:
			out = append(out, item{b: k, kind: iOpen})
			out = flatten(k, out)
			out = append(out, item{b: k, kind: iClose})
		default:
			out = append(out, item{b: k, kind: iAtomic})
		}
	}
	return out
}

// collapse applies white space processing and text-transform to the text of
// the items (CSS Text 3 §4.1.1 and §2). Preserved line breaks become break
// items and tabs become tab items.
func collapse(in []item) []item {
	out := make([]item, 0, len(in))
	space := true // the last thing was a collapsible space or a line start
	word := false // the last character was part of a word
	var sb strings.Builder
	// trim removes the collapsible space before a forced break.
	trim := func() {
		for i := len(out) - 1; i >= 0; i-- {
			switch it := &out[i]; it.kind {
			case iText:
				if it.text == "" {
					continue
				}
				if !it.b.s.preserveSpace {
					it.text = strings.TrimSuffix(it.text, " ")
				}
				return
			case iAtomic, iTab, iBreak:
				return
			}
		}
	}
	for _, it := range in {
		if it.kind != iText {
			switch it.kind {
			case iAtomic:
				space, word = false, false
			case iBreak:
				trim()
				space, word = true, false
			}
			out = append(out, it)
			continue
		}
		s := it.b.s
		sb.Reset()
		flush := func() {
			if sb.Len() > 0 {
				x := it
				x.text = transform(sb.String(), s.transform, word)
				r, _ := utf8.DecodeLastRuneInString(x.text)
				word = unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\''
				out = append(out, x)
				sb.Reset()
			}
		}
		for _, r := range it.text {
			if r == '\r' && s.preserveBreaks {
				r = '\n'
			}
			switch {
			case r == '\n' && s.preserveBreaks:
				flush()
				trim()
				x := it
				x.kind, x.text = iBreak, ""
				out = append(out, x)
				space, word = true, false
			case r == '\t' && s.preserveSpace:
				flush()
				x := it
				x.kind, x.text = iTab, "\t"
				out = append(out, x)
				space, word = false, false
			case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f':
				if s.preserveSpace {
					sb.WriteByte(' ')
					space = false
				} else if !space {
					sb.WriteByte(' ')
					space = true
				}
			case r == '\u200b':
				sb.WriteRune(r)
			default:
				sb.WriteRune(r)
				space = false
			}
		}
		n := len(out)
		flush()
		if len(out) == n && it.text != "" && sb.Len() == 0 {
			// Keep an empty item: the box still has a place.
			x := it
			x.text = ""
			out = append(out, x)
		}
	}
	return out
}

var upper, lower = cases.Upper(language.Und), cases.Lower(language.Und)

func transform(s, how string, inWord bool) string {
	switch {
	case how == "" || how == "none":
	case strings.Contains(how, "uppercase"):
		return upper.String(s)
	case strings.Contains(how, "lowercase"):
		return lower.String(s)
	case strings.Contains(how, "capitalize"):
		var b strings.Builder
		for _, r := range s {
			part := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\''
			if part && !inWord {
				r = unicode.ToTitle(r)
			}
			inWord = part
			b.WriteRune(r)
		}
		return b.String()
	}
	return s
}

// opportunities cuts the text items where a line may break (UAX 14, with
// word-break from CSS Text 3 §5).
func (l *layouter) opportunities(block *box, in []item) []item {
	var runes []rune
	for i := range in {
		switch it := &in[i]; it.kind {
		case iText:
			runes = append(runes, []rune(it.text)...)
		case iTab:
			runes = append(runes, '\t')
		case iAtomic:
			runes = append(runes, '\ufffc')
		case iBreak:
			runes = append(runes, '\n')
		}
	}
	if len(runes) == 0 {
		return in
	}
	l.step(len(runes) / 16)
	breaks := make([]bool, len(runes)+1)
	var seg segmenter.Segmenter
	seg.Init(runes)
	for lines := seg.LineIterator(); lines.Next(); {
		line := lines.Line()
		breaks[line.Offset+len(line.Text)] = true
	}
	out := make([]item, 0, len(in))
	at := 0
	// stop suppresses the opportunity after the previous item when what
	// precedes may not wrap.
	for _, it := range in {
		switch it.kind {
		case iText:
			if it.text == "" {
				out = append(out, it)
				continue
			}
			s := it.b.s
			start := 0
			var prev rune
			for i, r := range it.text {
				if i > start {
					br := breaks[at]
					if s.breakAll && !unicode.IsSpace(r) && !unicode.IsPunct(r) {
						br = true
					}
					if s.keepAll && br && unicode.IsLetter(prev) && unicode.IsLetter(r) {
						br = false
					}
					if br && !s.noWrap {
						x := it
						x.text, x.after = it.text[start:i], true
						out = append(out, x)
						start = i
					}
				}
				prev = r
				at++
			}
			x := it
			x.text, x.after = it.text[start:], breaks[at] && !s.noWrap
			out = append(out, x)
		case iTab, iAtomic, iBreak:
			at++
			it.after = breaks[at]
			if it.kind == iAtomic {
				it.after = !block.s.noWrap
				// A line may also break before an atomic box.
				for i := len(out) - 1; i >= 0; i-- {
					if k := out[i].kind; k == iText || k == iAtomic || k == iTab {
						out[i].after = out[i].after || !out[i].b.s.noWrap && (k != iText || !strings.HasSuffix(out[i].text, "\u00a0"))
						break
					}
				}
			} else if it.kind == iTab {
				it.after = !it.b.s.noWrap
			}
			out = append(out, it)
		default:
			out = append(out, it)
		}
	}
	return out
}

func strongRTL(r rune) bool {
	if r < 0x590 {
		return false
	}
	p, _ := bidi.LookupRune(r)
	c := p.Class()
	return c == bidi.R || c == bidi.AL
}

// levels gives each item a bidi level and cuts text where the level changes.
// It resolves implicit levels only: strong types, numbers and neutrals (UAX 9
// rules W, N and I). Explicit embeddings and isolates are not applied.
func levels(in []item, rtl bool) ([]item, bool) {
	any := rtl
	for i := range in {
		if !any && in[i].kind == iText && strings.IndexFunc(in[i].text, strongRTL) >= 0 {
			any = true
		}
	}
	if !any {
		return in, false
	}
	const (
		neutral = iota
		ltr
		rtlc
		number
	)
	var classes []uint8
	for i := range in {
		switch in[i].kind {
		case iText:
			for _, r := range in[i].text {
				p, _ := bidi.LookupRune(r)
				c := uint8(neutral)
				switch p.Class() {
				case bidi.L:
					c = ltr
				case bidi.R, bidi.AL:
					c = rtlc
				case bidi.EN, bidi.AN:
					c = number
				}
				classes = append(classes, c)
			}
		case iAtomic, iTab, iBreak:
			classes = append(classes, neutral)
		}
	}
	base := uint8(ltr)
	baseLevel := uint8(0)
	if rtl {
		base, baseLevel = rtlc, 1
	}
	lv := make([]uint8, len(classes))
	before := base
	for i := 0; i < len(classes); {
		c := classes[i]
		if c == neutral {
			j := i
			for j < len(classes) && classes[j] == neutral {
				j++
			}
			after := base
			if j < len(classes) {
				after = classes[j]
				if after == number {
					after = before
				}
			}
			level := baseLevel
			if before == after && before != base {
				level = baseLevel + 1
			}
			for ; i < j; i++ {
				lv[i] = level
			}
			continue
		}
		switch c {
		case ltr:
			before = ltr
			lv[i] = baseLevel + baseLevel&1
		case rtlc:
			before = rtlc
			lv[i] = 1
		case number:
			// A number goes left to right inside right-to-left text.
			if before == rtlc {
				lv[i] = 2
			} else {
				lv[i] = baseLevel + baseLevel&1
			}
		}
		i++
	}
	out := make([]item, 0, len(in))
	at := 0
	for _, it := range in {
		switch it.kind {
		case iText:
			start := 0
			for i := range it.text {
				if i > start && lv[at] != lv[at-1] {
					x := it
					x.text, x.after, x.level = it.text[start:i], false, lv[at-1]
					out = append(out, x)
					start = i
				}
				at++
			}
			x := it
			x.text = it.text[start:]
			if x.text != "" {
				x.level = lv[at-1]
			} else {
				x.level = baseLevel
			}
			out = append(out, x)
			continue
		case iAtomic, iTab, iBreak:
			it.level = lv[at]
			at++
		default:
			it.level = baseLevel
		}
		out = append(out, it)
	}
	// The edges of inline boxes take the level of what they enclose.
	for i := len(out) - 2; i >= 0; i-- {
		if out[i].kind == iOpen {
			out[i].level = out[i+1].level
		}
	}
	for i := 1; i < len(out); i++ {
		if out[i].kind == iClose {
			out[i].level = out[i-1].level
		}
	}
	return out, true
}

// content returns the items of a block container, measured and cut at break
// opportunities.
func (l *layouter) items(b *box) *inlineContent {
	if b.items != nil {
		return b.items
	}
	in := flatten(b, nil)
	l.step(len(in))
	in = collapse(in)
	in = l.opportunities(b, in)
	in, rtl := levels(in, b.s.rtl)
	l.step(len(in))
	for i := range in {
		if it := &in[i]; it.kind == iText {
			l.measureText(it)
		}
	}
	b.items = &inlineContent{in, rtl}
	return b.items
}

func (l *layouter) measureText(it *item) {
	s := it.b.s
	text := it.text
	m := l.v.opts.Measurer
	spacing := func(t string) float64 {
		if s.letterSpacing == 0 && s.wordGap == 0 {
			return 0
		}
		return s.letterSpacing*float64(utf8.RuneCountInString(t)) + s.wordGap*float64(strings.Count(t, " ")+strings.Count(t, "\u00a0"))
	}
	it.w = clamp(m.Advance(text, s.font) + spacing(text))
	it.space = 0
	if !s.breakSpaces {
		if t := text[len(strings.TrimRight(text, " ")):]; t != "" {
			it.space = clamp(m.Advance(t, s.font) + spacing(t))
		}
	}
}
