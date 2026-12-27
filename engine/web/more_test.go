package web

import (
	"bytes"
	"os"
	"regexp"
	"testing"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/webidl"
)

func TestSelection(t *testing.T) {
	check(t, options_{stress: true}, `<p id=a>one</p><p id=b>two</p>`,
		`let s = getSelection(); let a = document.getElementById("a").firstChild, b = document.getElementById("b").firstChild; s === document.getSelection() && s.type`, "None",
		`s.setBaseAndExtent(b, 2, a, 1); [s.direction, s.anchorNode === b, s.focusOffset, s.toString()].join()`, "backward,true,1,netw",
		`let r = s.getRangeAt(0); r.mark = 1; r = null; s.getRangeAt(0).mark`, "1",
		`[s.containsNode(a), s.containsNode(a, true)].join()`, "false,true",
		`s.collapse(a, 2); [s.type, s.isCollapsed, s.anchorOffset].join()`, "Caret,true,2",
		`s.extend(b, 1); s.deleteFromDocument(); document.body.textContent`, "onwo",
		`try { s.getRangeAt(1) } catch (e) { e.name }`, "IndexSizeError",
		`s.removeAllRanges(); s.rangeCount`, "0",
		`try { s.extend(b, 0) } catch (e) { e.name }`, "InvalidStateError",
		`document.implementation.createHTMLDocument("").getSelection()`, "null")
}

func TestMoveBefore(t *testing.T) {
	check(t, options_{}, `<div id=a><x-m></x-m><x-o></x-o></div><div id=b><i></i></div>`,
		`let log = []; let a = document.getElementById("a"), b = document.getElementById("b");
		customElements.define("x-m", class extends HTMLElement { connectedMoveCallback() { log.push("move") } connectedCallback() { log.push("in") } });
		customElements.define("x-o", class extends HTMLElement { connectedCallback() { log.push("+") } disconnectedCallback() { log.push("-") } });
		log.length = 0; new MutationObserver(l => log.push(l.length)).observe(document, {childList: true, subtree: true});
		b.moveBefore(a.firstChild, b.firstChild); b.moveBefore(a.firstChild, null); [log.join(), b.innerHTML].join(" ")`, "move,-,+ <x-m></x-m><i></i><x-o></x-o>",
		`log.join()`, "move,-,+,4",
		`try { b.moveBefore(document.createElement("p"), null) } catch (e) { e.name }`, "HierarchyRequestError",
		`try { b.firstChild.moveBefore(b, null) } catch (e) { e.name }`, "HierarchyRequestError")
}

func TestInnerTextSetter(t *testing.T) {
	check(t, options_{}, `<p>a<b>x</b>c</p>`,
		`let p = document.querySelector("p"); p.firstElementChild.outerText = "1\n2"; p.innerHTML + p.childNodes.length`, "a1<br>2c3",
		`p.innerText = "a\r\nb"; p.innerHTML`, "a<br>b",
		`p.innerText = ""; p.childNodes.length`, "0",
		`try { document.createElement("p").outerText = "" } catch (e) { e.name }`, "NoModificationAllowedError")
}

// TestModuleFailure throws an error of a module in a later task.
func TestModuleFailure(t *testing.T) {
	h := &host{files: map[string]string{"https://a.test/dir/bad.js": "export {"}}
	p := open(t, h, `<script>onerror = (m, f, l, c, e) => { log(e.name); return true }</script>
<script type=module src=bad.js></script><script type=module>import "./bad.js"</script>
<script type=module>log(import.meta.resolve("./x.js"))</script>`, options_{stress: true}).settle()
	if got := p.h.take(); got != "SyntaxError\nSyntaxError\nhttps://a.test/dir/x.js" {
		t.Error(got)
	}
}

// fakeLayout has a box of its own for each element.
type fakeLayout struct {
	noLayout
	x, y float64
}

func (*fakeLayout) Environment() sheet.Environment {
	env := sheet.DefaultEnvironment()
	env.Width, env.Height = 400, 300
	return env
}
func (*fakeLayout) ResolvedValue(el *dom.Node, pseudo, name string) (string, error) {
	return el.Data + pseudo + " " + name, nil
}
func (*fakeLayout) BoundingClientRect(*dom.Node) (Rect, error) {
	return Rect{X: 1, Y: 2, W: 3, H: 4}, nil
}
func (*fakeLayout) OffsetRect(*dom.Node) (Rect, error)                  { return Rect{X: 5, Y: 6, W: 7.6, H: 8}, nil }
func (*fakeLayout) InnerText(*dom.Node) (string, error)                 { return "text", nil }
func (l *fakeLayout) Scroll() (x, y float64)                            { return l.x, l.y }
func (l *fakeLayout) ScrollTo(x, y float64)                             { l.x, l.y = x, y }
func (*fakeLayout) Intersection(_, _ *dom.Node, _ func(Rect) Rect) (layout.Crossing, error) {
	return layout.Crossing{}, nil
}
func (*fakeLayout) Size(*dom.Node) (w, h float64, content Rect, err error) { return }

func TestLayout(t *testing.T) {
	o := options_{layout: func(LayoutContext) Layout { return &fakeLayout{} }}
	check(t, o, `<p>x</p>`,
		`let p = document.querySelector("p"), s = getComputedStyle(p, "::before"); s.color`, "p::before color",
		`try { s.color = "red" } catch (e) { e.name }`, "NoModificationAllowedError",
		`s.length > 100 && s.item(0) !== ""`, "true",
		`let r = p.getBoundingClientRect(); [r.left, r.bottom, p.offsetWidth, p.innerText, innerWidth, matchMedia("(max-width: 400px)").matches].join()`, "1,6,8,text,400,true",
		`scrollTo(1, 2); scrollBy({top: 5}); [scrollX, pageYOffset, document.scrollingElement.scrollTop].join()`, "1,7,7",
		`let q = document.implementation.createHTMLDocument("").body; [q.offsetWidth, getComputedStyle(q).color === "", q.innerText === ""].join()`, "0,true,true",
		`new IntersectionObserver(l => { p.title = l[0].isIntersecting }).observe(p)`, "undefined")
}

// TestGenerated checks that the generated files are those of go generate.
func TestGenerated(t *testing.T) {
	src, err := os.ReadFile("web.go")
	if err != nil {
		t.Fatal(err)
	}
	var defs []*webidl.Definition
	for _, name := range regexp.MustCompile(`idl/\w+\.idl`).FindAllString(string(src), -1) {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		d, err := webidl.Parse(name, string(b))
		if err != nil {
			t.Fatal(err)
		}
		defs = append(defs, d...)
	}
	out, err := webidl.Generate(defs, webidl.Config{Package: "binding", Types: "github.com/AriT93/bobo/engine/web/api"})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{"api/api.go": out.Types, "binding/binding.go": out.Bindings} {
		b, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), want) {
			t.Error("run go generate ./engine/web")
		}
	}
}
