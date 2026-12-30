package web

import (
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
)

func TestAttachInternals(t *testing.T) {
	check(t, options_{stress: true}, `<x-a></x-a><button id=b></button>`,
		`customElements.define("x-a", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals() } }); let x=document.querySelector("x-a"); [x.i instanceof ElementInternals, x.attachInternals===undefined, x.shadowRoot] .join()`,
		"true,false,")
	check(t, options_{}, ``,
		`try { document.createElement("button").attachInternals() } catch(e) { e.name }`, "NotSupportedError",
		`customElements.define("x-b", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals(); try { this.attachInternals() } catch(e) { this.twice=e.name } } }); let b=new (customElements.get("x-b"))(); b.twice`, "NotSupportedError",
		`customElements.define("x-c", class extends HTMLElement { static disabledFeatures=["internals"] }); try { new (customElements.get("x-c"))().attachInternals() } catch(e) { e.name }`, "NotSupportedError")
}

func TestInternalsShadowRootAvailability(t *testing.T) {
	check(t, options_{}, `<x-before></x-before><x-closed></x-closed>`,
		`let before=document.querySelector("x-before"); before.attachShadow({mode:"closed"});
		customElements.define("x-before", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals() } });
		customElements.define("x-closed", class extends HTMLElement { constructor(){ super(); this.attachShadow({mode:"closed"}); this.i=this.attachInternals() } });
		[before.i.shadowRoot, document.querySelector("x-closed").i.shadowRoot.mode].join()`, ",closed")
	check(t, options_{}, `<x-declarative><template shadowrootmode="closed"><b></b></template></x-declarative>`,
		`customElements.define("x-declarative", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals() } });
		document.querySelector("x-declarative").i.shadowRoot.mode`, "closed")
}

func TestFormAssociatedInternals(t *testing.T) {
	check(t, options_{stress: true}, `<form><label for=x-control>Label</label><fieldset id=fs><x-control id=x-control name=answer></x-control></fieldset></form>`,
		`let log=[]; customElements.define("x-control", class extends HTMLElement {
			static formAssociated=1;
			static observedAttributes=[];
			constructor(){ super(); this.i=this.attachInternals(); this.i.setFormValue("first"); }
			formAssociatedCallback(f){log.push("form:"+(f?.localName||"null"))}
			formDisabledCallback(v){log.push("disabled:"+v)} formResetCallback(){log.push("reset")}
		}); let x=document.querySelector("x-control"), f=document.querySelector("form");
		[x.i.form===f,f.elements.length,new FormData(f).get("answer"),x.i.labels.length,x.i.willValidate].join("|")`,
		"true|2|first|1|true",
		`x.i.setFormValue(new FormData()); new FormData(f).has("answer")`, "false",
		`let fd=new FormData(); fd.append("nested","before"); x.i.setFormValue(fd,fd); fd.set("nested","after"); new FormData(f).get("nested")`, "before",
		`let file=new File(["data"],"file.txt"); x.i.setFormValue(file); new FormData(f).get("answer").name`, "file.txt",
		`x.i.setFormValue("again"); x.i.setFormValue(undefined); new FormData(f).has("answer")`, "false",
		`x.i.setValidity({valueMissing:true},"Required"); [x.i.validity.valueMissing,x.i.validationMessage,x.i.checkValidity()].join("|")`, "true|Required|false",
		`x.i.setValidity(); x.i.validationMessage`, "",
		`x.i.setValidity({customError:true},"bad\r\nvalue"); x.i.validationMessage`, "bad\nvalue",
		`try{x.i.setValidity({valueMissing:true},"Required",document.body)}catch(e){e.name}`, "NotFoundError",
		`x.setAttribute("readonly",""); x.i.willValidate`, "false",
		`f.reset(); document.querySelector("fieldset").disabled=true; log.join(",")`, "form:form,reset,disabled:true")
}

func TestFieldsetChangesRefreshFormAssociatedDisabledState(t *testing.T) {
	check(t, options_{}, ``, `
		let history=[];
		class MyControl extends HTMLElement {
			static formAssociated=true;
			constructor(){super(); this.attachInternals()}
			formDisabledCallback(disabled){history.push(disabled)}
		};
		customElements.define("x-control", MyControl);
		let container=document.createElement("fieldset");
		container.innerHTML="<fieldset><fieldset><x-control></x-control></fieldset></fieldset>";
		let middle=container.firstChild, control=container.querySelector("x-control");
		middle.disabled=true; middle.disabled=false; container.disabled=true; control.remove(); middle.append(control);
		[history.join(","), control.matches(":disabled"), control instanceof MyControl].join("|")`, "true,false,true,false,true|true|true")
}

