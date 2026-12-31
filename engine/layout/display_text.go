package layout

import (
	"math"
	"strings"

	"github.com/go-text/typesetting/font/opentype"
)

// textItems shapes the already placed pieces, so ordinary layout and queries
// do not perform any outline work.
func (p *painter) textItems(b *box, add func(DisplayItem)) {
	colorBox := b
	for colorBox.s.c == nil && colorBox.parent != nil {
		colorBox = colorBox.parent
	}
	c := displayColor(colorBox.s, "color")
	if c.A == 0 || len(b.textRuns) == 0 {
		return
	}
	shadowList := shadows(colorBox.s, "text-shadow")
	emit := add
	var pending []DisplayItem
	if len(shadowList) != 0 {
		add = func(item DisplayItem) { pending = append(pending, item) }
	}
	m, ok := p.l.v.opts.Measurer.(*goMeasurer)
	if !ok {
		m = NewMeasurer().(*goMeasurer)
	}
	g := m.face(b.s.font)
	size := b.s.font.Size
	if size <= 0 {
		return
	}
	for _, run := range b.textRuns {
		p.l.step(len(run.text)/4 + 1)
		r := run.rect
		r.X += b.ax - b.x
		r.Y += b.ay - b.y
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		baseline := run.baseline + b.ay - b.y
		if run.vertical {
			baseline = r.X + run.baseline
			if run.right {
				baseline = r.X + r.W - run.baseline
			}
		}
		var advances []float64
		var upright []bool
		total := 0.0
		for _, ch := range run.text {
			p.l.step(1)
			u := run.vertical && b.s.writingMode != sidewaysLR && b.s.writingMode != sidewaysRL && (b.s.textOrientation == "upright" || b.s.textOrientation != "sideways" && uprightRune(ch))
			a := m.Advance(string(ch), b.s.font)
			if u {
				a = size
			}
			a += b.s.letterSpacing
			if ch == ' ' || ch == '\u00a0' {
				a += b.s.wordGap
			}
			advances = append(advances, a)
			upright = append(upright, u)
			total += a
		}
		family, _, _ := strings.Cut(b.s.font.Family, ",")
		isAhem := strings.EqualFold(strings.Trim(strings.TrimSpace(family), `"'`), "ahem")
		item := DisplayItem{Kind: DisplayText, Rect: b.port.m.rect(r), Color: c, FontSize: size, Baseline: baseline, Vertical: run.vertical, Ahem: isAhem}
		if run.vertical {
			item.Baseline = b.port.m.a*baseline + b.port.m.c*r.Y + b.port.m.e
		} else {
			item.Baseline = b.port.m.b*r.X + b.port.m.d*baseline + b.port.m.f
		}
		pen, n := 0.0, 0
		for _, ch := range run.text {
			a, u := advances[n], upright[n]
			start := pen
			if !run.vertical && run.level&1 != 0 || run.vertical && run.reverse {
				start = total - pen - a
			}
			pen += a
			n++
			id, found := g.face.NominalGlyph(ch)
			if ch == ' ' || ch == '\u00a0' || ch == '\u00ad' || ch == '\u200b' || a <= 0 {
				continue
			}
			glyph := DisplayGlyph{ID: uint16(id), Missing: !found}
			mapPoint := func(x, y float64) (float64, float64) {
				var px, py float64
				if !run.vertical {
					px, py = r.X+start+x, baseline-y
				} else if u {
					px, py = r.X+(r.W-size)/2+x, r.Y+start+size*0.8-y
				} else {
					px, py = baseline+y, r.Y+start+x
					if run.reverse {
						py = r.Y + r.H - start - x
					}
				}
				return b.port.m.a*px + b.port.m.c*py + b.port.m.e, b.port.m.b*px + b.port.m.d*py + b.port.m.f
			}
			if isAhem {
				low, high := -0.2*size, 0.8*size
				switch ch {
				case 'p':
					high = 0
				case 'É':
					low = 0
				}
				for j, pt := range [4][2]float64{{0, low}, {size, low}, {size, high}, {0, high}} {
					x, y := mapPoint(pt[0], pt[1])
					ops := [4]opentype.SegmentOp{opentype.SegmentOpMoveTo, opentype.SegmentOpLineTo, opentype.SegmentOpLineTo, opentype.SegmentOpLineTo}
					glyph.Commands = append(glyph.Commands, GlyphCommand{Op: ops[j], Points: [6]float64{x, y}})
				}
				item.Glyphs = append(item.Glyphs, glyph)
				continue
			}
			if found {
				if outline, ok := g.face.GlyphDataOutline(id); ok && len(outline.Segments) <= 2048 {
					scale := size / float64(g.face.Upem())
					for _, seg := range outline.Segments {
						cmd := GlyphCommand{Op: seg.Op}
						for j, pt := range seg.ArgsSlice() {
							cmd.Points[j*2], cmd.Points[j*2+1] = mapPoint(float64(pt.X)*scale, float64(pt.Y)*scale)
						}
						glyph.Commands = append(glyph.Commands, cmd)
						p.l.step(1)
					}
				}
			}
			if !found || len(glyph.Commands) == 0 {
				glyph.Missing = true
				w, h := max(a-b.s.letterSpacing, size*0.3), size*0.8
				border := min(w, h) / 12
				for _, pt := range [10][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}, {0, 0}, {border, border}, {border, h - border}, {w - border, h - border}, {w - border, border}, {border, border}} {
					x, y := mapPoint(pt[0], pt[1])
					op := opentype.SegmentOpLineTo
					if len(glyph.Commands) == 0 || len(glyph.Commands) == 5 {
						op = opentype.SegmentOpMoveTo
					}
					glyph.Commands = append(glyph.Commands, GlyphCommand{Op: op, Points: [6]float64{x, y}})
				}
			}
			item.Glyphs = append(item.Glyphs, glyph)
			if len(item.Glyphs) >= maxDisplayItems {
				panic(abort{ErrTooMuchWork})
			}
		}
		p.decorations(b, run, r, baseline, false, add)
		if len(item.Glyphs) != 0 {
			add(item)
		}
		p.decorations(b, run, r, baseline, true, add)
	}
	if len(shadowList) != 0 {
		var glyphs []DisplayGlyph
		var decorations []Rect
		for _, item := range pending {
			if item.Kind == DisplayText {
				glyphs = append(glyphs, item.Glyphs...)
			}
			if item.Kind == DisplayDecoration {
				decorations = append(decorations, item.Rect)
			}
		}
		for i := len(shadowList) - 1; i >= 0; i-- {
			shadow := shadowList[i]
			shadow.Text, shadow.Glyphs, shadow.Decorations = true, glyphs, decorations
			emit(DisplayItem{Kind: DisplayShadow, Shadow: shadow})
		}
		for _, item := range pending {
			emit(item)
		}
	}
}

