package layout

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
)

func parse(t testing.TB, markup string) *dom.Document {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(markup), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func byID(doc *dom.Document, id string) *dom.Node {
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if v, _ := n.GetAttribute("id"); n.Type == dom.ElementNode && v == id {
			return n
		}
	}
	return nil
}

func TestPercentageSizeNeedsDefiniteContainingBlock(t *testing.T) {
	// CSS Sizing 4 transfers only definite constraints. A percentage against
	// an indefinite height therefore cannot become a transferred width limit.
	n := length{kind: lFixed, share: true, pct: 50}
	if _, ok := n.resolve(none); ok {
		t.Fatal("percentage resolved against an indefinite containing block")
	}
}

// view lays markup out with no margin on the body.
func view(t testing.TB, markup string, o Options) (*View, func(string) *dom.Node) {
	t.Helper()
	doc := parse(t, "<!DOCTYPE html><style>body{margin:0}</style>"+markup)
	return NewView(doc, o), func(id string) *dom.Node {
		n := byID(doc, id)
		if n == nil {
			t.Fatalf("no element %q", id)
		}
		return n
	}
}

// fixed measures every character as half the font size, so that expected
// geometry does not depend on a font.
type fixed struct{}

func (fixed) Advance(s string, f Font) float64 { return float64(len([]rune(s))) * f.Size / 2 }
func (fixed) Metrics(f Font) FontMetrics {
	return FontMetrics{Ascent: f.Size * 0.8, Descent: f.Size * 0.2, XHeight: f.Size / 2}
}

