package style

import (
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/css/internal/csstest"
	"github.com/AriT93/bobo/engine/css/sheet"
)

// page builds a document and an engine with its <style> contents.
func page(src string, o Options) (*csstest.Node, *Engine) {
	doc := csstest.Parse(src)
	e := New(o)
	var walk func(n *csstest.Node)
	walk = func(n *csstest.Node) {
		for c := n.FirstElement(); c != nil; c = c.NextElement() {
			x := c.(*csstest.Node)
			if x.Name == "style" {
				host := x.ShadowHost()
				e.AddSheet(sheet.Parse(x.Text, sheet.Options{Quirks: o.Quirks}), Author, host, "", "")
				continue
			}
			if s := x.Shadow(); s != nil {
				walk(s)
			}
			walk(x)
		}
	}
	walk(doc)
	return doc, e
}

type want struct{ id, prop, value string }

func run(t *testing.T, name, src string, o Options, wants []want) {
	t.Helper()
	doc, e := page(src, o)
	for _, w := range wants {
		id, pseudo, _ := strings.Cut(w.id, "::")
		el := doc.Find(id)
		if el == nil {
			t.Fatalf("%s: no element %q", name, id)
		}
		c := e.Style(el)
		if pseudo != "" {
			c = e.PseudoStyle(el, "::"+pseudo)
		}
		if got := c.Get(w.prop); got != w.value {
			t.Errorf("%s: %s %s = %q, want %q", name, w.id, w.prop, got, w.value)
		}
	}
}