func TestMoveBeforeOfFormAssociatedElement(t *testing.T) {
	check(t, options_{}, `<form id=a><fieldset id=x disabled><x-control id=c></x-control></fieldset></form><form id=b><fieldset id=y disabled></fieldset></form>`, `
		let log=[];
		customElements.define("x-control", class extends HTMLElement {
			static formAssociated=true;
			connectedMoveCallback(){log.push("move")}
			formAssociatedCallback(f){log.push("form "+(f && f.id))}
			formDisabledCallback(d){log.push("disabled "+d)}
		});
		log=[]; y.moveBefore(c, null); b.moveBefore(c, null); log.join()`, "move,form b,move,disabled false")
}

func TestInputTypeChangeDuringClickKeepsDefaultSubmitAction(t *testing.T) {
	p := open(t, nil, `<form action="/submit"><input type="text" name="answer" value="v1"></form>`, options_{}).settle()
	if got := p.eval(`let f=document.querySelector("form"), input=f.elements.answer; input.addEventListener("click",()=>{input.type="submit"; input.value="v2"; f.submit(); input.value="v3"}); input.click(); "clicked"`); got != "clicked" {
		t.Fatalf("click: %s", got)
	}
	p.settle()
	if len(p.h.nav) != 1 || !strings.Contains(p.h.nav[0].URL, "answer=v3") {
		t.Fatalf("navigations = %#v, want one submission with answer=v3", p.h.nav)
	}
}

func TestFormAttributeOwnerRefresh(t *testing.T) {
	check(t, options_{}, `<x-late form=late></x-late>`, `
		let owners=[];
		customElements.define("x-late", class extends HTMLElement {
			static formAssociated=true;
			formAssociatedCallback(f){owners.push(f?.localName||"null")}
		});
		let x=document.querySelector("x-late"), f=document.createElement("form");
		f.id="late"; document.body.append(f);
		let first=owners.join();
		let before=document.createElement("div"); before.id="late"; document.body.insertBefore(before,f);
		let duplicate=owners.join();
		before.remove(); let svg=document.createElementNS("http://www.w3.org/2000/svg","g"); svg.id="late"; document.body.insertBefore(svg,f);
		svg.remove(); f.remove();
		[first,duplicate,owners.join()].join("|")`, "form|form,null|form,null,form,null,form,null")
}

func TestFormAttributeOwnerCallbacksInTreeOrder(t *testing.T) {
	check(t, options_{}, `<x-first form=late></x-first><x-second form=late></x-second>`, `
		let order=[];
		customElements.define("x-first", class extends HTMLElement { static formAssociated=true; formAssociatedCallback(f){if(f)order.push("first")} });
		customElements.define("x-second", class extends HTMLElement { static formAssociated=true; formAssociatedCallback(f){if(f)order.push("second")} });
		let f=document.createElement("form"); f.id="late"; document.body.append(f); order.join(",")`, "first,second")
}

func TestElementInternalsARIA(t *testing.T) {
	check(t, options_{}, `<span id=label>Label</span><x-aria></x-aria>`, `
		customElements.define("x-aria", class extends HTMLElement {
			constructor(){ super(); this.i=this.attachInternals(); this.i.role="checkbox"; this.i.ariaLabel="Default label" }
		});
		let x=document.querySelector("x-aria"), label=document.querySelector("#label");
		x.i.ariaLabelledByElements=[label];
		[x.i.role,x.i.ariaLabel,x.getAttribute("role"),x.getAttribute("aria-label"),x.getAttribute("aria-labelledby"),x.i.ariaLabelledByElements[0]===label].join("|")`,
		"checkbox|Default label||||true",
		`document.querySelector("x-aria").i.ariaLabel=null; document.querySelector("x-aria").i.ariaLabel`, "null")
}

func TestElementInternalsFormGettersRequireAssociation(t *testing.T) {
	check(t, options_{}, `<x-plain></x-plain>`, `
		customElements.define("x-plain", class extends HTMLElement { constructor(){ super(); this.i=this.attachInternals() } });
		let i=document.querySelector("x-plain").i;
		["form","labels","willValidate","validity","validationMessage"].map(k=>{try{i[k];return "none"}catch(e){return e.name}}).join(",")`,
		"NotSupportedError,NotSupportedError,NotSupportedError,NotSupportedError,NotSupportedError")
}

func TestElementInternalsTraceFormAndARIAValues(t *testing.T) {
	p := open(t, nil, `<html><body><form id=f><x-control form=f name=upload></x-control></form><span id=label>Kept label</span></body></html>`, options_{}).settle()
	if got := p.eval(`customElements.define("x-control", class extends HTMLElement {
		static formAssociated=true;
		constructor(){ super(); this.i=this.attachInternals(); let file=new File(["data"],"kept.txt"); this.i.setFormValue(file,file); }
	}); globalThis.x=document.querySelector("x-control"); x.i.ariaLabelledByElements=[document.querySelector("#label")]; typeof x`); got != "object" {
		t.Fatalf("initial internals setup: %s", got)
	}
	done := make(chan struct{})
	p.Loop.Post(js.SourceUser, func() error { p.RT.Collect(); close(done); return nil })
	<-done
	if got := p.eval(`new FormData(document.querySelector("form")).get("upload").name+"|"+x.i.ariaLabelledByElements[0].textContent`); got != "kept.txt|Kept label" {
		t.Fatalf("traced internals references after collection: got %q", got)
	}
}