func TestGeometry(t *testing.T) {
	// The body is 200px wide and lines are 10px high with 5px characters.
	const head = `<style>html{width:200px;font-size:10px;line-height:1}div{position:relative}</style>`
	for _, test := range []struct {
		name, markup string
		want         map[string]Rect
	}{
		{"block and margin collapsing", `<div id=a style="margin:10px 0;height:5px"></div><div id=b style="margin-top:20px;height:5px"><p id=c style="margin-top:30px">x</p></div>`,
			map[string]Rect{"a": {0, 10, 200, 5}, "b": {0, 45, 200, 5}, "c": {0, 45, 200, 10}}},
		{"collapse through", `<div id=a style="height:1px;margin-bottom:5px"></div><div style="margin:8px 0"></div><div id=b style="height:1px;margin-top:2px"></div>`,
			map[string]Rect{"b": {0, 9, 200, 1}}},
		{"negative margins", `<div id=a style="height:20px;margin-bottom:10px"></div><div id=b style="height:1px;margin-top:-4px"></div>`,
			map[string]Rect{"b": {0, 26, 200, 1}}},
		{"auto margins and box sizing", `<div id=a style="width:100px;margin:auto;padding:5px;border:1px solid"></div><div id=b style="width:50%;box-sizing:border-box;padding:5px;height:30px;margin-left:auto"></div>`,
			map[string]Rect{"a": {44, 0, 112, 12}, "b": {100, 12, 100, 30}}},
		{"min and max", `<div id=a style="width:500px;max-width:50%;height:5px;min-height:20px"></div>`,
			map[string]Rect{"a": {0, 0, 100, 20}}},
		{"percentage heights", `<div style="height:100px"><div id=a style="height:50%"></div></div><div><div id=b style="height:50%">x</div></div>`,
			map[string]Rect{"a": {0, 0, 200, 50}, "b": {0, 100, 200, 10}}},
		{"lines", `<div id=a><span id=b>aaaa bbbb cccc dddd eeee ffff gggg hhhh</span> <span id=c>ii</span></div>`,
			map[string]Rect{"a": {0, 0, 200, 20}, "b": {0, 0, 195, 10}, "c": {0, 10, 10, 10}}},
		{"text align and inline block", `<div style="text-align:center"><span id=a style="display:inline-block;width:40px;height:10px"></span></div>`,
			map[string]Rect{"a": {80, 0, 40, 10}}},
		{"vertical align", `<div><span style="display:inline-block;height:30px;width:1px"></span><span id=a style="display:inline-block;height:10px;width:10px;vertical-align:top"></span><span id=b style="display:inline-block;height:10px;width:10px;vertical-align:bottom"></span></div>`,
			map[string]Rect{"a": {1, 0, 10, 10}}},
		{"floats and clear", `<div style="float:left;width:50px;height:25px" id=a></div><div style="float:right;width:40px;height:5px" id=b></div><div id=c><span id=d>x</span></div><div id=e style="clear:left;height:1px"></div><div style="float:left;width:150px;height:1px" id=f></div><div style="float:left;width:100px;height:1px" id=g></div>`,
			map[string]Rect{"a": {0, 0, 50, 25}, "b": {160, 0, 40, 5}, "c": {0, 0, 200, 10}, "d": {50, 0, 5, 10}, "e": {0, 25, 200, 1}, "f": {0, 26, 150, 1}, "g": {0, 27, 100, 1}}},
		{"formatting root beside a float", `<div style="float:left;width:50px;height:25px"></div><div id=a style="overflow:hidden;height:5px"></div>`,
			map[string]Rect{"a": {50, 0, 150, 5}}},
		{"float contained by a root", `<div id=a style="display:flow-root"><div style="float:left;width:50px;height:25px"></div></div>`,
			map[string]Rect{"a": {0, 0, 200, 25}}},
		{"relative and absolute", `<div style="height:50px;border:5px solid;padding:5px"><div id=a style="position:absolute;right:0;bottom:0;width:10px;height:10px"></div><div id=b style="position:absolute;left:10%;right:10%;top:2px;height:1px"></div><div id=c style="position:relative;left:3px;top:4px;height:2px"></div></div>`,
			map[string]Rect{"a": {185, 55, 10, 10}, "b": {24, 7, 152, 1}, "c": {13, 14, 180, 2}}},
		{"static position", `<div style="height:5px"></div><div id=a style="position:absolute;width:5px;height:5px"></div>`,
			map[string]Rect{"a": {0, 5, 5, 5}}},
		{"fixed", `<div id=a style="position:fixed;inset:10px;margin:auto;width:20px;height:20px"></div>`,
			map[string]Rect{"a": {390, 290, 20, 20}}},
		{"subgrid reversed names and clamped lines", `<div style="display:grid;grid-template-columns:[start] 40px [middle] 60px;gap:10px"><div dir=rtl style="display:grid;grid-column:span 2;grid-template-columns:subgrid;column-gap:0"><div id=a style="grid-column:middle / start;height:5px"></div><div id=b style="grid-column:50;grid-row:2;height:5px"></div></div></div>`,
			map[string]Rect{"a": {0, 0, 45, 5}, "b": {0, 5, 45, 5}}},
		{"nested subgrid row sizing", `<div style="display:grid;grid-template-columns:50px 50px;grid-template-rows:auto auto;row-gap:5px">
			<div style="display:grid;grid-row:span 2;grid-template-rows:subgrid">
				<div style="display:grid;grid-row:span 2;grid-template-rows:subgrid">
					<div style="height:10px"></div><div id=a style="height:80px"></div>
				</div>
			</div><div id=b style="grid-area:2 / 2"></div>
		</div>`, map[string]Rect{"a": {0, 15, 50, 80}, "b": {50, 15, 50, 80}}},
		{"subgrid row sizing", `<div style="display:grid;grid-template-columns:50px 50px;gap:5px"><div style="display:grid;grid-row:span 3;grid-template-rows:subgrid"><div style="height:10px"></div><div id=a style="height:20px"></div></div><div style="display:grid;grid-row:span 3;grid-template-rows:subgrid"><div style="height:30px"></div><div id=b style="height:10px"></div></div></div>`,
			map[string]Rect{"a": {0, 35, 50, 20}, "b": {55, 35, 50, 10}}},
		{"grid last baseline", `<div style="display:grid;grid-template:40px / 50px 50px;align-items:last baseline"><div id=a style="height:20px"></div><div id=b style="height:10px;margin-bottom:5px"></div></div>`,
			map[string]Rect{"a": {0, 15, 50, 20}, "b": {50, 25, 50, 10}}},
		{"grid inline baseline in rtl", `<div dir=rtl style="display:grid;grid-template:20px 20px / 50px;justify-items:baseline"><div id=a style="width:20px"></div><div id=b style="width:10px"></div></div>`,
			map[string]Rect{"a": {180, 0, 20, 20}, "b": {180, 20, 10, 20}}},
		{"grid absolute margins in rtl", `<div dir=rtl style="display:grid;position:relative;grid-template:20px / 0px"><div id=a style="position:absolute;inset:5px;margin:auto;grid-area:1 / 1 / 2 / 2"></div></div>`,
			map[string]Rect{"a": {195, 5, 0, 10}}},
		{"grid ratio from a stretched row", `<div style="display:grid;grid-template:40px / 120px;justify-items:end;align-items:stretch"><div id=a style="aspect-ratio:2"><div style="width:20px;height:10px"></div></div></div>`,
			map[string]Rect{"a": {40, 0, 80, 40}}},
		{"grid minimum includes padding and margins", `<div style="display:grid;grid-template-columns:minmax(auto,0px)"><div id=a style="padding:5px;margin:2px"></div><div id=b></div></div>`,
			map[string]Rect{"a": {2, 2, 10, 10}, "b": {0, 14, 14, 0}}},
		{"grid percent maximum on flexible rows", `<div style="height:250px"><div style="display:grid;max-height:80%;grid-template-rows:repeat(4,minmax(0,1fr))"><div id=a style="grid-row:-2;height:100px"></div></div></div>`,
			map[string]Rect{"a": {0, 150, 200, 100}}},
		{"grid repeat with percent minimum", `<div style="height:250px"><div style="display:grid;min-height:80%;grid-template-rows:repeat(auto-fill,50px)"><div id=a style="grid-row:-2"></div></div></div>`,
			map[string]Rect{"a": {0, 150, 200, 50}}},
		{"grid overflow with auto margins in rtl", `<div dir=rtl style="display:grid;grid-template-columns:40px"><div id=a style="margin:auto;width:60px;height:20px"></div></div>`,
			map[string]Rect{"a": {140, 0, 60, 20}}},
		{"grid absolute ratio", `<div style="display:grid;grid-template:40px / 50px"><div id=a style="position:absolute;inset:5px;height:40px;aspect-ratio:2;grid-area:1 / 1 / 2 / 2"></div></div>`,
			map[string]Rect{"a": {5, 5, 80, 40}}},
		{"grid areas", `<div style="display:grid;grid-template:'head head' 20px 'side main' 30px / 50px 1fr;gap:5px"><div id=a style="grid-area:main"></div><div id=b style="grid-area:head"></div></div>`,
			map[string]Rect{"a": {55, 25, 145, 30}, "b": {0, 0, 200, 20}}},
		{"grid dense", `<div style="display:grid;grid-template-columns:repeat(3,20px);grid-auto-rows:10px;grid-auto-flow:dense"><div style="grid-column:span 2"></div><div id=a style="grid-column:span 2"></div><div id=b></div></div>`,
			map[string]Rect{"a": {0, 10, 40, 10}, "b": {40, 0, 20, 10}}},
		{"grid absolute", `<div style="display:grid;grid-template:20px 30px / 50px 60px;gap:5px"><div id=a style="position:absolute;inset:0;grid-area:2 / 2 / -1 / -1"></div></div>`,
			map[string]Rect{"a": {55, 25, 60, 30}}},
		{"flex", `<div style="display:flex;gap:10px;height:40px"><div id=a style="flex:1"></div><div id=b style="flex:3"></div></div><div style="display:flex;justify-content:space-between;align-items:center;height:30px"><div id=c style="width:10px;height:10px"></div><div id=d style="width:10px;height:10px"></div></div>`,
			map[string]Rect{"a": {0, 0, 47.5, 40}, "b": {57.5, 0, 142.5, 40}, "c": {0, 50, 10, 10}, "d": {190, 50, 10, 10}}},
		{"flex column and wrap", `<div style="display:flex;flex-direction:column;height:100px"><div id=a style="flex:1">x</div><div id=b style="height:20px"></div></div><div style="display:flex;flex-wrap:wrap"><div id=c style="width:150px;height:5px"></div><div id=d style="width:150px;height:5px"></div></div>`,
			map[string]Rect{"a": {0, 0, 200, 80}, "b": {0, 80, 200, 20}, "d": {0, 105, 150, 5}}},
		{"flex minimum is the content", `<div style="display:flex;width:50px"><div id=a>aaaaaaaaaaaaaaaaaaaa</div><div id=b style="width:100px"></div></div>`,
			map[string]Rect{"a": {0, 0, 100, 10}}},
		{"table", `<table id=t style="border-spacing:2px;width:100px"><tr><td id=a style="padding:0;width:30px">x</td><td id=b style="padding:0">x<br>x</td></tr></table>`,
			map[string]Rect{"t": {0, 0, 100, 24}, "a": {2, 2, 30, 20}, "b": {34, 2, 64, 20}}},
		{"collapsed borders", `<table id=t style="border-collapse:collapse"><tr><td id=a style="padding:0;border:4px solid;width:20px;height:10px"></td><td id=b style="padding:0;border:2px solid;width:20px"></td></tr></table>`,
			map[string]Rect{"a": {2, 2, 24, 14}, "b": {26, 2, 23, 14}}},
		{"list", `<ul style="margin:0;padding-left:40px"><li id=a></li><li id=b>x</li></ul>`,
			map[string]Rect{"a": {40, 0, 160, 10}, "b": {40, 10, 160, 10}}},
		{"display contents", `<div style="display:flex"><div style="display:contents"><div id=a style="width:10px;height:1px"></div></div></div>`,
			map[string]Rect{"a": {0, 0, 10, 1}}},
		{"transform", `<div id=a style="width:20px;height:10px;transform:translate(10px,100%) scale(2);transform-origin:0 0"></div>`,
			map[string]Rect{"a": {10, 10, 40, 20}}},
		{"replaced ratio", `<canvas id=a width=40 height=20 style="width:100px"></canvas>`,
			map[string]Rect{"a": {0, 0, 100, 50}}},
		// Intrinsic sizing keywords on a replaced element's width don't make
		// that axis definite when a specified height and natural ratio determine it.
		{"replaced intrinsic width follows definite height ratio", `<canvas id=a width=100 height=100 style="display:block;padding:2px;border:3px solid;width:min-content;height:50px"></canvas><canvas id=b width=100 height=100 style="display:block;padding:2px;border:3px solid;min-width:max-content;height:50px"></canvas>`,
			map[string]Rect{"a": {0, 0, 60, 60}, "b": {0, 60, 60, 60}}},
		{"replaced min width bounds transfer definite height", `<canvas id=a width=100 height=100 style="display:block;width:0;height:50px;min-width:50px;margin:5px;padding:2px;border:3px solid"></canvas><canvas id=b width=100 height=100 style="display:block;width:0;height:50px;min-width:min-content;margin:5px;padding:2px;border:3px solid"></canvas><canvas id=c width=100 height=100 style="display:block;width:0;height:50px;min-width:fit-content;margin:5px;padding:2px;border:3px solid"></canvas>`, map[string]Rect{"a": {5, 5, 60, 60}, "b": {5, 70, 60, 60}, "c": {5, 135, 60, 60}}},
		{"replaced stretch accounts for margins and edges", `<div style="width:200px;height:100px"><canvas id=a width=100 height=100 style="display:block;width:stretch;margin:5px;padding:2px;border:3px solid"></canvas></div><div style="width:200px;height:100px"><canvas id=b width=100 height=100 style="display:block;min-width:stretch;margin:5px;padding:2px;border:3px solid"></canvas></div><div style="width:200px;height:100px"><canvas id=c width=100 height=100 style="display:block;height:stretch;margin:5px;padding:2px;border:3px solid"></canvas></div>`,
			map[string]Rect{"a": {5, 5, 190, 190}, "b": {5, 110, 190, 190}, "c": {5, 215, 90, 90}}},
		{"replaced intrinsic height constraints contribute through ratio", `<div id=a style="width:max-content;border:5px solid;margin:5px"><canvas width=50 height=50 style="display:block;width:max-content;height:0;min-height:max-content"></canvas></div><div id=b style="width:max-content;border:5px solid;margin:5px"><canvas width=50 height=50 style="display:block;width:max-content;height:100px;max-height:max-content"></canvas></div>`,
			map[string]Rect{"a": {5, 5, 60, 60}, "b": {5, 70, 60, 60}}},
		{"aspect ratio", `<div id=a style="width:40px;aspect-ratio:2"></div>`, map[string]Rect{"a": {0, 0, 40, 20}}},
		// CSS Sizing 4 defines fit-content(L) as min(max-content,
		// max(min-content, L)). With 5px glyphs, this text has 20px
		// min-content and 45px max-content widths.
		{"fit-content length", `<div id=a style="width:fit-content(30px);font:10px/1 sans-serif">aaaa bbbb</div>`, map[string]Rect{"a": {0, 0, 30, 20}}},
		{"fit-content table cell minimum", `<table style="width:0;border-spacing:0;font-size:0"><tr><td id=a style="padding:0;min-width:fit-content(120px)"><span style="display:inline-block;width:50px;height:10px"></span> <span style="display:inline-block;width:50px;height:10px"></span> <span style="display:inline-block;width:50px;height:10px"></span></td></tr></table>`, map[string]Rect{"a": {0, 0, 120, 20}}},
		// A definite width determines the ratio; the height limit does not
		// transfer back to that axis (CSS Sizing 4 §5.2).
		{"definite width determines ratio", `<div id=a style="width:50px;max-height:20px;aspect-ratio:2"></div>`, map[string]Rect{"a": {0, 0, 50, 20}}},
		{"auto block width transfers max height", `<div id=a style="width:auto;max-height:20px;aspect-ratio:2"></div>`, map[string]Rect{"a": {0, 0, 40, 20}}},
		{"intrinsic width transfers max height", `<div id=a style="width:max-content;max-height:20px;aspect-ratio:2"><span style="display:inline-block;width:100px;height:1px"></span></div>`, map[string]Rect{"a": {0, 0, 40, 20}}},
		{"shrink-to-fit width transfers max height", `<div id=a style="width:fit-content;max-height:20px;aspect-ratio:2"><span style="display:inline-block;width:100px;height:1px"></span></div>`, map[string]Rect{"a": {0, 0, 40, 20}}},
		{"transferred max is floored by min width", `<div id=a style="max-height:20px;min-width:80px;aspect-ratio:2"></div>`, map[string]Rect{"a": {0, 0, 80, 20}}},
		{"transferred min is capped by max width", `<div id=a style="min-height:40px;max-width:50px;aspect-ratio:2"></div>`, map[string]Rect{"a": {0, 0, 50, 40}}},
		{"border-box ratio transfer", `<div id=a style="box-sizing:border-box;width:auto;max-height:20px;padding:5px;border:5px solid;aspect-ratio:2"></div>`, map[string]Rect{"a": {0, 0, 40, 20}}},
		{"auto ratio uses content box for transfer", `<div id=a style="aspect-ratio:auto 2;max-height:20px;padding:5px;border:5px solid"></div>`, map[string]Rect{"a": {0, 0, 60, 40}}},
		// CSS Sizing 4 §3.1: stretch sizes the margin box to the
		// flex container's available main size, leaving 90px for the border box.
		{"stretch sizes flex main axis", `<div style="display:flex;width:100px"><div id=a style="width:stretch;margin:5px;padding:2px;border:3px solid"></div></div><div style="display:flex;width:100px"><div id=b style="width:0;min-width:stretch;margin:5px;padding:2px;border:3px solid"></div></div><div style="display:flex;width:100px"><div id=c style="width:500px;max-width:stretch;margin:5px;padding:2px;border:3px solid"></div></div><div style="display:flex;flex-direction:column;width:100px;height:100px"><div id=d style="height:stretch;margin:5px;padding:2px;border:3px solid"></div></div>`, map[string]Rect{"a": {5, 5, 90, 10}, "b": {5, 25, 90, 10}, "c": {5, 45, 90, 10}, "d": {5, 65, 90, 90}}},
		{"stretch sizes flex cross axis", `<div style="display:flex;width:100px;height:100px"><div id=a style="height:stretch;margin:5px;padding:2px;border:3px solid"></div></div><div style="display:flex;width:100px;height:100px"><div id=b style="min-height:stretch;margin:5px;padding:2px;border:3px solid"></div></div><div style="display:flex;width:100px;height:100px"><div id=c style="height:500px;max-height:stretch;margin:5px;padding:2px;border:3px solid"></div></div>`, map[string]Rect{"a": {5, 5, 10, 90}, "b": {5, 105, 10, 90}, "c": {5, 205, 10, 90}}},
		{"inline-block child height stretch", `<div style="display:inline-block;width:100px;height:100px"><div id=a style="display:inline-block;height:stretch;margin:5px;padding:2px;border:3px solid"></div></div>`, map[string]Rect{"a": {5, 5, 10, 90}}},
		{"inline-block class height stretch", `<style>.wrapper{display:inline-block}.test{display:inline-block;margin:5px;border:3px solid;padding:2px}.test.min-height{height:0}.test.max-height{height:500px}.height.stretch{height:stretch}.min-height.stretch{min-height:stretch}.max-height.stretch{max-height:stretch}</style><div class="wrapper" style="width:100px;height:100px"><div id=a class="test height stretch">X X</div><div id=b class="test min-height stretch">XXX XXX</div><div id=c class="test max-height stretch">XXXXX XXXXX</div></div>`, map[string]Rect{"a": {5, 5, 25, 90}, "b": {40, 5, 45, 90}, "c": {5, 105, 65, 90}}},
		// CSS Sizing 4 §5.2: transferred min/max heights adjust an
		// automatic replaced width using its preferred 2:1 ratio (WPT
		// replaced-element-043.html).
		{"replaced automatic ratio transfers height limits", `<canvas id=a width=15 height=15 style="display:block;aspect-ratio:2;min-height:10px"></canvas><canvas id=b width=15 height=15 style="display:block;aspect-ratio:2;max-height:5px"></canvas>`, map[string]Rect{"a": {0, 0, 20, 10}, "b": {0, 10, 10, 5}}},
		{"right to left", `<div dir=rtl><span id=a>ab</span> <span id=b>cd</span></div><div dir=rtl style="display:flex"><div id=c style="width:10px;height:1px"></div></div>`,
			map[string]Rect{"a": {175, 0, 10, 10}, "b": {190, 0, 10, 10}, "c": {190, 10, 10, 1}}},
		{"hebrew in a left to right line", `<div>ab <span id=a>&#x5d0;&#x5d1;</span> <span id=b>&#x5d2;</span> cd</div>`,
			map[string]Rect{"a": {25, 0, 10, 10}, "b": {15, 0, 5, 10}}},
	} {
		v, el := view(t, head+test.markup, Options{Width: 800, Height: 600, Measurer: fixed{}})
		for id, want := range test.want {
			got, err := v.BoundingClientRect(el(id))
			if err != nil {
				t.Fatalf("%s: %v", test.name, err)
			}
			if got != want {
				t.Errorf("%s: %s is %v, want %v", test.name, id, got, want)
			}
		}
	}
}

