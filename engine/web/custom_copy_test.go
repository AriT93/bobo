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
