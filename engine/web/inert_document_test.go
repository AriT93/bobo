package web

import (
	"strconv"
	"testing"
)

const hostileMarkup = `<img src="https://a.test/i" srcset="https://a.test/s 2x" onerror="log('img')">` +
	`<picture><source srcset="https://a.test/p 2x"><img src="https://a.test/pi"></picture>` +
	`<link rel="stylesheet" href="https://a.test/l.css"><style>@import url("https://a.test/i.css")</style>` +
	`<iframe src="https://a.test/f" srcdoc="&lt;script&gt;log('frame')&lt;/script&gt;"></iframe>` +
	`<video poster="https://a.test/v"></video><script src="https://a.test/s.js"></script>` +
	`<script>log("script")</script><svg><script href="https://a.test/svg.js"></script></svg>` +
	`<meta http-equiv="refresh" content="0;url=https://a.test/r"><object data="https://a.test/o"></object>` +
	`<embed src="https://a.test/e"><input type="image" src="https://a.test/b">` +
	`<x-inert></x-inert><x-later></x-later>`

func TestInertDocumentsDoNotLoadOrRunMarkup(t *testing.T) {
	cases := []struct {
		name, setup string
	}{
		{"dom-parser", `const d = new DOMParser().parseFromString('<!doctype html><html><body>' + hostile + '</body></html>', 'text/html');`},
		{"create-html-document", `const d = document.implementation.createHTMLDocument(''); d.body.innerHTML = hostile;`},
		{"create-xml-document", `const d = document.implementation.createDocument(null, 'root'); const i = d.createElement('img'); i.setAttribute('src', 'https://a.test/xml'); i.setAttribute('onerror', "log('xml')"); d.documentElement.append(i);`},
		{"clone-document", `const d = document.cloneNode(false); d.append(d.createElement('html')); d.documentElement.innerHTML = '<body>' + hostile + '</body>';`},
		{"template", `const d = document.createElement('template'); d.innerHTML = hostile; d.content.firstChild.src = 'https://a.test/mutated';`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &host{}
			p := open(t, h, "", options_{heavy: true}).settle()
			got := p.eval(`
let constructions = 0, ran = 0;
customElements.define('x-inert', class extends HTMLElement { constructor() { super(); constructions++ } connectedCallback() { ran++ } });
const hostile = ` + strconv.Quote(hostileMarkup) + `;
` + tc.setup + `
customElements.define('x-later', class extends HTMLElement { constructor() { super(); constructions++ } });
[constructions, ran].join('|')`)
			if got != "0|0" {
				t.Fatalf("inert markup upgraded or ran: %s", got)
			}
			p.settle()
			assertNoInertEffects(t, h)
		})
	}

	t.Run("parsed-page-template", func(t *testing.T) {
		h := &host{}
		p := open(t, h, `<template id="page-template"><img src="https://a.test/page-template" onerror="log('page')"></template>`, options_{heavy: true}).settle()
		if got := p.eval(`document.querySelector('#page-template').content.firstChild.ownerDocument !== document && document.querySelector('#page-template').content.firstChild.ownerDocument.defaultView === null`); got != "true" {
			t.Fatalf("parsed template content has wrong owner: %s", got)
		}
		assertNoInertEffects(t, h)
	})
}

func TestTemplateContentsUseInertOwnerDocument(t *testing.T) {
	check(t, options_{}, "", `
const a = document.createElement('template'), b = document.createElement('template');
a.innerHTML = '<template><img></template>';
const d = a.content.ownerDocument;
[d !== document, d.defaultView === null, d === b.content.ownerDocument,
 a.content.firstChild.content.ownerDocument === d].join('|')`, "true|true|true|true")
}