func TestInnerText(t *testing.T) {
	v, el := view(t, `<div id=a>  one <b>two</b>
	 <span style="display:none">no</span><div>three</div><p>four</p>five<br>six <span style="visibility:hidden">no</span></div>
	<table id=t><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>
	<div id=p style="white-space:pre">  x
  y</div><div id=u style="text-transform:capitalize">hello <i>wo</i>rld</div>
	<div id=h style="display:none">  raw  </div>
	<div id=c style="display:contents">in <b id=i> bold </b> out</div>
	<details id=d><summary>sum</summary>hidden</details><select id=s><option>x<option> y </select>`, Options{})
	for id, want := range map[string]string{
		"a": "one two\nthree\n\nfour\n\nfive\nsix ",
		"t": "a\tb\nc",
		"p": "  x\n  y",
		"u": "Hello World",
		"h": "  raw  ",
		"c": "in bold out",
		"i": "bold ",
		"d": "sum",
		"s": "x\ny",
	} {
		got, err := v.InnerText(el(id))
		if err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", id, got, err, want)
		}
	}
}

func TestStyleAndResolvedValues(t *testing.T) {
	sheets := map[string]string{
		"a.css":   `@import "b.css"; #a { width: 50% }`,
		"b.css":   `#a { height: 7px }`,
		"alt.css": `#a { height: 9px }`,
	}
	doc := parse(t, `<!DOCTYPE html><link rel=stylesheet href=a.css><link rel="alternate stylesheet" title=x href=alt.css>
	<style media="(min-width: 500px)">#a { margin-left: 3px }</style><style id=off>#a { top: 1px }</style>
	<style>#a::before { content: "hi"; display: block; height: 4px } #a:hover { color: red }</style>
	<body><div id=a style="padding: 2px"></div><div id=host></div>`)
	root, err := byID(doc, "host").AttachShadow("open")
	if err != nil {
		t.Fatal(err)
	}
	style, _ := doc.CreateElement("style")
	style.SetTextContent(":host { height: 11px } div { width: 13px }")
	inner, _ := doc.CreateElement("div")
	root.AppendChild(style)
	root.AppendChild(inner)

	v := NewView(doc, Options{Width: 800, Height: 600, URL: "https://x.test/", Load: func(base, ref string) (string, string, bool) {
		text, ok := sheets[ref]
		return "https://x.test/" + ref, text, ok
	}})
	a := byID(doc, "a")
	check := func(el *dom.Node, pseudo, name, want string) {
		t.Helper()
		got, err := v.ResolvedValue(el, pseudo, name)
		if err != nil || got != want {
			t.Errorf("%s%s %s: %q %v, want %q", el.Data, pseudo, name, got, err, want)
		}
	}
	check(a, "", "width", "392px") // half of the body's 784
	check(a, "", "height", "7px")
	check(a, "", "margin-left", "3px")
	check(a, "", "margin", "0px 0px 0px 3px")
	check(a, "", "padding-top", "2px")
	check(a, "::before", "height", "4px")
	check(a, "before", "content", `"hi"`)
	check(a, "", "display", "block")
	check(byID(doc, "host"), "", "height", "11px")
	check(inner, "", "width", "13px")
	v.SetViewport(400, 600)
	check(a, "", "margin-left", "0px")
	v.SetSheetDisabled(byID(doc, "off"), true)
	check(a, "", "top", "auto")
	sheets["b.css"] = `#a { height: 8px }`
	v.SheetsChanged()
	check(a, "", "height", "8px")

	// The view sees changes of the tree by itself.
	a.SetAttribute("style", "height: 20px")
	check(a, "", "height", "20px")
	a.Remove()
	check(a, "", "height", "")
}