func TestCascade(t *testing.T) {
	tests := []struct {
		name, src string
		want      []want
	}{
		{"specificity and order", `<style>p { color: red } #a { color: blue } p { color: lime; top: 1px; top: 2px }</style><p id=a>x<p id=b>y`,
			[]want{{"a", "color", "rgb(0, 0, 255)"}, {"b", "color", "rgb(0, 255, 0)"}, {"b", "top", "2px"}}},
		{"importance and inline", `<style>p { color: red !important; width: 1px }</style><p id=a style="color: blue; width: 2px">`,
			[]want{{"a", "color", "rgb(255, 0, 0)"}, {"a", "width", "2px"}}},
		{"layers", `<style>@layer a, b; @layer b { p { color: red; width: 1px !important } } @layer a { p#x { color: blue; width: 2px !important } } p { height: 1px } @layer b { p { height: 2px } }</style><p id=x>`,
			[]want{{"x", "color", "rgb(255, 0, 0)"}, {"x", "width", "2px"}, {"x", "height", "1px"}}},
		{"inheritance", `<style>div { color: red; border: 1px solid; margin: 4px } p { margin: inherit; color: initial } span { all: unset }</style><div id=d><p id=a><b id=b></b></p><span id=s></span></div>`,
			[]want{{"a", "margin", "4px"}, {"a", "color", "rgb(0, 0, 0)"}, {"b", "color", "rgb(0, 0, 0)"}, {"b", "margin-top", "0px"},
				{"d", "border-top-color", "rgb(255, 0, 0)"}, {"s", "color", "rgb(255, 0, 0)"}, {"s", "display", "inline"}}},
		{"revert-layer", `<style>@layer a { p { color: red } } @layer b { p { color: revert-layer } } div { display: revert } </style><p id=a></p><div id=d></div>`,
			[]want{{"a", "color", "rgb(255, 0, 0)"}, {"d", "display", "block"}}},
		{"variables", `<style>:root { --c: red; --d: var(--c) } p { color: var(--d); width: var(--nope, 3px); margin: var(--m); --m: 1px 2px }
			b { --x: var(--y); --y: var(--x, 1px); width: var(--x, 7px) } i { color: var(--nope) } s { --c: inherit; color: var(--c) }</style><p id=a></p><b id=b></b><i id=i></i><s id=s></s>`,
			[]want{{"a", "color", "rgb(255, 0, 0)"}, {"a", "width", "3px"}, {"a", "margin", "1px 2px"}, {"a", "--d", "red"},
				{"b", "--x", ""}, {"b", "--y", ""}, {"b", "width", "7px"}, {"i", "color", "rgb(0, 0, 0)"}, {"s", "color", "rgb(255, 0, 0)"}}},
		{"units", `<style>html { font-size: 20px } div { font-size: 2em; width: 2em; height: 2rem; margin-left: calc(10px + 1em); padding-left: 10vw; line-height: 1.5; top: calc(100% - 1in); min-width: max(1px, 2ex) }</style><div id=d><p id=p style="font-size: 50%"></p></div>`,
			[]want{{"d", "font-size", "40px"}, {"d", "width", "80px"}, {"d", "height", "40px"}, {"d", "margin-left", "50px"},
				{"d", "padding-left", "102.4px"}, {"d", "line-height", "1.5"}, {"d", "top", "calc(100% - 96px)"}, {"d", "min-width", "40px"}, {"p", "font-size", "20px"}}},
		{"logical", `<style>p { margin-inline-start: 5px; margin-left: 1px } div { direction: rtl; margin-left: 1px; margin-inline-end: 5px; inline-size: 7px } s { writing-mode: vertical-rl; margin-block-start: 3px }</style><p id=a></p><div id=d></div><s id=s></s>`,
			[]want{{"a", "margin-left", "1px"}, {"d", "margin-left", "5px"}, {"d", "width", "7px"}, {"d", "margin-inline-end", "5px"}, {"s", "margin-right", "3px"}}},
		{"media and supports", `<style>@media (max-width: 100px) { p { color: red } } @media screen { @supports (display: grid) { p { width: 1px } } }</style><p id=a>`,
			[]want{{"a", "color", "rgb(0, 0, 0)"}, {"a", "width", "1px"}}},
		{"nesting and scope", `<style>.a { color: red; .b { width: 1px } &:hover { color: blue } } @scope (.c) to (.d) { p { height: 1px } :scope { width: 3px } }</style>
			<div class=a id=a><p class=b id=b></p></div><div class=c id=c><p id=in></p><div class=d><p id=out></p></div></div>`,
			[]want{{"b", "width", "1px"}, {"a", "color", "rgb(255, 0, 0)"}, {"c", "width", "3px"}, {"in", "height", "1px"}, {"out", "height", "auto"}}},
		{"pseudo", `<style>p::before { content: "x" attr(title); color: red } p { display: flex }</style><p id=a>`,
			[]want{{"a::before", "content", `"x" attr(title)`}, {"a::before", "display", "block"}, {"a", "content", "normal"}}},
		{"blockify", `<style>span { float: left } i { position: absolute; float: right } div { display: flex } b { overflow-x: hidden }</style><span id=s></span><i id=i></i><div><em id=e></em></div><b id=b></b>`,
			[]want{{"s", "display", "block"}, {"i", "float", "none"}, {"i", "display", "block"}, {"e", "display", "block"}, {"b", "overflow", "hidden auto"}}},
		{"shadow", `<style>x-a { color: red } p { width: 9px } x-a::part(t) { height: 2px }</style><x-a id=h><template shadowrootmode=open><style>:host { color: blue; width: 4px } p { height: 1px } ::slotted(b) { width: 5px }</style><p id=in part=t></p><slot></slot></template><b id=s></b></x-a>`,
			[]want{{"h", "color", "rgb(255, 0, 0)"}, {"h", "width", "4px"}, {"in", "width", "auto"}, {"in", "height", "2px"}, {"s", "width", "5px"}, {"in", "color", "rgb(255, 0, 0)"}}},
		{"registered", `<style>@property --l { syntax: "<length>"; inherits: false; initial-value: 4px } div { --l: 2em; font-size: 10px } </style><div id=d><p id=p></p></div>`,
			[]want{{"d", "--l", "20px"}, {"p", "--l", "4px"}}},
		{"shorthands", `<style>p { font: italic bold 12px/2 serif; background: url(a.png) no-repeat red; flex: 2; border-radius: 1px 2px }</style><p id=a>`,
			[]want{{"a", "font", "italic 700 12px / 2 serif"}, {"a", "background-color", "rgb(255, 0, 0)"}, {"a", "flex", "2 1 0%"}, {"a", "border-radius", "1px 2px"}, {"a", "border-top-width", "0px"}}},
	}
	for _, test := range tests {
		run(t, test.name, test.src, Options{}, test.want)
	}
}

