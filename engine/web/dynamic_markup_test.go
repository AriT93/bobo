package web

import "testing"

func TestDynamicMarkupInsertionCounterScope(t *testing.T) {
	p := open(t, nil, "", options_{}).settle()
	got := p.eval(`
const attempts = [];
const attempt = f => { try { f(); return "no-throw" } catch (e) { return e.name } };
const write = () => document.write("<b>nested</b>");
const parser = (name, markup) => {
  document.open();
  document.write(markup);
  document.close();
};

customElements.define("x-parser-constructor", class extends HTMLElement {
  constructor() {
    super();
    attempts.push(attempt(() => document.open()));
    attempts.push(attempt(write));
    attempts.push(attempt(() => document.close()));
  }
});
parser("x-parser-constructor", "<x-parser-constructor></x-parser-constructor>");

customElements.define("x-parser-attribute", class extends HTMLElement {
  static observedAttributes = ["title"];
  attributeChangedCallback() {
    attempts.push(attempt(() => document.open()));
    attempts.push(attempt(write));
    attempts.push(attempt(() => document.close()));
  }
});
parser("x-parser-attribute", '<x-parser-attribute title="set"></x-parser-attribute>');

customElements.define("x-parser-connected", class extends HTMLElement {
  connectedCallback() { attempts.push(attempt(write)); }
});
parser("x-parser-connected", "<x-parser-connected></x-parser-connected>");

customElements.define("x-later-attribute", class extends HTMLElement {
  static observedAttributes = ["title"];
  attributeChangedCallback() { attempts.push(attempt(write)); }
});
parser("x-later-attribute", "<x-later-attribute></x-later-attribute>");
document.querySelector("x-later-attribute").setAttribute("title", "later");

parser("x-upgrade-later", "<x-upgrade-later></x-upgrade-later>");
customElements.define("x-upgrade-later", class extends HTMLElement {
  constructor() { super(); attempts.push(attempt(write)); }
});

customElements.define("x-create-later", class extends HTMLElement {
  constructor() { super(); attempts.push(attempt(write)); }
});
document.createElement("x-create-later");
attempts.join("|")`)
	want := "InvalidStateError|InvalidStateError|InvalidStateError|InvalidStateError|InvalidStateError|InvalidStateError|no-throw|no-throw|no-throw|no-throw"
	if got != want {
		t.Fatalf("counter contexts = %q, want %q", got, want)
	}
}