func TestChanges(t *testing.T) {
	v, el := view(t, `<div id=a>x</div>`, Options{Measurer: fixed{}})
	height := func() float64 {
		r, err := v.BoundingClientRect(el("a"))
		if err != nil {
			t.Fatal(err)
		}
		return r.H
	}
	one := height()
	a := el("a")
	a.FirstChild.ReplaceData(0, 1, strings.Repeat("word ", 500))
	if two := height(); two <= one {
		t.Errorf("height %v after new text, was %v", two, one)
	}
}

func TestQueries(t *testing.T) {
	v, el := view(t, `<style>#s{width:100px;height:100px;overflow:auto;position:relative}</style>
	<div id=s><div id=in style="height:300px;width:50px"></div></div>
	<div id=under style="position:absolute;left:0;top:200px;width:50px;height:50px"></div>
	<div id=over style="position:absolute;left:0;top:200px;width:20px;height:20px;z-index:-1"></div>
	<div id=st style="position:sticky;top:5px;height:10px"></div><p id=p>text <a id=l href=#>link</a></p>
	<div style="height:2000px"></div>`, Options{Width: 800, Height: 600, Measurer: fixed{}})
	at := func(x, y float64, want string) {
		t.Helper()
		got, err := v.ElementFromPoint(x, y)
		if err != nil {
			t.Fatal(err)
		}
		id := ""
		if got != nil {
			id, _ = got.GetAttribute("id")
			if id == "" {
				id = got.Data
			}
		}
		if id != want {
			t.Errorf("at %v,%v: %q, want %q", x, y, id, want)
		}
	}
	at(10, 10, "in")
	at(60, 10, "s")
	at(10, 150, "body")
	at(10, 210, "under")
	at(-1, 0, "")
	// #in is 300 high in a box of 100.
	at(45, 130, "l")

	if _, h, _ := v.ScrollSize(el("s")); h != 300 {
		t.Errorf("scrollHeight %v", h)
	}
	if r, _ := v.ClientRect(el("s")); r != (Rect{0, 0, 100, 100}) {
		t.Errorf("client %v", r)
	}
	if p, _ := v.OffsetParent(el("in")); p != el("s") {
		t.Errorf("offsetParent %v", p)
	}
	v.SetElementScroll(el("s"), 0, 40)
	if r, _ := v.BoundingClientRect(el("in")); r.Y != -40 {
		t.Errorf("scrolled to %v", r)
	}
	if r, _ := v.OffsetRect(el("in")); r.Y != 0 {
		t.Errorf("offsetTop %v", r.Y)
	}
	if x, _ := v.Intersection(el("in"), nil, nil); !x.In || x.Ratio < 0.33 || x.Ratio > 0.34 {
		t.Errorf("intersection %v", x)
	}
	v.ScrollTo(0, 500)
	if r, _ := v.BoundingClientRect(el("st")); r.Y != 5 {
		t.Errorf("sticky at %v", r)
	}
	if x, _ := v.Intersection(el("s"), nil, nil); x.In {
		t.Error("scrolled away and intersecting")
	}
	if _, h, _ := v.ScrollSize(v.Document().FirstChild.NextSibling); h < 2100 {
		t.Errorf("page scrollHeight %v", h)
	}

	for id, want := range map[string]bool{"in": true, "p": true} {
		if ok, _ := v.CheckVisibility(el(id), VisibilityOptions{Opacity: true, Visibility: true}); ok != want {
			t.Errorf("visible %s: %v", id, ok)
		}
	}
	el("s").SetAttribute("style", "opacity:0; visibility:hidden")
	if ok, _ := v.CheckVisibility(el("in"), VisibilityOptions{}); !ok {
		t.Error("no options")
	}
	for _, o := range []VisibilityOptions{{Opacity: true}, {Visibility: true}} {
		if ok, _ := v.CheckVisibility(el("in"), o); ok {
			t.Errorf("visible with %+v", o)
		}
	}
	el("s").SetAttribute("style", "content-visibility:hidden")
	if ok, _ := v.CheckVisibility(el("in"), VisibilityOptions{}); ok {
		t.Error("visible in hidden content")
	}
}

