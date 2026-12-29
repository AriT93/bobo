package web

import "testing"

func TestARIAElementReferences(t *testing.T) {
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

const target = document.createElement("div")
const first = document.createElement("span")
const second = document.createElement("span")
second.id = "second"
target.append(first, second)
const reset = mutation => {
  target.removeAttributeNS("urn:test", "aria-labelledby")
  target.ariaLabelledByElements = [first]
  mutation()
  return target.ariaLabelledByElements
}
eq(reset(() => target.setAttribute("ARIA-LABELLEDBY", "second")), [second])
eq(reset(() => target.setAttributeNS(null, "aria-labelledby", "second")), [second])
eq(reset(() => target.setAttributeNS("urn:test", "aria-labelledby", "second")), [first])
eq(reset(() => target.toggleAttribute("aria-labelledby")), null)
eq(reset(() => {
  const attr = document.createAttribute("aria-labelledby")
  attr.value = "second"
  target.setAttributeNode(attr)
}), [second])
eq(reset(() => { target.getAttributeNode("aria-labelledby").value = "second" }), [second])
eq(reset(() => {
  const attr = document.createAttribute("aria-labelledby")
  attr.value = "second"
  target.attributes.setNamedItem(attr)
}), [second])
eq(reset(() => target.removeAttributeNode(target.getAttributeNode("aria-labelledby"))), null)

`)
}

func TestAttributeChangeEntrypoints(t *testing.T) {
	runScript(t, nil, `
const changes=[]
customElements.define("x-attribute-changes", class extends HTMLElement {
 static observedAttributes=["aria-labelledby"]
 attributeChangedCallback(name,oldValue,newValue){changes.push([name,oldValue,newValue,this.getAttributeNS(null,name)])}
})
const target=document.createElement("x-attribute-changes")
const records=[]
new MutationObserver(items=>records.push(...items)).observe(target,{attributes:true,attributeOldValue:true})
target.setAttribute("aria-labelledby","one")
target.toggleAttribute("aria-labelledby")
const attr=document.createAttribute("aria-labelledby")
attr.value="two"
target.setAttributeNode(attr)
attr.value="three"
const next=document.createAttribute("aria-labelledby")
next.value="four"
target.attributes.setNamedItem(next)
target.removeAttributeNode(next)
eq(changes,[
 ["aria-labelledby",null,"one","one"],
 ["aria-labelledby","one",null,null],
 ["aria-labelledby",null,"two","two"],
 ["aria-labelledby","two","three","three"],
 ["aria-labelledby","three","four","four"],
 ["aria-labelledby","four",null,null]
])
await Promise.resolve()
eq(records.map(r=>[r.attributeName,r.oldValue]),[
 ["aria-labelledby",null],
 ["aria-labelledby","one"],
 ["aria-labelledby",null],
 ["aria-labelledby","two"],
 ["aria-labelledby","three"],
 ["aria-labelledby","four"]
])
`)
}
