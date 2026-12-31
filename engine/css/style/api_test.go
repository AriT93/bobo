package style

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/css/internal/csstest"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
)

func TestInvalidateAndSheets(t *testing.T) {
	doc, e := page(`<style>.on { width: 1px } p + p { height: 2px }</style><p id=a></p><p id=b></p>`, Options{})
	a := doc.Find("a")
	if got := e.Style(a).Get("width"); got != "auto" {
		t.Fatal(got)
	}
	a.SetAttr("class", "on")
	e.Invalidate()
	if got := e.Style(a).Get("width"); got != "1px" {
		t.Errorf("after invalidate: %s", got)
	}
	e.AddSheet(sheet.Parse(`p { color: red }`, sheet.Options{}), Author, nil, "print", "")
	e.AddSheet(sheet.Parse(`p { top: 1px !important }`, sheet.Options{}), User, nil, "", "")
	if c := e.Style(a); c.Get("color") != "rgb(0, 0, 0)" || c.Get("top") != "1px" {
		t.Errorf("color %s top %s", c.Get("color"), c.Get("top"))
	}
	env := sheet.DefaultEnvironment()
	env.Type = "print"
	e.SetEnvironment(env)
	if got := e.Style(a).Get("color"); got != "rgb(255, 0, 0)" {
		t.Errorf("print color %s", got)
	}
	e.ClearSheets()
	if got := e.Style(a).Get("width"); got != "auto" {
		t.Errorf("after clear: %s", got)
	}
}

func TestImportsAndContainers(t *testing.T) {
	s := sheet.Parse(`@layer base, theme; @import "a.css" layer(theme); @import "b.css" layer(base);
		@container (width > 10px) { p { height: 3px } }`, sheet.Options{})
	sheet.LoadImports(s, "main.css", sheet.Options{}, func(_, ref string) (string, string, bool) {
		return ref, map[string]string{"a.css": "p { width: 1px }", "b.css": "p { width: 2px; top: 2px }"}[ref], true
	})
	for _, container := range []bool{false, true} {
		e := New(Options{Container: func(selector.Element, *sheet.Container) bool { return container }})
		e.AddSheet(s, Author, nil, "", "")
		doc := csstest.Parse(`<p id=a>`)
		c := e.Style(doc.Find("a"))
		want := map[bool]string{false: "auto", true: "3px"}[container]
		if c.Get("width") != "1px" || c.Get("top") != "2px" || c.Get("height") != want {
			t.Errorf("width %s top %s height %s", c.Get("width"), c.Get("top"), c.Get("height"))
		}
	}
}

func FuzzStyle(f *testing.F) {
	f.Add(`p { --a: var(--b); --b: var(--a, 1px); width: var(--a); font: var(--a) serif }`, `color: red; width: calc(1px + 2em)`)
	f.Add(`@scope (p) { :scope > b { all: revert-layer } } @property --x { syntax: "<length>"; inherits: true; initial-value: 1px }`, `margin-inline: var(--x) 1px`)
	f.Add(`@media (width > 1px) { p::before { content: counter(a); color: color-mix(in oklch, red, blue) } }`, `background: url(a) left 1px / cover, red`)
	f.Fuzz(func(t *testing.T, css, inline string) {
		if len(css)+len(inline) > 1<<14 {
			return
		}
		doc := csstest.Parse(`<p id=a class=c><b id=b></b></p>`)
		a := doc.Find("a")
		a.SetAttr("style", inline)
		for _, quirks := range []bool{false, true} {
			e := New(Options{Quirks: quirks})
			e.AddSheet(sheet.Parse(css, sheet.Options{Quirks: quirks}), Author, nil, "", "")
			for _, c := range []*Computed{e.Style(a), e.Style(doc.Find("b")), e.PseudoStyle(a, "::before")} {
				for _, name := range []string{"width", "color", "font", "margin", "background", "content", "--a", "grid", "border", "animation"} {
					c.Get(name)
				}
			}
		}
	})
}

// benchmarkSheet reads a large sheet, such as Bootstrap.
func benchmarkSheet(b *testing.B) string {
	name := os.Getenv("BOBO_CSS_BENCH_FILE")
	if name == "" {
		b.Skip("BOBO_CSS_BENCH_FILE unset")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		b.Fatal(err)
	}
	return string(data)
}

func BenchmarkCompileSheet(b *testing.B) {
	src := benchmarkSheet(b)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		sheet.Parse(src, sheet.Options{})
	}
}

// BenchmarkStyleDocument computes every style of a document of about 1200
// elements.
func BenchmarkStyleDocument(b *testing.B) {
	s := sheet.Parse(benchmarkSheet(b), sheet.Options{})
	var html strings.Builder
	html.WriteString(`<div class="container">`)
	for i := range 200 {
		fmt.Fprintf(&html, `<div class="row"><div class="col-md-6 card"><h5 class="card-title" id="t%d">Title</h5><p class="text-muted">x <a href="#" class="btn btn-primary">go</a> <span class="badge">1</span></p></div></div>`, i)
	}
	doc := csstest.Parse(html.String())
	e := New(Options{})
	e.AddSheet(s, Author, nil, "", "")
	var all []selector.Element
	var walk func(n selector.Container)
	walk = func(n selector.Container) {
		for c := n.FirstElement(); c != nil; c = c.NextElement() {
			all = append(all, c)
			walk(c)
		}
	}
	walk(doc)
	b.ReportAllocs()
	for b.Loop() {
		e.Invalidate()
		for _, el := range all {
			e.Style(el)
		}
	}
	b.ReportMetric(float64(len(all)), "elements")
}

func TestColorMix(t *testing.T) {
	run(t, "mix", `<style>div { color: red } p { color: color-mix(in srgb, currentcolor, blue); background-color: color-mix(in srgb, red 25%, white) }</style><div><p id=a></p></div>`,
		Options{}, []want{{"a", "background-color", "color(srgb 1 0.75 0.75)"}, {"a", "color", "color(srgb 0.5 0 0.5)"}})
}