// chain appends n nested elements to the body and returns the innermost.
func chain(t testing.TB, doc *dom.Document, tag, style string, n int) *dom.Node {
	t.Helper()
	p := doc.FirstChild
	for p.Type != dom.ElementNode {
		p = p.NextSibling
	}
	p = p.LastChild
	for range n {
		c, err := doc.CreateElement(tag)
		if err != nil {
			t.Fatal(err)
		}
		if style != "" {
			c.SetAttribute("style", style)
		}
		if err := p.AppendChild(c); err != nil {
			t.Fatal(err)
		}
		p = c
	}
	p.SetTextContent("deep")
	return p
}

// use asks a view everything about an element.
func use(t testing.TB, v *View, el *dom.Node) error {
	t.Helper()
	if _, err := v.BoundingClientRect(el); err != nil {
		return err
	}
	if _, err := v.InnerText(el); err != nil {
		return err
	}
	for _, name := range []string{"width", "top", "margin", "transform", "line-height"} {
		if _, err := v.ResolvedValue(el, "", name); err != nil {
			return err
		}
	}
	if _, err := v.ElementsFromPoint(5, 5); err != nil {
		return err
	}
	if _, _, err := v.ScrollSize(el); err != nil {
		return err
	}
	_, err := v.OffsetRect(el)
	return err
}