func TestElementInternalsStatesAndSelector(t *testing.T) {
	check(t, options_{}, `<x-state></x-state>`, `
		customElements.define("x-state", class extends HTMLElement { constructor(){super();this.i=this.attachInternals()} });
		let x=document.querySelector("x-state"), s=x.i.states;
		[s===x.i.states,s.size,String(s.add("ready")),String(s.add("ready")),s.size,x.matches(":state(ready)"),s.has("ready")].join("|")`,
		"true|0|[object CustomStateSet]|[object CustomStateSet]|1|true|true",
		`x.i.states.delete("ready"); [x.matches(":state(ready)"),x.i.states.size].join("|")`, "false|0",
		`x.i.states.add("not valid"); x.i.states.has("not valid")`, "true",
		`x.i.states.add("one"); x.i.states.add("two"); x.i.states.clear(); [x.i.states.size,x.matches(":state(one)")].join("|")`, "0|false")
}

func TestElementInternalsSetValidityRestyles(t *testing.T) {
	check(t, laidOut, `<style>
		x-control:valid { color: green }
		x-control:invalid { color: red }
	</style><x-control></x-control>`, `
		customElements.define("x-control", class extends HTMLElement {
			static formAssociated = true;
			constructor(){ super(); this.i=this.attachInternals() }
		});
		let x=document.querySelector("x-control");
		let before=getComputedStyle(x).color;
		x.i.setValidity({valueMissing:true},"required");
		let invalid=getComputedStyle(x).color;
		x.i.setValidity({});
		let after=getComputedStyle(x).color;
		[before,invalid,after,x.matches(":valid"),x.matches(":invalid")].join("|")`,
		"rgb(0, 128, 0)|rgb(255, 0, 0)|rgb(0, 128, 0)|true|false")
}

func TestCustomStateSetSetlikeMethods(t *testing.T) {
	check(t, options_{}, `<x-state></x-state>`, `
		customElements.define("x-state", class extends HTMLElement { constructor(){super();this.i=this.attachInternals()} });
		let s=document.querySelector("x-state").i.states, seen=[], receiver={tag:"this"};
		let chain=s.add("a").add("b");
		let entries=Array.from(s.entries()).map(x=>x.join(":" )).join(",");
		s.forEach(function(v,k,set){seen.push(this.tag+v+k+(set===s))},receiver);
		[chain===s,entries,seen.join(","),s.size,s.length,"0" in s, s.keys()===s.values()].join("|")`,
		"true|a:a,b:b|thisaatrue,thisbbtrue|2||false|false")
	check(t, options_{}, `<x-state></x-state>`, `
		customElements.define("x-state", class extends HTMLElement { constructor(){super();this.i=this.attachInternals()} });
		let s=document.querySelector("x-state").i.states, it=s.values(); s.add("first"); let a=it.next().value; s.add("second"); [a,it.next().value,it.next().done].join("|")`,
		"first|second|true")
	check(t, options_{}, `<x-state></x-state>`, `
		customElements.define("x-state", class extends HTMLElement { constructor(){super();this.i=this.attachInternals()} });
		let s=document.querySelector("x-state").i.states; s.add("a").add("b").add("c"); let it=s.values(); let first=it.next().value; s.delete("b");
		let d=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(s),"add"), z=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(s),"size");
		[first,it.next().value,it.next().done,d.enumerable,d.writable,d.configurable,z.enumerable,z.configurable].join("|")`,
		"a|c|true|true|true|true|true|true")
}

func TestCustomStateSetOneMillionToggles(t *testing.T) {
	n := &dom.Node{Type: dom.ElementNode}
	s := newCustomStateSet(n)
	entries := s.SetEntries()
	for range 1_000_000 {
		entries.Add("moving")
		if deleted := entries.Delete("moving"); !deleted {
			t.Fatal("delete failed")
		}
	}
	if entries.Len() != 0 {
		t.Fatalf("deleted state retained: size=%d", entries.Len())
	}
}

func TestElementInternalsStatesSurviveAdoption(t *testing.T) {
	check(t, options_{}, `<x-state></x-state>`, `
		customElements.define("x-state", class extends HTMLElement { constructor(){super();this.i=this.attachInternals();this.i.states.add("ready")} });
		let x=document.querySelector("x-state"), other=document.implementation.createHTMLDocument("");
		x.remove(); other.adoptNode(x); other.body.append(x);
		[x.i.states.has("ready"),x.matches(":state(ready)"),x.i===x.i].join("|")`, "true|true|true")
}
