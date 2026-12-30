package web

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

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
const parent = document.createElement("div", {customElementRegistry:null});
parent.innerHTML = "<x-null></x-null>";
const s = document.querySelector("#h").attachShadow({mode:"open", customElementRegistry:null});
s.innerHTML = "<x-null></x-null>";
String([e.customElementRegistry === null, parent.firstChild.customElementRegistry === null, s.customElementRegistry === null, s.firstChild.customElementRegistry === null, made].join("|"))`); got != "true|true|true|true|0" {
		t.Fatalf("null registry: %s", got)
	}
}

// An insertion gives no registry (DOM §4.2.3): only a move to another document does.
func TestInsertionKeepsNullRegistry(t *testing.T) {
	for _, c := range []struct {
		name, script, want string
	}{
		{"deep insert", `
const N = {customElementRegistry:null}; const mk = () => document.createElement("div", N);
const a = mk(), b = mk(), c = mk(), d = mk(); c.append(d); b.append(c); a.append(b);
document.body.append(a);
[a,b,c,d].map(x => x.customElementRegistry === null).join()`, "true,true,true,true"},
		{"scoped host", `
const r = new CustomElementRegistry(); const N = {customElementRegistry:null}; const mk = () => document.createElement("div", N);
const h = document.createElement("div", {customElementRegistry:r});
const a = mk(), b = mk(), c = mk(); b.append(c); a.append(b); h.append(a);
[a,b,c].map(x => x.customElementRegistry === null).join()`, "true,true,true"},
		{"after removal", `
const r = new CustomElementRegistry(); const N = {customElementRegistry:null}; const mk = () => document.createElement("div", N);
const h = document.createElement("div", {customElementRegistry:r});
const a = mk(), b = mk(), c = mk(); b.append(c); a.append(b); h.append(a); b.remove();
const first = [b,c].map(x => x.customElementRegistry === null).join(); document.body.append(b);
first + " " + [b,c].map(x => x.customElementRegistry === null).join()`, "true,true true,true"},
		{"upgrade deep", `
let made = 0; customElements.define("x-deep", class extends HTMLElement { constructor() { super(); made++ } });
const N = {customElementRegistry:null}; const a = document.createElement("div", N), b = document.createElement("div", N);
a.append(b); b.append(document.createElement("x-deep", N)); document.body.append(a); String(made)`, "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := open(t, nil, `<body></body>`, options_{}).settle()
			defer p.close()
			if got := p.eval(c.script); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestInitializedDocumentRegistryIsDefaultForNewElements(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	if got := p.eval(`
const d = document.implementation.createHTMLDocument("");
const registry = new CustomElementRegistry();
registry.initialize(d);
const element = d.createElement("x-new");
element.innerHTML = "<x-new-child></x-new-child>";
String([d.customElementRegistry === registry, element.customElementRegistry === registry, element.firstChild.customElementRegistry === registry].join("|"))`); got != "true|true|true" {
		t.Fatalf("initialized document default registry: %s", got)
	}
}

func TestNullCustomElementRegistryAccessorIsNil(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	d := p.w.obj(p.w.doc.n).(*document)
	d.n.CustomRegistry = dom.NullRegistry
	if got := d.CustomElementRegistry(); got != nil {
		t.Fatalf("null registry accessor returned a non-nil interface: %#v", got)
	}
}

func TestImportNodeUsesExplicitRegistryForUnassociatedElements(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	if got := p.eval(`
const target = document.implementation.createHTMLDocument();
const registry = new CustomElementRegistry(); let made = 0;
registry.define("x-import-fallback", class extends HTMLElement { constructor() { super(); made++ } });
const source = target.createElement("x-import-fallback");
const imported = target.importNode(source, {customElementRegistry: registry});

String(imported.customElementRegistry === registry)`); got != "true" {
		t.Fatalf("import fallback registry: %s", got)
	}
}

func TestAdoptionKeepsNullChildrenUnderScopedParents(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	if got := p.eval(`
	const other = document.implementation.createHTMLDocument("");
