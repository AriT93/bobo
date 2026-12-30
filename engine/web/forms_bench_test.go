package web

import (
	"strings"
	"testing"
)

func formWith5000Controls(tb testing.TB) (*form, *page) {
	tb.Helper()
	p := open(tb, nil, `<form id=f>`+strings.Repeat(`<input name=x>`, 5000)+`</form>`, options_{}).settle()
	tb.Cleanup(p.close)
	return p.w.obj(p.w.doc.n.GetElementById("f")).(*form), p
}

func TestFormControlsCachedAccess(t *testing.T) {
	f, p := formWith5000Controls(t)
	allocs := testing.AllocsPerRun(10, func() {
		if f.Length() != 5000 {
			t.Fatal("wrong form length")
		}
		if item, err := f.Index(4999); err != nil || item == nil {
			t.Fatal("missing last control", err)
		}
	})
	if allocs > 5 {
		t.Fatalf("form length and index allocate %g times per access", allocs)
	}
	p.eval(`f.append(document.createElement("input"))`)
	if f.Length() != 5001 {
		t.Fatal("form list did not grow after a control was appended")
	}
	p.eval(`f.lastElementChild.remove()`)
	if f.Length() != 5000 {
		t.Fatal("form list did not shrink after a control was removed")
	}
}

func BenchmarkForm5000Controls(b *testing.B) {
	f, _ := formWith5000Controls(b)
	_ = f.Length()
	for _, bench := range []struct {
		name string
		run  func()
	}{
		{"length", func() { _ = f.Length() }},
		{"index", func() { _, _ = f.Index(4999) }},
	} {
		b.Run(bench.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				bench.run()
			}
		})
	}
}

func BenchmarkFormAssociatedControls(b *testing.B) {
	p := open(b, nil, `<form id=f><x-control form=f name=value></x-control></form>`, options_{})
	p.eval(`customElements.define("x-control", class extends HTMLElement {
		static formAssociated=true;
		constructor(){ super(); this.internals=this.attachInternals(); this.internals.setFormValue("value"); }
	});
	let form=document.querySelector("form"), first=form.firstElementChild;
	for(let i=0;i<999;i++){ let x=document.createElement("x-control"); x.setAttribute("form","f"); x.name="value"; x.internals.setFormValue("value"); form.append(x); }
	first.internals.setValidity({customError:true},"invalid");
	globalThis.testForm=form;`)
	for _, bench := range []struct {
		name string
		src  string
	}{
		{"elements", `testForm.elements.length`},
		{"submit", `testForm.submit()`},
		{"invalid", `document.querySelectorAll(":invalid").length`},
	} {
		b.Run(bench.name, func(b *testing.B) {
			for b.Loop() {
				p.eval(bench.src)
			}
		})
	}
}

func BenchmarkPlainFormControls(b *testing.B) {
	p := open(b, nil, `<form id=f></form>`, options_{})
	p.eval(`let form=document.querySelector("form"), fragment=document.createDocumentFragment();
		for(let i=0;i<1000;i++){let e=document.createElement("input");e.setAttribute("form","f");e.name="value";fragment.append(e)}
		document.body.append(fragment); globalThis.testForm=form;`)
	for _, bench := range []struct {
		name string
		src  string
	}{
		{"elements", `testForm.elements.length`},
		{"submit", `testForm.submit()`},
		{"invalid", `document.querySelectorAll(":invalid").length`},
	} {
		b.Run(bench.name, func(b *testing.B) {
			for b.Loop() {
				p.eval(bench.src)
			}
		})
	}
}

func BenchmarkInsertIDsWithoutForms(b *testing.B) {
	p := open(b, nil, `<div id=container></div>`, options_{})
	p.eval(`globalThis.container=document.querySelector("#container")`)
	for b.Loop() {
		p.eval(`container.replaceChildren(); let fragment=document.createDocumentFragment();
			for(let i=0;i<5000;i++){let e=document.createElement("div");e.id="id"+i;fragment.append(e)}
			container.append(fragment)`)
	}
}