func TestDeepTrees(t *testing.T) {
	for _, style := range []string{"", "display:inline", "display:flex", "display:table", "display:contents",
		"position:absolute", "float:left", "display:inline-block", "display:table-cell", "position:relative;opacity:.5"} {
		doc := parse(t, `<body>`)
		deepest := chain(t, doc, "div", style, 5000)
		v := NewView(doc, Options{})
		body := byTag(doc, "body")
		if err := use(t, v, body); err != nil && !errors.Is(err, ErrTooMuchWork) {
			t.Errorf("%q: %v", style, err)
		}
		if ok, _ := v.Rendered(deepest); ok {
			t.Errorf("%q: an element %d deep has a box", style, 5000)
		}
	}
	// 100,000 levels, as scripts can build. Only the top is rendered.
	doc := parse(t, `<body>`)
	chain(t, doc, "span", "", 100_000)
	if _, err := NewView(doc, Options{}).InnerText(byTag(doc, "body")); err != nil {
		t.Error(err)
	}
}

func byTag(doc *dom.Document, tag string) *dom.Node {
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if n.Type == dom.ElementNode && n.Data == tag {
			return n
		}
	}
	return nil
}

// TestNesting checks that nested flex boxes and tables, which are measured
// before they are laid out, take work in proportion to their depth.
func TestNesting(t *testing.T) {
	for _, c := range []struct{ open, close string }{
		{`<div style="display:flex">`, `</div>`},
		{`<div style="display:flex;flex-direction:column">`, `</div>`},
		{`<div style="display:flex;flex-direction:column"><div style="display:flex">`, `</div></div>`},
		{`<table><tr><td>`, `</table>`},
		{`<div style="display:table;width:100%">`, `</div>`},
		{`<div style="float:left">`, `</div>`},
		{`<div style="display:inline-block">`, `</div>`},
		{`<div style="position:absolute">`, `</div>`},
		{`<div style="display:grid"><div style="display:flex"><table><tr><td>`, `</td></tr></table></div></div>`},
		{`<div style="display:grid"><div style="display:flex;align-items:baseline">`, `</div></div>`},
		{`<div style="display:grid;grid-template:subgrid / subgrid">`, `</div>`},
		{`<div style="display:grid;grid-template-rows:subgrid">`, `</div>`},
		{`<div style="display:grid;grid-template-columns:subgrid">`, `</div>`},
	} {
		work := func(depth int) int {
			doc := parse(t, "<body>"+strings.Repeat(c.open, depth)+"some text"+strings.Repeat(c.close, depth))
			v := NewView(doc, Options{})
			if err := v.boxes(); err != nil {
				t.Fatal(err)
			}
			l := v.newLayouter()
			if err := v.guard(&l.work, func() { l.layoutRoot(v.tree.root); l.place(v.tree.root) }); err != nil {
				t.Fatalf("%s at %d: %v", c.open, depth, err)
			}
			return l.n
		}
		depth := 20
		if strings.Contains(c.open, "display:grid") {
			depth = 6
		}
		a, b := work(depth), work(2*depth)
		if b > 5*a {
			t.Errorf("%s: %d steps at depth %d, %d at %d", c.open, a, depth, b, 2*depth)
		}
	}
}

