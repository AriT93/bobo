package web

import (
	"strconv"
	"testing"

	"github.com/AriT93/bobo/engine/js"
)

func TestCSSOM(t *testing.T) {
	check(t, laidOut, `<!DOCTYPE html><style id=s title=main media="screen">
@namespace svg url(http://www.w3.org/2000/svg); @font-face { font-family: f; src: url(a) }
#a { width: 10px; color: red } @media (min-width: 1px) { #a { height: 5px } } @supports (color: red) { b { top: 0 } }
@keyframes k { from { top: 0 } 50% { top: 1px } } @layer x, y; @layer z { i { left: 0 } } @property --p { syntax: "*"; inherits: true }
.n { color: blue; & b { top: 1px } left: 0 }</style><div id=a></div>`,
		`var S = document.styleSheets, s0 = S[0]; [S.length, s0 === s.sheet, s0.ownerNode === s, s0.title, s0.media.mediaText, s0.href, s0.type, s0 instanceof CSSStyleSheet].join()`, "1,true,true,main,screen,,text/css,true",
		`[...s0.cssRules].map(r => r.constructor.name.slice(3, -4) + r.type).join()`, "Namespace10,FontFace5,Style1,Media4,Supports12,Keyframes7,LayerStatement0,LayerBlock0,Property0,Style1",
		`s0.cssRules[2].cssText + s0.cssRules[3].cssText + s0.cssRules[9].cssText`, "#a { width: 10px; color: red; }@media (min-width: 1px) {\n  #a { height: 5px; }\n}.n {\n  color: blue;\n  & b { top: 1px; }\n  left: 0px;\n}",
		`s0.cssRules[1].cssText + s0.cssRules[5].cssText + s0.cssRules[6].cssText + s0.cssRules[8].cssText`, "@font-face { font-family: f; src: url(a); }@keyframes k {\n  0% { top: 0px; }\n  50% { top: 1px; }\n}@layer x, y;@property --p { syntax: \"*\"; inherits: true; }",
		`var r = s0.cssRules[2]; [r === s0.cssRules[2], r.parentStyleSheet === s0, r.parentRule, r.selectorText, r.style.width, r.style === r.style].join()`, "true,true,,#a,10px,true",
		`r.style.width = "20px"; [a.offsetWidth, r.style.length].join()`, "20,2",
		`r.style = "width: 21px"; [a.offsetWidth, r.cssText].join()`, "21,#a { width: 21px; }",
		`r.selectorText = "#b"; var w = a.offsetWidth; r.selectorText = "::nope(("; r.selectorText = "#a"; [w > 100, a.offsetWidth].join()`, "true,21",
		`var m = s0.cssRules[3]; m.media.mediaText = "print"; [m.conditionText, m.matches, a.offsetHeight].join()`, "print,false,0",
		`m.media.appendMedium("screen"); m.media.deleteMedium("print"); [m.media.length, m.media[0], m.matches, a.offsetHeight].join()`, "1,screen,true,5",
		`m.insertRule("#a { height: 7px }", 1); [a.offsetHeight, m.cssRules.length, m.cssRules[1].parentRule === m].join()`, "7,2,true",
		`var q = m.cssRules[1]; m.deleteRule(1); [a.offsetHeight, q.parentRule, q.parentStyleSheet, q.cssText].join()`, "5,,,#a { height: 7px; }",
		`s0.insertRule("#a { width: 30px }", s0.cssRules.length) + " " + a.offsetWidth`, "10 30",
		`try { s0.insertRule("#a { width: 31px }") } catch (e) { e.name }`, "HierarchyRequestError",
	)
}

