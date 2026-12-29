package web

import "testing"

func TestAttachInternals(t *testing.T) {
	check(t, options_{}, `<x-a></x-a><button id=b></button>`,
		`customElements.define("x-a", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals() } }); let x=document.querySelector("x-a"); [x.i instanceof ElementInternals, x.attachInternals===undefined, x.shadowRoot] .join()`,
		"true,false,")
	check(t, options_{}, ``,
		`try { document.createElement("button").attachInternals() } catch(e) { e.name }`, "NotSupportedError",
		`customElements.define("x-b", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals(); try { this.attachInternals() } catch(e) { this.twice=e.name } } }); let b=new (customElements.get("x-b"))(); b.twice`, "NotSupportedError",
		`customElements.define("x-c", class extends HTMLElement { static disabledFeatures=["internals"] }); try { new (customElements.get("x-c"))().attachInternals() } catch(e) { e.name }`, "NotSupportedError")
}