const scoped = new CustomElementRegistry();
const nullParent = document.createElement("div", {customElementRegistry: null});
const defaulted = document.createElement("a-b", {customElementRegistry: null});
nullParent.append(defaulted);
const parent = document.createElement("div", {customElementRegistry: scoped});
const child = document.createElement("a-b", {customElementRegistry: null});
	parent.append(child); other.adoptNode(parent); other.body.append(parent);
	String([defaulted.customElementRegistry === null, parent.customElementRegistry === scoped, child.customElementRegistry === null].join("|"))`); got != "true|true|true" {
		t.Fatalf("adoption under scoped parent: %s", got)
	}
}

func TestCustomizedBuiltinCreatedBeforeDefinitionUpgrades(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	if got := p.eval(`
const b = document.createElement("button", {is:"x-before"});
document.body.append(b);
customElements.define("x-before", class extends HTMLButtonElement {}, {extends:"button"});
String(b instanceof customElements.get("x-before"))`); got != "true" {
		t.Fatalf("pre-existing customized built-in: %s", got)
	}
}

func TestScopedConstructorCanUseWindowRegistryConstructor(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	if got := p.eval(`
class XWindow extends HTMLElement {}
customElements.define("x-window", XWindow);
const scoped = new CustomElementRegistry(); let constructed = false;
scoped.define("x-scoped-new", class extends HTMLElement {
  constructor() { super(); try { constructed = new XWindow() instanceof XWindow } catch {} }
});
document.createElement("x-scoped-new", {customElementRegistry:scoped});
String(constructed)`); got != "true" {
		t.Fatalf("scoped constructor using window registry: %s", got)
	}
}

func TestDeepScopedFragmentParsing(t *testing.T) {
	p := open(t, nil, `<div id=h></div>`, options_{}).settle()
	defer p.close()
	markup := strings.Repeat("<div>", 20000) + "<x-deep></x-deep>" + strings.Repeat("</div>", 20000)
	p.eval("globalThis.deepMarkup=" + strconv.Quote(markup))
	started := time.Now()
	if got := p.eval(`
const registry = new CustomElementRegistry(); let made = 0;
registry.define("x-deep", class extends HTMLElement { constructor() { super(); made++ } });
document.querySelector("#h").attachShadow({mode:"open", customElementRegistry:registry}).innerHTML = deepMarkup;
String(made)`); got != "1" {
		t.Fatalf("deep scoped fragment parse: %s", got)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("deep scoped fragment parse took %s, want under 2s", elapsed)
	}
}

func TestInitializeVeryDeepTree(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	root, err := p.w.doc.n.CreateElement("div")
	if err != nil {
		t.Fatal(err)
	}
	last := root
	for i := 0; i < 200000; i++ {
		child, err := p.w.doc.n.CreateElement("div")
		if err != nil {
			t.Fatal(err)
		}
		if err := last.AppendChild(child); err != nil {
			t.Fatal(err)
		}
		last = child
	}
	dom.WalkAll(root, func(n *dom.Node) { n.CustomRegistry = dom.NullRegistry })
	r := newRegistry(p.w, true)
	if err := r.Initialize(p.w.obj(root).(api.Node)); err != nil {
		t.Fatal(err)
	}
	if got := last.CustomRegistry; got != r {
		t.Fatalf("deepest node registry: %v", got)
	}
}

func TestImportNodeVeryDeepTree(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	root, err := p.w.doc.n.CreateElement("div")
	if err != nil {
		t.Fatal(err)
	}
	last := root
	for i := 0; i < 200000; i++ {
		child, err := p.w.doc.n.CreateElement("div")
		if err != nil {
			t.Fatal(err)
		}
		if err := last.AppendChild(child); err != nil {
			t.Fatal(err)
		}
		last = child
	}
	r := newRegistry(p.w, true)
	if err := r.Initialize(p.w.obj(p.w.doc.n).(api.Node)); err != nil {
		t.Fatal(err)
	}
	imported, err := p.w.obj(p.w.doc.n).(*document).ImportNode(p.w.obj(root).(api.Node), api.ImportNodeOptions{
		CustomElementRegistry: idl.Optional[api.CustomElementRegistry]{Set: true, Value: r},
	})
	if err != nil {
		t.Fatal(err)
	}
	var importedLast *dom.Node
	dom.WalkAll(domNode(imported), func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.FirstChild == nil {
			importedLast = n
		}
	})
	if importedLast == nil || nodeRegistry(p.w, importedLast) != r {
		t.Fatal("deep import did not apply registry to deepest node")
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

// Only the registry of a window has customized built-in elements.
func TestScopedRegistryRefusesExtends(t *testing.T) {
	p := open(t, nil, ``, options_{}).settle()
	defer p.close()
	if got := p.eval(`
const r = new CustomElementRegistry(); let name = "no error";
try { r.define("x-p", class extends HTMLParagraphElement {}, {extends: "p"}) } catch (e) { name = e.name }
name + "|" + (r.get("x-p") === undefined)`); got != "NotSupportedError|true" {
		t.Fatalf("extends in a scoped registry: %s", got)
	}
}