// TestLargeFlatPages checks that work grows with the size of a page, not with
// its square.
func TestLargeFlatPages(t *testing.T) {
	for name, unit := range map[string]string{
		"blocks": `<div>x</div>`, "inline": `<span>word </span>`, "floats": `<div style="float:left;width:30px">x</div>`,
		"words": `word `, "long word": `x`, "cells": `<table><tr><td>a<td>b</table>`, "rows": `<tr><td>x`,
		"items": `<li>x</li>`, "flex": `<div style="display:flex"><div>a</div></div>`, "abs": `<div style="position:absolute">x</div>`,
		"newlines": `<br>`, "atomic": `<img width=3 height=3>`,
	} {
		work := func(n int) int {
			markup := "<body>" + strings.Repeat(unit, n)
			if name == "rows" {
				markup = "<table>" + strings.Repeat(unit, n)
			}
			v := NewView(parse(t, markup), Options{})
			if err := v.boxes(); err != nil {
				t.Fatal(err)
			}
			l := v.newLayouter()
			if err := v.guard(&l.work, func() { l.layoutRoot(v.tree.root); l.place(v.tree.root) }); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return l.n
		}
		a, b := work(1000), work(4000)
		if b > 8*a {
			t.Errorf("%s: %d steps for 1000, %d for 4000", name, a, b)
		}
	}
}

func TestLimitsAndCancel(t *testing.T) {
	doc := parse(t, "<body>"+strings.Repeat("<p>some words here</p>", 500))
	v := NewView(doc, Options{MaxWork: 100})
	body := byTag(doc, "body")
	if _, err := v.BoundingClientRect(body); !errors.Is(err, ErrTooMuchWork) {
		t.Errorf("work limit: %v", err)
	}
	if _, err := v.InnerText(body); !errors.Is(err, ErrTooMuchWork) {
		t.Errorf("work limit again: %v", err)
	}
	stop := errors.New("stop")
	cancel := true
	v = NewView(doc, Options{Check: func() error {
		if cancel {
			return stop
		}
		return nil
	}})
	if _, err := v.BoundingClientRect(body); !errors.Is(err, stop) {
		t.Errorf("cancel: %v", err)
	}
	// A cancelled layout is tried again.
	cancel = false
	if r, err := v.BoundingClientRect(body); err != nil || r.H == 0 {
		t.Errorf("after cancel: %v %v", r, err)
	}
}

// Matching selectors counts as work, so that it can be stopped too.
func TestSelectorWork(t *testing.T) {
	page := strings.Repeat("<div><i>x</i></div>", 1000)
	var css strings.Builder
	for i := range 300 {
		fmt.Fprintf(&css, ":has(.a%d ~ .b%d){color:red}", i, i)
	}
	for _, c := range []struct {
		css  string
		want error
	}{{"", nil}, {css.String(), ErrTooMuchWork}} {
		doc := parse(t, "<style>"+c.css+"</style>"+page)
		v := NewView(doc, Options{MaxWork: 100_000})
		if _, err := v.InnerText(byTag(doc, "body")); !errors.Is(err, c.want) {
			t.Errorf("%d bytes of rules: %v, want %v", len(c.css), err, c.want)
		}
	}
}

func TestHostileValues(t *testing.T) {
	big := "1" + strings.Repeat("0", 400)
	for _, style := range []string{
		"width:" + big + "px;height:" + big + "px;margin:" + big + "px", "width:-" + big + "px;margin:-" + big + "px",
		"width:calc(1px/0);height:calc(0px/0);padding:calc(-1px/0)", "font-size:" + big + "px", "line-height:" + big,
		"letter-spacing:-" + big + "px;word-spacing:" + big + "px", "transform:scale(" + big + ") rotate(" + big + "deg)",
		"transform:scale(0)", "z-index:" + big, "order:" + big, "flex:" + big + " " + big + " " + big + "px",
		"aspect-ratio:" + big + "/1;width:5px", "aspect-ratio:1/" + big, "tab-size:0;white-space:pre", "border-spacing:" + big + "px",
		"text-indent:-" + big + "px", "vertical-align:" + big + "px", "gap:" + big + "px", "width:0;height:0;font-size:0",
		"left:" + big + "%;position:absolute", "top:-" + big + "px;position:sticky", "border:" + big + "px solid",
	} {
		for _, display := range []string{"block", "flex", "table", "inline", "inline-block", "table-cell"} {
			v, el := view(t, fmt.Sprintf(`<div id=a style="display:%s;%s">a&#9;b <b>c</b><i style="display:flex">d</i><table><td colspan=%s rowspan=%s>e</table><img width=%s height=1></div>`, display, style, big, big, big), Options{})
			a := el("a")
			if err := use(t, v, a); err != nil {
				t.Errorf("%s %s: %v", display, style, err)
				continue
			}
			rects, _ := v.ClientRects(a)
			w, h, _ := v.ScrollSize(a)
			for _, r := range append(rects, Rect{0, 0, w, h}) {
				for _, x := range []float64{r.X, r.Y, r.W, r.H} {
					if x != x || x > 1e12 || x < -1e12 {
						t.Errorf("%s %s: %v", display, style, r)
					}
				}
			}
		}
	}
}

