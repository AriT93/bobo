package web

import "testing"

// Only a document with a window makes custom elements: not the contents of a
// template and not a document of a script.
func TestCustomElementCopies(t *testing.T) {
	p := open(t, nil, `<template id=t><x-a></x-a></template><div id=d><x-a></x-a></div>`, options_{}).settle()
	defer p.close()
	p.eval(`var made = 0; customElements.define("x-a", class extends HTMLElement { constructor() { super(); made++ } })`)
	for _, c := range []struct{ src, want string }{
		{`t.content.cloneNode(true)`, "0"},
		{`t.cloneNode(true)`, "0"},
		{`document.importNode(t.content, true)`, "1"},
		{`d.cloneNode(true)`, "1"},
		{`document.implementation.createHTMLDocument().importNode(d, true)`, "0"},
		{`document.createElement("div").innerHTML = "<template><x-a></x-a></template>"`, "0"},
		{`t.content.appendChild(document.createElement("p")).innerHTML = "<x-a></x-a>"`, "0"},
	} {
		if got := p.eval(`made = 0; ` + c.src + `; String(made)`); got != c.want {
			t.Errorf("%s: made %s, want %s", c.src, got, c.want)
		}
	}
}

// Chrome and Firefox upgrade the elements of parsed markup in a detached tree,
// but not in a template.
func TestCustomElementsInParsedFragments(t *testing.T) {
	check(t, options_{}, `<p id=p>`, `
		class X extends HTMLElement {}; customElements.define("x-c", X);
		let html="<x-c></x-c>", made=[];
		let d=document.createElement("div"); d.innerHTML=html; made.push(d.firstChild);
		let s=document.createElement("div").attachShadow({mode:"open"}); s.innerHTML=html; made.push(s.firstChild);
		let e=document.createElement("div"); e.append("text"); e.insertAdjacentHTML("beforeend", html); made.push(e.lastChild);
		let r=document.createRange(); r.selectNode(p); made.push(r.createContextualFragment(html).firstChild);
		let t=document.createElement("template"); t.innerHTML=html; made.push(t.content.firstChild);
		made.map(x => x instanceof X).join()`, "true,true,true,true,false")
}
