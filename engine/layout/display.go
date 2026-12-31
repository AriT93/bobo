package layout

import (
	"image/color"
	"math"

	"github.com/AriT93/bobo/engine/css/property"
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

// DisplayItem uses viewport coordinates and straight-alpha sRGB. A border is
// one filled side rectangle. Clip commands delimit the items they affect.
type DisplayItem struct {
	Kind      DisplayKind
	Rect      Rect
	Color     color.NRGBA
	FontSize  float64
	Baseline  float64
	Vertical  bool // Baseline is an x coordinate
	Ahem      bool // text glyph commands use Ahem's fixed geometric shapes
	Glyphs    []DisplayGlyph
	Picture   Picture
	Source    Rect
	Dest      Rect
	TileStep  Rect
	RepeatBox Rect
	Nearest   bool
}

type textRun struct {
	rect                     Rect
	text                     string
	level                    uint8
	baseline                 float64
	vertical, reverse, right bool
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
	p := &painter{v.newLayouter()}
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
		var active clip
		add := func(item DisplayItem) {
			p.l.step(1)
			if len(out) >= maxDisplayItems {
				panic(abort{ErrTooMuchWork})
			}
			out = append(out, item)
		}
		rootArea := Rect{W: v.opts.Width, H: v.opts.Height}
		if rr := root.rects(nil); len(rr) > 0 {
			rootArea = rr[0]
			if rootArea.H <= 0 {
				rootArea.H = v.opts.Height
			}
		}
		p.backgroundItems(source, rootArea, add, root)
		for _, b := range boxes {
			if b.port == nil || b.s.hidden {
				continue
			}
			want := b.port.clip
			if active != want {
				if active.on {
					add(DisplayItem{Kind: DisplayPopClip})
				}
				if want.on {
					add(DisplayItem{Kind: DisplayPushClip, Rect: want.r})
				}
				active = want
			}
			bg := displayColor(b.s, "background-color")
			if b == source {
				bg = color.NRGBA{}
			}
			if b.kind == kText {
				p.textItems(b, add)
				continue
			}
			for i, r := range b.rects(nil) {
				if bg.A != 0 && r.W > 0 && r.H > 0 {
					add(DisplayItem{Kind: DisplayBackground, Rect: b.port.m.rect(backgroundColorBox(b, r)), Color: bg})
				}
				if b != source {
					p.backgroundItems(b, r, add, nil)
				}
				if b.kind != kBreak {
					for side, width := range b.border {
						style := paintValue(b.s, "border-"+sideNames[side]+"-style").Keyword()
						if width <= 0 || style == "none" || style == "hidden" {
							continue
						}
						if b.kind == kInline && (side == left && (b.noStart || i > 0) || side == right && (b.noEnd || i < len(b.frags)-1)) {
							continue // box-decoration-break: slice
						}
						br := r
						switch side {
						case top:
							br.H = min(width, r.H)
						case bottom:
							br.Y += max(r.H-width, 0)
							br.H = min(width, r.H)
						case left:
							br.W = min(width, r.W)
						case right:
							br.X += max(r.W-width, 0)
							br.W = min(width, r.W)
						}
						c := displayColor(b.s, "border-"+sideNames[side]+"-color")
						if c.A != 0 && br.W > 0 && br.H > 0 {
							add(DisplayItem{Kind: DisplayBorder, Rect: b.port.m.rect(br), Color: c})
						}
					}
				}
				p.imageItem(b, r, add)
			}
		}
		if active.on {
			add(DisplayItem{Kind: DisplayPopClip})
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
