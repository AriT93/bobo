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

func TestScopedCustomElementRegistry(t *testing.T) {
	p := open(t, nil, `<div id=h></div>`, options_{}).settle()
	defer p.close()
	if got := p.eval(`
const r = new CustomElementRegistry(); let made = 0;
r.define("x-scoped", class extends HTMLElement { constructor() { super(); made++ } });
const e = document.createElement("x-scoped", {customElementRegistry:r});
const h = document.querySelector("#h"), s = h.attachShadow({mode:"open", customElementRegistry:r});
s.innerHTML = "<x-scoped></x-scoped>";
String([e.customElementRegistry === r, s.customElementRegistry === r, s.firstChild.customElementRegistry === r, made].join("|"))`); got != "true|true|true|2" {
		t.Fatalf("scoped registry: %s", got)
	}
}

func TestCustomElementRegistryInitialize(t *testing.T) {
	p := open(t, nil, `<div id=root></div>`, options_{}).settle()
	defer p.close()
	if got := p.eval(`
const r = new CustomElementRegistry(), root = document.querySelector("#root");
const s = root.attachShadow({mode:"open", customElementRegistry:null}); s.innerHTML = "<x-init></x-init>";
const x = s.firstChild; r.initialize(s); let made = 0;
r.define("x-init", class extends HTMLElement { constructor() { super(); made++ } });
String([x.customElementRegistry === r, made].join("|"))`); got != "true|1" {
		t.Fatalf("initialize registry: %s", got)
	}
}

func TestNullCustomElementRegistry(t *testing.T) {
	p := open(t, nil, `<div id=h></div>`, options_{}).settle()
	defer p.close()
	if got := p.eval(`
let made = 0; customElements.define("x-null", class extends HTMLElement { constructor() { super(); made++ } });
const e = document.createElement("x-null", {customElementRegistry:null});
const s = document.querySelector("#h").attachShadow({mode:"open", customElementRegistry:null});
s.innerHTML = "<x-null></x-null>";
String([e.customElementRegistry === null, s.customElementRegistry === null, s.firstChild.customElementRegistry === null, made].join("|"))`); got != "true|true|true|0" {
		t.Fatalf("null registry: %s", got)
	}
}

func TestScopedRegistryStressGC(t *testing.T) {
	p := open(t, nil, ``, options_{stress: true}).settle()
	defer p.close()
	if got := p.eval(`
(() => {
  const registry = new CustomElementRegistry();
  registry.define("x-kept", class extends HTMLElement { constructor() { super(); this.kept = true; } });
  globalThis.registryHolder = document.createElement("div", {customElementRegistry: registry});
})();
const made = document.createElement("x-kept", {customElementRegistry: registryHolder.customElementRegistry});
String(made.kept)`); got != "true" {
		t.Fatalf("scoped registry after GC: %s", got)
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
