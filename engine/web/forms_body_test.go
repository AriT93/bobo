package web

import (
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/web/api"
)

func TestChosenFiles(t *testing.T) {
	p := open(t, nil, `<form><input type=file name=f required multiple></form>`, options_{}).settle()
	p.eval(`const input=document.querySelector("input"),events=[]
 input.oninput=()=>events.push("input")
 input.onchange=()=>events.push("change")
 input.click();input.showPicker()`)
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		done <- p.SetFiles("input", []Upload{{File: ipc.File{Name: "a.txt", Type: "text/plain", Modified: 123}, Data: []byte("abc")}})
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := p.eval(`const list=input.files, file=list.item(0)
 JSON.stringify([events,list instanceof FileList,list.length,file===list[0],file instanceof File,file.name,file.type,file.size,file.lastModified,input.value,input.validity.valid,new FormData(input.form).get("f")===file])`)
	if got != `[["input","change"],true,1,true,true,"a.txt","text/plain",3,123,"C:\\fakepath\\a.txt",true,true]` {
		t.Fatal(got)
	}
	p.eval(`const reader=new FileReader()
 reader.onload=()=>log(reader.result)
 reader.readAsText(file.slice(1))
 file.arrayBuffer().then(b=>log(new Uint8Array(b).join(",")))
 new Response(file.stream()).text().then(s=>log(s))`)
	p.settle()
	got = p.h.take()
	for _, want := range []string{"bc", "97,98,99", "abc"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	if got := p.eval(`input.form.reset();input.files.length+":"+input.value`); got != "0:" {
		t.Fatal(got)
	}
}

func TestUnnamedCustomControlFormValue(t *testing.T) {
	p := open(t, nil, `<form id=f><x-field></x-field></form>`, options_{}).settle()
	defer p.close()
	got := p.eval(`customElements.define("x-field", class extends HTMLElement {
 static formAssociated = true;
 constructor() { super(); this.internals = this.attachInternals(); }
});
const field = document.querySelector("x-field");
field.internals.setFormValue("secret");
const stringEntries = [...new FormData(f)].length;
field.internals.setFormValue(new File(["x"], "x.txt"));
const fileEntries = [...new FormData(f)].length;
const entries = new FormData(); entries.append("inside", "kept");
field.internals.setFormValue(entries);
JSON.stringify([stringEntries, fileEntries, [...new FormData(f)]])`)
	if got != `[0,0,[["inside","kept"]]]` {
		t.Fatalf("unnamed custom control entries = %s", got)
	}
}

func TestImageInputWidthUsesLayoutBox(t *testing.T) {
	p := open(t, nil, `<input id=i type=image style="width:50px">`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	if got := p.eval(`i.width`); got != "50" {
		t.Fatalf("image input width = %s, want 50", got)
	}
}

func TestImageInputAltTextProvidesFallbackSize(t *testing.T) {
	p := open(t, nil, `<input id=i type=image alt="Search this site">`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	if got := p.eval(`i.getBoundingClientRect().width > 50`); got != "true" {
		t.Fatalf("image input fallback text box is too narrow: %s", got)
	}
}

// A file input without a chosen file is submitted as browsers do.
func TestSubmitEmptyFile(t *testing.T) {
	p := open(t, nil, `<form method=post action=/t><input type=file name=f><input type=submit></form>`, options_{})
	p.settle()
	p.eval(`document.querySelector("form").requestSubmit()`)
	p.eval(`const f = document.querySelector("form"); f.enctype = "multipart/form-data"; f.requestSubmit()`)
	p.eval(`const g = document.querySelector("form"); g.method = "get"; g.requestSubmit()`)
	p.settle()
	p.h.mu.Lock()
	defer p.h.mu.Unlock()
	if len(p.h.nav) != 3 {
		t.Fatal(p.h.nav)
	}
	if got := p.h.nav[0].Body; got != "f=" {
		t.Errorf("urlencoded %q", got)
	}
	if got := p.h.nav[1].Body; !strings.Contains(got, `name="f"; filename=""`+"\r\nContent-Type: application/octet-stream\r\n\r\n\r\n") {
		t.Errorf("multipart %q", got)
	}
	if got := p.h.nav[2].URL; got != "https://a.test/t?f=" {
		t.Errorf("get %q", got)
	}
}

func TestShowPickerRequiresAndConsumesUserActivation(t *testing.T) {
	p := open(t, nil, `<input id=i type=date style="position:absolute;left:10px;top:10px;width:100px;height:30px">`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	if got := p.eval(`navigator.userActivation.hasBeenActive+":"+navigator.userActivation.isActive+":"+(navigator.userActivation===navigator.userActivation)`); got != "false:false:true" {
		t.Fatal(got)
	}
	if got := p.eval(`try{i.showPicker();"no error"}catch(e){e.name}`); got != "NotAllowedError" {
		t.Fatal(got)
	}
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		if err := p.Pointer(PointerInput{Action: PointerDown, X: 20, Y: 20, Button: 0}); err != nil {
			done <- err
			return nil
		}
		done <- p.Pointer(PointerInput{Action: PointerUp, X: 20, Y: 20, Button: 0})
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := p.eval(`navigator.userActivation.hasBeenActive+":"+navigator.userActivation.isActive+":"+(i.showPicker()===undefined)+":"+navigator.userActivation.isActive`); got != "true:true:true:false" {
		t.Fatal(got)
	}
	if got := p.eval(`i.disabled=true;try{i.showPicker();"no error"}catch(e){e.name}`); got != "InvalidStateError" {
		t.Fatal(got)
	}
}

func TestActivationTriggerInputs(t *testing.T) {
	for _, tc := range []struct {
		typ  string
		host any
		want bool
	}{
		{"keydown", &keyboardEvent{i: api.KeyboardEventInit{Key: "Escape"}}, false},
		{"keydown", &keyboardEvent{i: api.KeyboardEventInit{Key: "a"}}, true},
		{"pointerdown", &pointerEvent{pi: api.PointerEventInit{PointerType: "mouse"}}, true},
		{"pointerdown", &pointerEvent{pi: api.PointerEventInit{PointerType: "touch"}}, false},
		{"pointerup", &pointerEvent{pi: api.PointerEventInit{PointerType: "mouse"}}, false},
		{"pointerup", &pointerEvent{pi: api.PointerEventInit{PointerType: "pen"}}, true},
		{"mousedown", nil, true},
	} {
		if got := activationTrigger(&dom.Event{Type: tc.typ, Host: tc.host}); got != tc.want {
			t.Errorf("%s trigger = %t, want %t", tc.typ, got, tc.want)
		}
	}
}

func TestActivationFrameTree(t *testing.T) {
	root := &Window{origin: "https://a.test"}
	trigger := &Window{origin: "https://a.test", frame: &Frame{parent: root}}
	sibling := &Window{origin: "https://a.test", frame: &Frame{parent: root}}
	cross := &Window{origin: "https://b.test", frame: &Frame{parent: root}}
	deepSameOrigin := &Window{origin: "https://a.test", frame: &Frame{parent: cross}}
	children := map[*Window][]*Window{
		root:    {trigger, sibling},
		trigger: {cross},
		cross:   {deepSameOrigin},
	}
	getChildren := func(w *Window) []*Window { return children[w] }
	mark := func(w *Window) {
		w.userActivationState.hasBeenActive = true
		w.userActivationState.activatedAt = time.Unix(1, 0)
	}
	activationAncestors(trigger, mark)
	activationSameOriginDescendants(trigger, getChildren, mark)
	if !trigger.userActivationState.hasBeenActive || !root.userActivationState.hasBeenActive || !deepSameOrigin.userActivationState.hasBeenActive || sibling.userActivationState.hasBeenActive || cross.userActivationState.hasBeenActive {
		t.Fatal("activation must reach ancestors and same-origin descendants, including below cross-origin frames, but not siblings")
	}
	clearTransientActivationTree(root, getChildren)
	for _, w := range []*Window{root, trigger, sibling, cross, deepSameOrigin} {
		if !w.userActivationState.activatedAt.IsZero() {
			t.Fatal("consumption must clear transient activation through the whole tree")
		}
	}
}
