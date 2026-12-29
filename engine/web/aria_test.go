package web

import "testing"

func TestARIAElementReferencesAndInternals(t *testing.T) {
	runScript(t, nil, `
const owner = document.createElement("div")
const label = document.createElement("span")
owner.append(label)
owner.ariaLabelledByElements = [label]
eq([owner.ariaLabelledByElements[0] === label, owner.ariaLabelledByElements === owner.ariaLabelledByElements, owner.getAttribute("aria-labelledby")], [true, true, ""])
label.remove()
eq(owner.ariaLabelledByElements.length, 0)
owner.append(label)
eq(owner.ariaLabelledByElements[0], label)
owner.setAttribute("aria-labelledby", "")
eq(owner.ariaLabelledByElements.length, 0)

let internals
customElements.define("x-aria-ref-test", class extends HTMLElement {
  constructor() { super(); internals = this.attachInternals() }
})
const custom = document.createElement("x-aria-ref-test")
custom.append(label)
internals.ariaControlsElements = [label]
eq([internals.ariaControlsElements[0] === label, custom.hasAttribute("aria-controls")], [true, false])
internals.ariaControlsElements = null
eq(internals.ariaControlsElements, null)
`)
}