func FuzzLayout(f *testing.F) {
	f.Add(`<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(30px,1fr));grid-auto-flow:dense"><span style="grid-column:span 2">Hi</span>x</div>`)
	f.Add(`<div style="display:inline-grid;grid-template-areas:'a a'"><b style="grid-area:a">text</b></div>`)
	f.Add(`<div style="float:left">a<span style="position:absolute">b</span></div><table><caption>c<tr><td colspan=3 rowspan=0>d</table>`)
	f.Add(`<span>a<div>b</div>c</span><ul style="list-style-position:inside"><li>d<details><summary>e</details></ul><select><option>f</select>`)
	f.Add(`<div style="display:flex;flex-flow:column wrap-reverse;height:9px"><p style="display:table-row">g</p><br><wbr>&#x5d0; 1 &#x627;</div>`)
	f.Add(`<style>*::before{content:"x" attr(id) counter(list-item)}p{display:contents}</style><p dir=rtl><input type=submit><textarea>h</textarea>`)
	f.Add(`<table style="border-collapse:collapse"><col span=5><thead><tbody><tr><td style="display:table-row-group">i</table>`)
	f.Fuzz(func(t *testing.T, markup string) {
		if len(markup) > 4000 {
			return
		}
		doc := parse(t, markup)
		v := NewView(doc, Options{Width: 100, Height: 100, MaxWork: 300_000})
		body := byTag(doc, "body")
		if body == nil {
			return
		}
		if err := use(t, v, body); err != nil && !errors.Is(err, ErrTooMuchWork) {
			t.Error(err)
		}
		n := 0
		for el := body.Next(body); el != nil && n < 20; el = el.Next(body) {
			if el.Type == dom.ElementNode {
				n++
				if err := use(t, v, el); err != nil && !errors.Is(err, ErrTooMuchWork) {
					t.Error(err)
				}
			}
		}
	})
}

func TestSubgrid(t *testing.T) {
	v, el := view(t, `<div id=g style="display:grid;grid-template-columns:[first] auto [middle] auto;gap:10px;width:max-content">
		<div id=s style="display:grid;grid-template-columns:subgrid [a] [b] [c];grid-column:span 2;column-gap:20px;padding:5px">
			<div id=a style="grid-column:first;width:20px;height:15px"></div>
			<div id=b style="grid-column:middle;width:30px"></div>
		</div><div id=z style="grid-column:2"></div></div>`, Options{})
	check := func(id string, x, width float64) {
		t.Helper()
		r, err := v.BoundingClientRect(el(id))
		if err != nil || r.X != x || r.W != width {
			t.Fatalf("%s: got %v, %v, want x=%v width=%v", id, r, err, x, width)
		}
	}
	check("a", 5, 20)
	check("b", 45, 30)
	check("z", 40, 40)
	el("a").SetAttribute("style", "grid-column:a;width:50px;height:15px")
	check("z", 70, 40)
	if got, _ := v.ResolvedValue(el("s"), "", "grid-template-columns"); got != "subgrid [a] [b] [c]" {
		t.Error(got)
	}
	el("s").SetAttribute("style", "display:grid;grid-template-columns:subgrid repeat(auto-fill,[x]);grid-column:span 2")
	if got, _ := v.ResolvedValue(el("s"), "", "grid-template-columns"); got != "subgrid [x] [x] [x]" {
		t.Error(got)
	}
}

func TestSubgridPercentageGap(t *testing.T) {
	v, el := view(t, `<div id=g style="display:grid;row-gap:10%">
		<div style="display:grid;grid-row:span 2;grid-template-rows:subgrid;row-gap:0">
			<div style="height:40px"></div><div id=b style="height:40px"></div>
		</div></div>`, Options{})
	if got, err := v.ResolvedValue(el("g"), "", "grid-template-rows"); err != nil || got != "36px 36px" {
		t.Errorf("rows = %q, %v", got, err)
	}
	if r, err := v.BoundingClientRect(el("b")); err != nil || r.Y != 40 {
		t.Errorf("second row = %v, %v", r, err)
	}
}

func TestGridTracks(t *testing.T) {
	v, el := view(t, `<div id=g style="display:grid;width:220px;grid-template-columns:[a] repeat(auto-fit,minmax(60px,1fr)) [z];grid-auto-rows:20px;gap:10px"><div id=a></div><div id=b></div></div>`, Options{})
	check := func(name, want string) {
		t.Helper()
		got, err := v.ResolvedValue(el("g"), "", name)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, want)
		}
	}
	check("grid-template-columns", "[a] 105px 105px 0px [z]")
	check("grid-template-rows", "20px")
	el("b").SetAttribute("style", "grid-row:2;grid-column:1")
	check("grid-template-columns", "[a] 220px 0px 0px [z]")
	check("grid-template-rows", "20px 20px")
}

func TestGridOrder(t *testing.T) {
	v, el := view(t, `<div id=g style="display:grid;grid-template:40px / 50px"><span id=a style="grid-area:1 / 1;order:1">A</span><span id=b style="grid-area:1 / 1">B</span></div>`, Options{})
	if got, err := v.InnerText(el("g")); err != nil || got != "A\nB" {
		t.Errorf("innerText = %q, %v", got, err)
	}
	if got, err := v.ElementFromPoint(40, 30); err != nil || got != el("a") {
		t.Error("order did not affect hit testing")
	}
	el("b").SetAttribute("style", "grid-area:1 / 1;order:2")
	if got, err := v.ElementFromPoint(40, 30); err != nil || got != el("b") {
		t.Error("order change did not affect hit testing")
	}
}

func TestGridWork(t *testing.T) {
	for _, css := range []string{"grid-template-columns:repeat(1000000,1px)", "grid-column:1000000", "grid-row:span 1000000", "grid-auto-flow:dense"} {
		markup := `<div id=g style="display:grid;` + css + `"><div style="` + css + `"></div></div>`
		if css == "grid-auto-flow:dense" {
			markup = `<div id=g style="display:grid;grid-auto-flow:dense;grid-template-columns:repeat(20,1px)">` + strings.Repeat("<div></div>", 100) + "</div>"
		}
		v, el := view(t, markup, Options{MaxWork: 2000})
		if _, err := v.BoundingClientRect(el("g")); !errors.Is(err, ErrTooMuchWork) {
			t.Errorf("%s: %v", css, err)
		}
	}
}