func TestCSSOMErrors(t *testing.T) {
	name := func(s string) string { return `try { ` + s + `; "none" } catch (e) { e.name }` }
	check(t, laidOut, `<!DOCTYPE html><style id=s>@import "x" supports(x: y); a { } b { }</style><div id=a>`,
		`var c = new CSSStyleSheet(), s0 = s.sheet`, "undefined",
		name(`s0.insertRule("a {", 9)`), "IndexSizeError",
		name(`s0.insertRule("a: b", 1)`), "SyntaxError",
		name(`s0.insertRule("a { } b { }", 1)`), "SyntaxError",
		name(`s0.insertRule("@nope { }", 1)`), "SyntaxError",
		name(`s0.insertRule("a { }", 0)`), "HierarchyRequestError",
		name(`s0.insertRule("@import 'y'", 3)`), "HierarchyRequestError",
		name(`s0.insertRule("@namespace 'y'", 1)`), "InvalidStateError",
		name(`s0.deleteRule(3)`), "IndexSizeError",
		name(`c.insertRule("@import 'y'")`), "SyntaxError",
		name(`s0.replaceSync("")`), "NotAllowedError",
		name(`document.adoptedStyleSheets = [s0]`), "NotAllowedError",
		name(`document.adoptedStyleSheets = [1]`), "TypeError",
		name(`document.adoptedStyleSheets.push({})`), "TypeError",
		`document.adoptedStyleSheets.length`, "0",
		`c.insertRule("a { & b { } }"); let r = c.cssRules[0].cssRules[0]; for (let i = 0; ; i++) try { r.insertRule("& b { }"); r = r.cssRules[0] } catch (e) { [e.name, i > 10].join() + a.offsetWidth; break }`, "HierarchyRequestError,true784")
}

func TestAdoptedSheets(t *testing.T) {
	check(t, laidOut, `<!DOCTYPE html><style>#a { width: 1px }</style><div id=a></div><div id=h></div>`,
		`var c = new CSSStyleSheet({media: "screen"}), d = new CSSStyleSheet(); c.replaceSync("@import 'x'; #a, p { width: 10px }"); d.replace("#a { width: 20px }").then(x => log(x === d)); c.cssRules.length`, "1",
		`var l = document.adoptedStyleSheets; document.adoptedStyleSheets = [c]; [a.offsetWidth, l === document.adoptedStyleSheets, l.length, Array.isArray(l), l[0] === c].join()`, "10,true,1,true,true",
		`l.push(d); [a.offsetWidth, l.length].join()`, "20,2",
		`d.disabled = true; a.offsetWidth`, "10",
		`d.disabled = false; l.pop() === d && a.offsetWidth`, "10",
		`c.insertRule("#a { width: 11px }", 1); a.offsetWidth`, "11",
		`c.cssRules[1].style.width = "12px"; a.offsetWidth`, "12",
		`l.length = 0; a.offsetWidth`, "1",
		`var r = h.attachShadow({mode: "open"}); r.innerHTML = "<p>x</p>"; r.adoptedStyleSheets = [c]; r.firstChild.offsetWidth`, "10",
		`let k = h; k.remove(); document.body.append(k); r.firstChild.offsetWidth`, "10",
		`[document.styleSheets.length, r.styleSheets.length].join()`, "1,0",
		`r.innerHTML = "<style>p { width: 9px }</style><p>x</p>"; [r.styleSheets.length, r.lastChild.offsetWidth].join()`, "1,10",
		`r.adoptedStyleSheets = []; r.lastChild.offsetWidth`, "9")
}

// TestCSSInJS is what frameworks do: an empty element, then rules one by one.
func TestCSSInJS(t *testing.T) {
	check(t, laidOut, `<!DOCTYPE html><div id=a class=c1999></div>`,
		`var e = document.createElement("style"); e.appendChild(document.createTextNode("")); document.head.appendChild(e);
		 for (let i = 0; i < 2000; i++) e.sheet.insertRule(".c" + i + "{width:" + i / 4 + "px}", e.sheet.cssRules.length);
		 [e.sheet.cssRules.length, getComputedStyle(a).width, e.textContent].join()`, "2000,499.75px,",
		`e.sheet.insertRule("#a{width:5px}", 2000); [a.offsetWidth, document.styleSheets[0] === e.sheet].join()`, "5,true")
}

func BenchmarkInsertRule(b *testing.B) {
	p := open(b, nil, `<!DOCTYPE html><style id=s></style><p id=a>a</p>`, laidOut).settle()
	b.ReportAllocs()
	done := make(chan error)
	b.ResetTimer()
	p.Loop.Post(js.SourceUser, func() error {
		_, err := p.Realm.Eval("bench", `for (let i = 0; i < `+strconv.Itoa(b.N)+`; i++) s.sheet.insertRule(".c" + i + " { color: red; margin: 1px }", i)`)
		done <- err
		return nil
	})
	if err := <-done; err != nil {
		b.Fatal(err)
	}
}
