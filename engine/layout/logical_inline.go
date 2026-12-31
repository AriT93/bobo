package layout

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func uprightRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo)
}

func (l *layouter) verticalAdvance(text string, s *sty) float64 {
	m := l.v.opts.Measurer
	advance := 0.0
	if s.writingMode == sidewaysLR || s.writingMode == sidewaysRL || s.textOrientation == "sideways" {
		advance = m.Advance(text, s.font)
	} else if s.textOrientation == "upright" {
		advance = float64(utf8.RuneCountInString(text)) * s.font.Size
	} else {
		var run strings.Builder
		flush := func() {
			advance += m.Advance(run.String(), s.font)
			run.Reset()
		}
		for _, r := range text {
			if uprightRune(r) {
				flush()
				advance += s.font.Size
			} else {
				run.WriteRune(r)
			}
		}
		flush()
	}
	return clamp(advance + s.letterSpacing*float64(utf8.RuneCountInString(text)) + s.wordGap*float64(strings.Count(text, " ")+strings.Count(text, "\u00a0")))
}

func (l *layouter) measureVerticalText(it *item) {
	it.w = l.verticalAdvance(it.text, it.b.s)
	it.space = 0
	if !it.b.s.breakSpaces {
		if t := it.text[len(strings.TrimRight(it.text, " ")):]; t != "" {
			it.space = l.verticalAdvance(t, it.b.s)
		}
	}
}

// verticalInlineFinish maps the line builder's inline/block coordinates back
// to the physical rectangles used by queries, hit testing, and placement.
func (l *layouter) verticalInlineFinish(b *box) {
	blockStart, _ := b.s.blockSides()
	inlineStart, _ := b.s.inlineSides()
	physical := func(r Rect) Rect {
		x, y := r.Y, r.X
		if blockStart == right {
			x = b.w - r.Y - r.H
		}
		if inlineStart == bottom {
			y = b.h - r.X - r.W
		}
		return Rect{x, y, r.H, r.W}
	}
	items := l.items(b).items
	for i := range items {
		items[i].b.verticalSeen = false
	}
	for i := range items {
		c := items[i].b
		if c.verticalSeen {
			continue
		}
		c.verticalSeen = true
		switch items[i].kind {
		case iText, iTab, iBreak, iOpen, iClose:
			for j := range c.frags {
				c.frags[j] = physical(c.frags[j])
			}
			for j := range c.textRuns {
				r := &c.textRuns[j]
				r.baseline -= r.rect.Y // distance from the logical block start
				r.rect = physical(r.rect)
				r.vertical = true
				// Lines have their upper side on the right, except in
				// sideways-lr.
				r.right = b.s.writingMode != sidewaysLR
			}
		case iAtomic, iFloat:
			r := physical(Rect{c.x, c.y, c.h, c.w})
			c.x, c.y = r.X, r.Y
		case iOut:
			r := physical(Rect{c.staticX, c.staticY, 0, 0})
			c.staticX, c.staticY = r.X, r.Y
		}
	}
	if b.hasBase {
		if blockStart == right {
			b.firstBase, b.lastBase = b.w-b.firstBase, b.w-b.lastBase
		}
	}
	l.inlineBounds(b, items)
}