// Hostile input must finish and must not use unbounded memory.
func TestHostile(t *testing.T) {
	var b strings.Builder
	b.WriteString("<style>p { --v0: xxxxxxxxxx;")
	for i := 1; i < 40; i++ {
		b.WriteString(strings.ReplaceAll(strings.ReplaceAll("--vI: var(--vP) var(--vP);", "I", itoa(i)), "P", itoa(i-1)))
	}
	b.WriteString("width: var(--v39); color: var(--v39, red);")
	for i := range 3000 {
		b.WriteString("--c" + itoa(i) + ": var(--c" + itoa(i+1) + ");")
	}
	b.WriteString("--c3000: var(--c0); height: calc(" + strings.Repeat("(", 200) + "1px" + strings.Repeat(")", 200) + ");")
	b.WriteString("}</style><p id=a>")
	b.WriteString(strings.Repeat("<div>", 400) + "<i id=deep>")
	run(t, "hostile", b.String(), Options{}, []want{{"a", "width", "auto"}, {"a", "--v39", ""}, {"a", "--c0", ""}, {"deep", "color", "rgb(0, 0, 0)"}})
}

func itoa(i int) string {
	const d = "0123456789"
	if i < 10 {
		return d[i : i+1]
	}
	return itoa(i/10) + d[i%10:i%10+1]
}

func TestUserAgent(t *testing.T) {
	run(t, "ua", `<p hidden id=h>x</p><div hidden=until-found id=u></div><details><summary id=sum>s</summary><p id=closed></p></details>
		<h1 id=one></h1><b id=b></b><table border=2 cellpadding=5 bgcolor=ff0000 width=50% id=t><tr><td id=td nowrap align=center>x</td></tr></table>
		<font size="+2" color="blue" id=f></font><pre id=pre></pre><ul><li><ul><li id=li></li></ul></li></ul><dialog id=dg></dialog>
		<input type=hidden id=in style="display: block"><a href=x id=link>l</a><head></head><img width=30 height=20 id=img><slot id=slot></slot>`,
		Options{}, []want{
			{"h", "display", "none"}, {"u", "content-visibility", "hidden"}, {"u", "display", "block"},
			{"sum", "display", "list-item"}, {"closed", "display", "none"},
			{"one", "font-size", "32px"}, {"one", "margin-top", "21.44px"}, {"one", "font-weight", "700"}, {"b", "font-weight", "700"},
			{"t", "background-color", "rgb(255, 0, 0)"}, {"t", "width", "50%"}, {"t", "border-top-width", "2px"}, {"t", "display", "table"},
			{"td", "padding", "5px"}, {"td", "white-space", "nowrap"}, {"td", "text-align", "-webkit-center"}, {"td", "border-top-style", "inset"},
			{"f", "font-size", "24px"}, {"f", "color", "rgb(0, 0, 255)"}, {"pre", "white-space", "pre"}, {"pre", "font-family", "monospace"},
			{"li", "list-style-type", "circle"}, {"dg", "display", "none"}, {"in", "display", "none"},
			{"link", "color", "rgb(0, 0, 238)"}, {"link", "text-decoration-line", "underline"},
			{"img", "width", "30px"}, {"img", "aspect-ratio", "auto 30 / 20"}, {"slot", "display", "contents"},
		})
}

func TestQuirks(t *testing.T) {
	src := `<style>div { width: 10; color: ff0000 } .Big { height: 1px }</style><div id=d class=big></div>`
	run(t, "standards", src, Options{}, []want{{"d", "width", "auto"}, {"d", "color", "rgb(0, 0, 0)"}, {"d", "height", "auto"}})
	run(t, "quirks", src, Options{Quirks: true}, []want{{"d", "width", "10px"}, {"d", "color", "rgb(255, 0, 0)"}, {"d", "height", "1px"}})
}
