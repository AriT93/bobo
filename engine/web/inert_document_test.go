package web

import "testing"

func TestInertDocumentsDoNotLoadOrRunMarkup(t *testing.T) {
	h := &host{}
	p := open(t, h, "", options_{heavy: true}).settle()
	got := p.eval(`
let constructions = 0, ran = 0;
customElements.define("x-inert", class extends HTMLElement {
  constructor() { super(); constructions++ }
  connectedCallback() { ran++ }
});
const hostile = '<img src="https://a.test/i" srcset="https://a.test/s 2x" onerror="log(\'img\')"></img>' +
  '<picture><source srcset="https://a.test/p 2x"></source><img src="https://a.test/pi"></img></picture>' +
  '<link rel="stylesheet" href="https://a.test/l.css"></link><style>@import url("https://a.test/i.css")</style>' +
  '<iframe src="https://a.test/f" srcdoc="&lt;script&gt;log(\'frame\')&lt;/script&gt;"></iframe>' +
  '<video poster="https://a.test/v"></video><script src="https://a.test/s.js"></script>' +
  '<script>log("script")</script><svg><script href="https://a.test/svg.js"></script></svg>' +
  '<meta http-equiv="refresh" content="0;url=https://a.test/r"></meta><object data="https://a.test/o"></object>' +
  '<embed src="https://a.test/e"></embed><input type="image" src="https://a.test/b"></input>' +
  '<x-later></x-later>';
const parsed = new DOMParser().parseFromString('<!doctype html><html><body onload="log(\'load\')">' + hostile + '<x-inert></x-inert></body></html>', "text/html");
const html = document.implementation.createHTMLDocument("");
const xml = document.implementation.createDocument(null, "root");
const clone = document.cloneNode(false);
clone.append(clone.createElement("html"));
const template = document.createElement("template");
const docs = [parsed, html, xml, clone];
const errors = [];
for (const d of docs) {
  try {
    const target = d.body || d.documentElement;
    target.setAttribute("onload", "log('load')");
    target.innerHTML = hostile + '<x-inert></x-inert>';
  } catch (e) { errors.push(e.name + ":" + e.message) }
}
try { template.innerHTML = hostile + '<x-inert></x-inert>' }
catch (e) { errors.push(e.name + ":" + e.message) }
customElements.define("x-later", class extends HTMLElement { constructor() { super(); constructions++ } });
[constructions, ran, errors.join(";")].join("|")`)
	if got != "0|0|" {
		t.Fatalf("inert parsing ran or upgraded markup: %s", got)
	}
	p.settle()
	h.mu.Lock()
	if len(h.asks) != 0 {
		h.mu.Unlock()
		t.Fatalf("inert markup made requests: %+v", h.asks)
	}
	if len(h.nav) != 0 {
		h.mu.Unlock()
		t.Fatalf("inert markup navigated: %+v", h.nav)
	}
	h.mu.Unlock()
	if got := h.take(); got != "" {
		t.Fatalf("inert markup ran handlers: %s", got)
	}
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
