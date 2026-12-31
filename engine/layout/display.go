package layout

import (
	"image/color"
	"math"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/paint"
	"github.com/go-text/typesetting/font/opentype"
)

// DisplayKind identifies a command in a display list. Text reserves its place
// in paint order; drawing it is a later step.
type DisplayKind uint8

const (
	DisplayBackground DisplayKind = iota
	DisplayBorder
	DisplayText
	DisplayPushClip
	DisplayPopClip
	DisplayDecoration
	DisplayImage
	DisplayShadow // of the box in Rect, or of Glyphs or a decoration line
	DisplayPushGroup
	DisplayPopGroup
)

// GlyphCommand is one outline operation in viewport coordinates. Font curves
// keep their control points; the page renderer applies the surface limits.
type GlyphCommand struct {
	Op     opentype.SegmentOp
	Points [6]float64
}

type DisplayGlyph struct {
	ID       uint16
	Commands []GlyphCommand
	Missing  bool
}

// DisplayItem uses local geometry when Transform is set, and viewport
// coordinates otherwise. Text glyph commands are already mapped.
type DisplayItem struct {
	Kind         DisplayKind
	Transform    *paint.Affine
	Rect         Rect
	Color        color.NRGBA
	Opacity      float64 // on DisplayPushGroup
	FontSize     float64
	Baseline     float64
	BlockY       float64 // of vertical text: the top of the block with its lines
	Vertical     bool    // Baseline is an x coordinate
	Ahem         bool    // text glyph commands use Ahem's fixed geometric shapes
	Glyphs       []DisplayGlyph
	Picture      Picture
	Gradient     *paint.PaintSource // in place of Picture, for the tile at Dest
	Shadow       *Shadow
	Source       Rect
	Dest         Rect
	TileStep     Rect
	RepeatBox    Rect
	Nearest      bool
	Radii        [4][2]float64 // top-left, top-right, bottom-right, bottom-left
	BorderWidths [4]float64    // top, right, bottom, left
	BorderStyles [4]string
	BorderColors [4]color.NRGBA
}

type textRun struct {
	rect            Rect
	text            string
	level           uint8
	baseline        float64
	vertical, right bool
}

const maxDisplayItems = 1_000_000

func paintValue(s *sty, name string) property.Value {
	p := property.Lookup(name)
	if p == nil {
		return nil
	}
	if s.c != nil {
		return s.c.Value(p.ID)
	}
	return p.Initial()
}

func displayColor(s *sty, name string) color.NRGBA {
	v := paintValue(s, name)
	if len(v) != 1 || v[0].Kind != property.ColorValue || v[0].Color == nil {
		return color.NRGBA{}
	}
	c := v[0].Color
	if c.IsCurrent() && name != "color" {
		return displayColor(s, "color")
	}
	r, g, b, a := c.SRGB()
	return color.NRGBA{uint8(math.Round(r)), uint8(math.Round(g)), uint8(math.Round(b)), uint8(math.Round(a * 255))}
}