func TestImportTemplateContentsIntoPage(t *testing.T) {
	h := &host{}
	p := open(t, h, "", options_{heavy: true}).settle()
	got := p.eval(`
let constructions = 0;
customElements.define('x-imported', class extends HTMLElement { constructor() { super(); constructions++ } });
const t = document.createElement('template');
t.innerHTML = '<img src="https://a.test/imported"><x-imported></x-imported>';
const before = constructions;
const imported = document.importNode(t.content, true);
const importedChild = imported.firstChild;
document.body.append(imported);
[before, constructions, importedChild.ownerDocument === document].join('|')`)
	if got != "0|1|true" {
		t.Fatalf("import did not activate template content: %s", got)
	}
	p.settle()
	h.mu.Lock()
	tasks := append([]Request(nil), h.asks...)
	h.mu.Unlock()
	for _, task := range tasks {
		if task.URL == "https://a.test/imported" {
			return
		}
	}
	t.Fatalf("imported image did not load: %+v", tasks)
}

func TestAppendTemplateContentsLoadsImages(t *testing.T) {
	h := &host{}
	p := open(t, h, "", options_{heavy: true}).settle()
	got := p.eval(`
const t = document.createElement('template');
t.innerHTML = '<img src="https://a.test/template-append">';
document.body.append(t.content);
document.querySelector('img') !== null`)
	if got != "true" {
		t.Fatalf("template image was not appended: %s", got)
	}
	p.settle()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asks) != 1 || h.asks[0].URL != "https://a.test/template-append" {
		t.Fatalf("requests %+v, want one template image request", h.asks)
	}
}

func TestDeclarativeShadowRootUnaffectedByTemplateOwner(t *testing.T) {
	check(t, options_{}, `<div id="host"><template shadowrootmode="open"><span>inside</span></template></div>`, `
const root = document.querySelector('#host').shadowRoot;
root !== null && root.firstChild.textContent === 'inside'`, "true")
}

func TestCustomElementMovesFromInertDocumentToPage(t *testing.T) {
	check(t, options_{}, ``, `
let calls = [];
customElements.define("x-inert", class extends HTMLElement {
  constructor() { super(); calls.push("constructed") }
  connectedCallback() { calls.push("connected") }
});
const d = document.implementation.createHTMLDocument("");
d.body.innerHTML = "<x-inert></x-inert>";
let before = calls.join(",");
document.body.append(d.body.firstChild);
[before, calls.join(",")].join("|")`, "|constructed,connected")
}

func assertNoInertEffects(t *testing.T, h *host) {
	t.Helper()
	h.mu.Lock()
	asks := append([]Request(nil), h.asks...)
	nav := append([]Navigation(nil), h.nav...)
	h.mu.Unlock()
	if len(asks) != 0 {
		t.Errorf("inert markup made requests: %+v", asks)
	}
	if len(nav) != 0 {
		t.Errorf("inert markup navigated: %+v", nav)
	}
	if got := h.take(); got != "" {
		t.Errorf("inert markup ran handlers: %s", got)
	}
}

func TestDeclarativeShadowRootIsLive(t *testing.T) {
	h := &host{}
	p := open(t, h, `<div id=host><template shadowrootmode=open><img src="https://a.test/shadow"><b>x<p>y</b>z</p>`+
		`<template><img src="https://a.test/inert"><b>q<p>r</b>s</p><!--c--></template></template></div>`, options_{heavy: true}).settle()
	defer p.close()
	if got := p.eval(`
const strays = (n, d) => [...n.childNodes].flatMap(c => [...(c.ownerDocument === d ? [] : [c.nodeName]), ...strays(c, d)]);
const root = document.querySelector('#host').shadowRoot, inner = root.querySelector('template').content;
const inert = inner.ownerDocument;
[strays(root, document), strays(inner, inert), inert !== document, inner.ownerDocument === inert].join('|')`); got != "||true|true" {
		t.Errorf("wrong owner documents: %s", got)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asks) != 1 || h.asks[0].URL != "https://a.test/shadow" {
		t.Errorf("requests %+v, want only the image in the shadow root", h.asks)
	}
}
