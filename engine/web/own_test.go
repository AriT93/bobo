package web

import (
	"runtime"
	"testing"
	"weak"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
)

// These tests collect garbage at every poll of the engine, so that an object
// that nothing holds goes at once.

func TestIdentity(t *testing.T) {
	check(t, options_{stress: true}, `<!DOCTYPE html><div id=d title=x><template id=tm><p><b></b></p></template><i>text</i></div><form id=f name=ff><input></form>`,
		`for (let k of ["document", "document.documentElement", "document.body", "document.head", "d", "d.firstChild.content", "d.firstChild.content.firstChild",
			"d.attributes", "d.classList", "d.childNodes", "d.children", "d.style", "d.dataset", "d.attributes[0]", "f.elements", "document.implementation",
			"window.location", "history", "navigator", "customElements", "localStorage", "performance", "document.all"])
			if (eval(k) !== eval(k)) log(k, "has no identity")`, "undefined",
		// An expando in every kind of subtree.
		`d.x = {n: 1}; d.lastChild.firstChild.x = {n: 2}; tm.content.firstChild.firstChild.x = {n: 3}; d.attributes[0].x = {n: 4}; d.childNodes.x = {n: 5};
			let s = document.createElement("div").attachShadow({mode: "open"}); s.innerHTML = "<u></u>"; s.firstChild.x = {n: 6}; globalThis.host = s.host; s = null;
			let far = document.createElement("div"); far.innerHTML = "<a><b><c></c></b></a>"; far.x = {n: 7}; globalThis.leaf = far.querySelector("c"); far = null; 0`, "0",
		`[d.x.n, d.lastChild.firstChild.x.n, tm.content.firstChild.firstChild.x.n, d.attributes[0].x.n, d.childNodes.x.n, host.shadowRoot.firstChild.x.n, leaf.parentNode.parentNode.parentNode.x.n].join()`, "1,2,3,4,5,6,7",
		`leaf.remove(); leaf.x = 1; let q = leaf; leaf = undefined; q.x + q.localName`, "1c",
		`tm.content.firstChild.x = 9; let c = tm.content; tm.remove(); c.host === undefined && c.firstChild.x`, "9",
	)
}

func TestListenersKeep(t *testing.T) {
	p := open(t, nil, `<div id=d></div>`, options_{stress: true}).settle()
	p.eval(`(() => {
		let secret = {n: 0};
		d.addEventListener("x", e => log(e.detail.a, ++secret.n));
		d.onclick = function(e) { log(this === d, e.type, ++secret.n) };
		d.setAttribute("onfocus", "log('attr', event.type)");
		new MutationObserver((r, o) => { log(r.length, r[0].target === d, r[0].type); o.disconnect() }).observe(d, {childList: true, subtree: true});
		let c = new AbortController; d.addEventListener("y", () => log("y"), {signal: c.signal}); d.c = c;
		globalThis.it = document.createNodeIterator(d, NodeFilter.SHOW_ELEMENT, {acceptNode(n) { log("filter", n.localName); return 1 }});
		globalThis.rg = document.createRange(); rg.selectNodeContents(d); rg.x = {n: 1};
	})()`)
	p.eval(`d.dispatchEvent(new CustomEvent("x", {detail: {a: 1}})); d.click(); d.dispatchEvent(new Event("focus")); d.innerHTML = "<a></a>"; 0`)
	p.settle()
	p.eval(`d.dispatchEvent(new Event("y")); d.c.abort(); d.dispatchEvent(new Event("y")); it.nextNode(); it.nextNode(); log(rg.x.n, rg.startContainer.id)`)
	if got, want := p.h.take(), "1 1\ntrue click 2\nattr focus\n1 true childList\ny\nfilter div\nfilter a\n1 d"; got != want {
		t.Errorf("got %s", got)
	}
}

// TestNoLeaks makes cycles of all kinds and looks whether they go.
func TestNoLeaks(t *testing.T) {
	p := open(t, nil, `<body></body>`, options_{}).settle()
	const cycles = `for (let i = 0; i < 50; i++) (() => {
		let a = document.createElement("div"), big = new Array(100).fill(a);
		a.innerHTML = "<p><b>x</b></p><template><i></i></template>";
		a.me = a; a.firstChild.up = a; a.lastChild.content.firstChild.up = a;
		a.addEventListener("x", () => big); a.onclick = () => a;
		a.attachShadow({mode: "closed"}).innerHTML = "<slot></slot>";
		new MutationObserver(() => big).observe(a, {childList: true});
		let w = document.createTreeWalker(a, -1, () => { big; return 1 }); w.nextNode(); a.w = w;
		let r = document.createRange(); r.selectNode(a.firstChild); r.a = a; a.r = r;
		let e = new CustomEvent("x", {detail: a}); a.dispatchEvent(e); a.e = e;
		let c = new AbortController; c.signal.onabort = () => c; c.a = a; a.c = c;
		let s = a.style; s.a = a; a.classList.a = a; a.attributes.a = a; a.childNodes.a = a; a.firstChild.dataset.x = 1;
		let d = document.implementation.createHTMLDocument("x"); d.a = a; a.d = d; d.body.append(document.createElement("u"));
		document.body.append(a); a.remove();
		let f = document.createElement("form"); f.innerHTML = "<input name=q><select><option>1</select>"; f.elements.q.f = f; f.f = f;
	})()`
	count := func() (s js.Stats) {
		done := make(chan struct{})
		p.Loop.Post(js.SourceUser, func() error {
			for range 4 {
				p.RT.Collect()
				runtime.GC()
			}
			s = p.RT.Stats()
			close(done)
			return nil
		})
		<-done
		return s
	}
	p.eval(cycles)
	p.eval("0")
	before := count()
	for range 5 {
		p.eval(cycles)
	}
	p.eval("0")
	after := count()
	if after.Wrappers > before.Wrappers+20 || after.Heap > before.Heap+before.Heap/5 {
		t.Errorf("before %+v\nafter %+v", before, after)
	}
	// The Go side goes too.
	c := make(chan weak.Pointer[dom.Node], 1)
	p.Loop.Post(js.SourceUser, func() error {
		n, _ := p.Document().CreateElement("div")
		if _, err := p.w.obj(n).(*node).AppendChild(p.w.obj(p.Document().CreateComment("x")).(*node)); err != nil {
			t.Error(err)
		}
		c <- weak.Make(n)
		return nil
	})
	w := <-c
	count()
	if w.Value() != nil {
		t.Error("a node outlived its last user")
	}
}