// DisplayList builds the CSS 2 Appendix E paint order after placement. Each
// call reads paint-only styles then; regular layout does not retain them.
func (v *View) DisplayList() (out []DisplayItem, err error) {
	if !v.keepText {
		v.keepText, v.dirty = true, true
	}
	if err = v.Update(); err != nil || v.tree.root == nil {
		return nil, err
	}
	p := &painter{v.newLayouter(), &paintMarks{make(map[*box]*box), make(map[*box][]*box)}}
	err = v.guard(&p.l.work, func() {
		boxes := p.context(v.tree.root, 0) // shared with hit testing
		root := v.tree.root
		source := root
		if displayColor(root.s, "background-color").A == 0 && !hasBackgroundImage(root) {
			for _, b := range boxes {
				if b.principal() && b.el.Data == "body" {
					source = b
					break
				}
			}
		}
		canvas := displayColor(source.s, "background-color")
		if canvas.A != 0 {
			out = append(out, DisplayItem{Kind: DisplayBackground, Rect: Rect{W: v.opts.Width, H: v.opts.Height}, Color: canvas})
		}
		var active []clipShape
		var current clip
		add := func(item DisplayItem) {
			p.l.step(1)
			if len(out) >= maxDisplayItems {
				panic(abort{ErrTooMuchWork})
			}
			out = append(out, item)
		}
		switchClip := func(next clip) {
			if next == current {
				return
			}
			current = next
			want := clipShapes(next)
			p.l.step(len(want))
			same := 0
			for same < len(active) && same < len(want) && active[same] == want[same] {
				same++
			}
			for range active[same:] {
				add(DisplayItem{Kind: DisplayPopClip})
			}
			for _, c := range want[same:] {
				add(DisplayItem{Kind: DisplayPushClip, Rect: c.r, Radii: c.radii, Transform: c.transform})
			}
			active = want
		}
		type outline struct {
			item DisplayItem
			clip clip
		}
		var outlines []outline             // not painted yet
		firstOutline := make(map[*box]int) // their number when a box was reached
		var groups []*box                  // open ones, by their stacking context
		rootArea := Rect{W: v.opts.Width, H: v.opts.Height}
		if rr := root.rects(nil); len(rr) > 0 {
			rootArea = rr[0]
			if rootArea.H <= 0 {
				rootArea.H = v.opts.Height
			}
		}
		p.backgroundItems(source, rootArea, [4][2]float64{}, add, root)
		for _, b := range boxes {
			if len(outlines) > 0 {
				firstOutline[b] = len(outlines)
			}
			if _, ok := p.marks.ends[b]; ok && b.s.opacity < 1 {
				if b.port != nil {
					switchClip(b.port.clip)
				}
				add(DisplayItem{Kind: DisplayPushGroup, Opacity: b.s.opacity})
				groups = append(groups, b)
			}
			if b.port == nil || b.s.hidden {
				// Hidden boxes still close their stacking context below.
			} else {
				switchClip(b.port.clip)
				bg := displayColor(b.s, "background-color")
				if b == source {
					bg = color.NRGBA{}
				}
				if b.kind == kText {
					p.textItems(b, add)
				} else {
					for i, r := range b.rects(nil) {
						radii := resolvedRadii(b.s, r)
						if b.kind == kInline { // box-decoration-break: slice
							if b.noStart || i > 0 {
								radii[topLeft], radii[bottomLeft] = [2]float64{}, [2]float64{}
							}
							if b.noEnd || i < len(b.frags)-1 {
								radii[topRight], radii[bottomRight] = [2]float64{}, [2]float64{}
							}
						}
						p.shadowItems(b, r, radii, false, add)
						if bg.A != 0 && r.W > 0 && r.H > 0 {
							box, cuts := backgroundColorBox(b, r)
							add(DisplayItem{Kind: DisplayBackground, Rect: b.port.displayRect(box), Color: bg, Radii: insetRadii(radii, cuts), Transform: b.port.displayMap()})
						}
						if b != source {
							p.backgroundItems(b, r, radii, add, nil)
						}
						p.shadowItems(b, r, radii, true, add)
						if b.kind != kBreak {
							item := DisplayItem{Kind: DisplayBorder, Rect: b.port.displayRect(r), Radii: radii, Transform: b.port.displayMap()}
							for side, width := range b.border {
								style := paintValue(b.s, "border-"+sideNames[side]+"-style").Keyword()
								if width <= 0 || style == "none" || style == "hidden" {
									continue
								}
								if b.kind == kInline && (side == left && (b.noStart || i > 0) || side == right && (b.noEnd || i < len(b.frags)-1)) {
									continue
								}
								item.BorderWidths[side] = width
								item.BorderStyles[side] = style
								item.BorderColors[side] = displayColor(b.s, "border-"+sideNames[side]+"-color")
							}
							if item.BorderWidths != ([4]float64{}) {
								add(item)
							}
						}
						p.imageItem(b, r, radii, add)
						p.outlineItem(b, r, radii, func(item DisplayItem) {
							outlines = append(outlines, outline{item, b.port.clip})
						})
					}
				}
			}
			for _, first := range p.marks.outlines[b] {
				n := firstOutline[first]
				for _, o := range outlines[min(n, len(outlines)):] {
					switchClip(o.clip)
					add(o.item)
				}
				outlines = outlines[:min(n, len(outlines))]
			}
			for len(groups) > 0 && p.marks.ends[groups[len(groups)-1]] == b {
				if port := groups[len(groups)-1].port; port != nil {
					switchClip(port.clip)
				}
				groups = groups[:len(groups)-1]
				add(DisplayItem{Kind: DisplayPopGroup})
			}
		}
		switchClip(clip{})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (p *painter) outlineItem(b *box, border Rect, radii [4][2]float64, add func(DisplayItem)) {
	if b.kind == kBreak {
		return
	}
	style := paintValue(b.s, "outline-style").Keyword()
	if style == "none" || style == "hidden" || style == "" {
		return
	}
	width := lengthOf(paintValue(b.s, "outline-width")).or(0, 3)
	if width <= 0 {
		return
	}
	offset := lengthOf(paintValue(b.s, "outline-offset")).or(0, 0)
	extend := width + offset
	r := border
	r.X -= extend
	r.Y -= extend
	r.W += 2 * extend
	r.H += 2 * extend
	if r.W <= 0 || r.H <= 0 {
		return
	}
	c := displayColor(b.s, "outline-color")
	if c.A == 0 {
		return
	}
	if style == "auto" {
		style = "solid"
	}
	for i := range radii {
		if radii[i][0] > 0 && radii[i][1] > 0 { // a square corner stays square
			radii[i][0] = max(0, radii[i][0]+extend)
			radii[i][1] = max(0, radii[i][1]+extend)
		}
	}
	item := DisplayItem{Kind: DisplayBorder, Rect: b.port.displayRect(r), Radii: radii, Transform: b.port.displayMap()}
	for i := range item.BorderWidths {
		item.BorderWidths[i] = width
		item.BorderStyles[i] = style
		item.BorderColors[i] = c
	}
	add(item)
}
