package layout

import (
	"bytes"
	"strings"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/gomonobolditalic"
	"golang.org/x/image/font/gofont/gomonoitalic"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/text/width"
)

// Font is what a Measurer needs to know about a box's font.
type Font struct {
	// Family is the computed font-family list.
	Family string
	Size   float64
	Weight int
	Italic bool
}

// FontMetrics are the vertical measures of a font at one size, in pixels.
type FontMetrics struct {
	// Ascent and Descent are distances from the baseline, both positive.
	Ascent, Descent, LineGap, XHeight float64
}

// Measurer measures text. A View calls it from one goroutine at a time.
type Measurer interface {
	// Advance returns the width of the text, which holds no line breaks.
	Advance(text string, f Font) float64
	Metrics(f Font) FontMetrics
}

// The embedded family is the Go fonts, so that results are the same on every
// system and nothing is read from the machine.
var goFonts = sync.OnceValue(func() (out [8]*font.Font) {
	for i, ttf := range [8][]byte{goregular.TTF, gobold.TTF, goitalic.TTF, gobolditalic.TTF,
		gomono.TTF, gomonobold.TTF, gomonoitalic.TTF, gomonobolditalic.TTF} {
		face, err := font.ParseTTF(bytes.NewReader(ttf))
		if err != nil {
			panic("layout: embedded font: " + err.Error())
		}
		out[i] = face.Font
	}
	return
})

type goFace struct {
	face *font.Face
	// advances of the glyphs, in em. ASCII is in a table.
	ascii   [128]float64
	other   map[rune]float64
	metrics FontMetrics // in em
}

type goMeasurer struct {
	faces    [8]*goFace
	families map[string]int
}

// NewMeasurer returns the default measurer. It uses the embedded Go fonts and
// adds up glyph advances: the fonts cover Latin, Greek and Cyrillic and have
// no ligatures to shape. A rune they lack takes a fixed width.
func NewMeasurer() Measurer { return &goMeasurer{families: map[string]int{}} }

// mono reports whether the first family of the list that means something is
// monospaced.
func mono(family string) bool {
	for name := range strings.SplitSeq(family, ",") {
		switch name = strings.ToLower(strings.Trim(strings.TrimSpace(name), `"'`)); name {
		case "monospace", "ui-monospace", "courier", "courier new", "consolas", "menlo", "monaco", "go mono":
			return true
		case "serif", "sans-serif", "system-ui", "arial", "helvetica", "times", "times new roman", "cursive", "fantasy":
			return false
		default:
			if strings.HasSuffix(name, " mono") {
				return true
			}
		}
	}
	return false
}

func (m *goMeasurer) face(f Font) *goFace {
	i, ok := m.families[f.Family]
	if !ok {
		if mono(f.Family) {
			i = 4
		}
		if len(m.families) < 1000 {
			m.families[f.Family] = i
		}
	}
	if f.Weight >= 600 {
		i++
	}
	if f.Italic {
		i += 2
	}
	if g := m.faces[i]; g != nil {
		return g
	}
	g := &goFace{face: font.NewFace(goFonts()[i]), other: map[rune]float64{}}
	em := float64(g.face.Upem())
	for r := range rune(128) {
		g.ascii[r] = g.advance(r, em)
	}
	if e, ok := g.face.FontHExtents(); ok {
		g.metrics = FontMetrics{Ascent: float64(e.Ascender) / em, Descent: -float64(e.Descender) / em, LineGap: float64(e.LineGap) / em}
	}
	if x := g.face.LineMetric(font.XHeight); x > 0 {
		g.metrics.XHeight = float64(x) / em
	} else {
		g.metrics.XHeight = 0.5
	}
	m.faces[i] = g
	return g
}

func (g *goFace) advance(r rune, em float64) float64 {
	if r == '\u00ad' || r < ' ' && r != '\t' || unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	if id, ok := g.face.NominalGlyph(r); ok {
		return float64(g.face.HorizontalAdvance(id)) / em
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 1
	}
	return 0.6
}

func (m *goMeasurer) Advance(text string, f Font) float64 {
	g := m.face(f)
	sum := 0.0
	for _, r := range text {
		if r >= 0 && r < 128 {
			sum += g.ascii[r]
			continue
		}
		a, ok := g.other[r]
		if !ok {
			a = g.advance(r, float64(g.face.Upem()))
			if len(g.other) < 1<<14 {
				g.other[r] = a
			}
		}
		sum += a
	}
	return sum * f.Size
}

func (m *goMeasurer) Metrics(f Font) FontMetrics {
	x := m.face(f).metrics
	return FontMetrics{x.Ascent * f.Size, x.Descent * f.Size, x.LineGap * f.Size, x.XHeight * f.Size}
}