func (p *painter) decorations(b *box, run textRun, r Rect, baseline float64, over bool, add func(DisplayItem)) {
	for ancestor := b.parent; ancestor != nil; ancestor = ancestor.parent {
		lines := paintValue(ancestor.s, "text-decoration-line").String()
		if lines == "" || lines == "none" {
			if ancestor.atomic() {
				break
			}
			continue
		}
		c := displayColor(ancestor.s, "text-decoration-color")
		if c.A == 0 {
			if ancestor.atomic() {
				break
			}
			continue
		}
		thick := max(b.s.font.Size/16, 1)
		if px, ok := paintValue(ancestor.s, "text-decoration-thickness").Pixels(); ok && px > 0 {
			thick = px
		}
		for _, kind := range []string{"underline", "overline", "line-through"} {
			if strings.Contains(lines, kind) != over {
				continue
			}
			if !strings.Contains(lines, kind) {
				continue
			}
			line := r
			if !run.vertical {
				line.H = thick
				switch kind {
				case "underline":
					line.Y = baseline + thick
				case "overline":
					line.Y = r.Y
				default:
					line.Y = baseline - b.s.font.Size*0.3
				}
			} else {
				line.W = thick
				switch kind {
				case "underline":
					line.X = baseline + thick
				case "overline":
					line.X = r.X
				default:
					line.X = baseline - b.s.font.Size*0.3
				}
			}
			if !math.IsNaN(line.X) && !math.IsNaN(line.Y) {
				add(DisplayItem{Kind: DisplayDecoration, Rect: b.port.m.rect(line), Color: c})
			}
		}
		if ancestor.atomic() {
			break
		}
	}
}
