package web

import (
	"strings"
	"testing"
)

// The search for what a shadow host focuses looks at each element once, however
// deep they are.
func TestDelegatesFocusDeep(t *testing.T) {
	p := open(t, nil, `<x-a id=h></x-a>`, options_{}).settle()
	defer p.close()
	p.eval(`h.attachShadow({mode:"open", delegatesFocus:true}).innerHTML = "` + strings.Repeat("<div>", 200) + `<p>` + strings.Repeat("</div>", 200) + `<input id=i>"`)
	if got := p.eval(`h.focus(); String(document.activeElement === h && h.shadowRoot.activeElement?.id)`); got != "i" {
		t.Fatal(got)
	}
	if got := p.eval(`h.blur(); String(document.activeElement === document.body)`); got != "true" {
		t.Fatal(got)
	}
}
