package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
)

// host is a network in memory with a console.
type host struct {
	t              testing.TB
	files          map[string]string
	opaque         string
	opaqueRedirect string
	wait           map[string]chan struct{} // a file that arrives later

	mu   sync.Mutex
	log  []string
	nav  []Navigation
	jar  string
	asks []Request
}

func (h *host) Fetch(ctx context.Context, r Request) (*Response, error) {
	h.mu.Lock()
	h.asks = append(h.asks, r)
	h.mu.Unlock()
	if strings.HasPrefix(r.URL, "data:") {
		data, kind, err := fetch.ParseDataURL(r.URL, maxImageBytes)
		if err != nil {
			return nil, err
		}
		return &Response{URL: r.URL, ContentType: kind, Status: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	}
	if c := h.wait[r.URL]; c != nil {
		select {
		case <-c:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if r.URL == h.opaqueRedirect {
		return &Response{URL: r.URL, Type: "opaqueredirect", Status: 0}, nil
	}
	body, ok := h.files[r.URL]
	if !ok {
		return nil, errors.New("not found")
	}
	kind := "text/javascript"
	if strings.HasSuffix(r.URL, ".json") {
		kind = "application/json"
	}
	if strings.HasSuffix(r.URL, ".css") {
		kind = "text/css"
	}
	if strings.HasSuffix(r.URL, ".svg") {
		kind = "image/svg+xml"
	}
	return &Response{URL: r.URL, CrossOrigin: r.URL == h.opaque, ContentType: kind, Status: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func (h *host) Cookie() string        { return h.jar }
func (h *host) SetCookie(line string) { h.jar += line + ";" }
func (h *host) Console(level, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.log = append(h.log, text)
}
func (h *host) Navigate(n Navigation) { h.nav = append(h.nav, n) }
func (h *host) take() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := strings.Join(h.log, "\n")
	h.log = nil
	return s
}

const home = "https://a.test/dir/page.html"

type options_ struct {
	heavy       bool
	paintImages bool
	stress      bool
	limit       time.Duration
	policies    []string
	kind        string
	layout      func(LayoutContext) Layout
	url         string // instead of home
}

type page struct {
	*Page
	h    *host
	t    testing.TB
	stop func() // ends the loop and waits for it
}

// close waits until the page and its workers are gone. A task that still runs
// keeps the heap of the page until it ends.
func (p *page) close() {
	p.t.Helper()
	p.RT.Close()
	p.stop()
	p.WaitWorkers()
	if n := p.opt.JS.Budget.Used(); n != 0 {
		p.t.Fatalf("%d bytes left", n)
	}
}

func open(t testing.TB, h *host, src string, o options_) *page {
	t.Helper()
	if h == nil {
		h = &host{}
	}
	h.t = t
	if o.limit == 0 {
		o.limit = 3 * time.Minute // the race detector on a busy machine is slow
	}
	p, err := New(Options{Host: h, AllowHeavyResources: o.heavy, PaintImages: o.paintImages, JS: js.Options{StressGC: o.stress, OnPanic: func(v any, stack []byte) { t.Errorf("panic: %v\n%s", v, stack) }},
		Loop: js.LoopOptions{TaskLimit: o.limit}, Layout: o.layout,
		Setup: func(p *Page) error {
			rl := p.Realm
			f, err := rl.NewFunction("log", 0, func(c *js.Call) (js.Value, error) {
				var out []string
				for i := range c.Len() {
					s, err := c.Realm.ToString(c.Arg(i))
					if err != nil {
						return js.Undefined, err
					}
					out = append(out, s)
				}
				h.Console("log", strings.Join(out, " "))
				return js.Undefined, nil
			})
			if err != nil {
				return err
			}
			return rl.Set(rl.Global(), "log", f)
		}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { p.Loop.Run(ctx); close(ended) }()
	stop := func() { cancel(); <-ended }
	t.Cleanup(func() { stop(); p.RT.Close() })
	if o.kind == "" {
		o.kind = "text/html; charset=utf-8"
	}
	if o.url == "" {
		o.url = home
	}
	p.Load(Source{URL: o.url, ContentType: o.kind, Policies: o.policies, Body: strings.NewReader(src)})
	return &page{p, h, t, stop}
}

// settle waits until the page is quiet.
func (p *page) settle() *page {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if err := p.Loop.WaitSettled(ctx, 0, time.Second); err != nil {
		p.t.Fatal(err)
	}
	return p
}

// eval runs a script as a task and returns its value as text.
func (p *page) eval(src string) string {
	p.t.Helper()
	done := make(chan string, 1)
	p.Loop.Post(js.SourceUser, func() error {
		v, err := p.Realm.Eval("test", src)
		if err != nil {
			done <- "threw " + err.Error()
			return nil
		}
		s, err := p.Realm.ToString(v)
		if err != nil {
			s = "threw " + err.Error()
		}
		done <- s
		return nil
	})
	select {
	case s := <-done:
		return s
	case <-time.After(4 * time.Minute):
		p.t.Fatal("no answer")
		return ""
	}
}

// check compares what scripts gave with what they should.
func check(t *testing.T, o options_, markup string, cases ...string) *page {
	t.Helper()
	p := open(t, nil, markup, o).settle()
	if s := p.h.take(); s != "" {
		t.Errorf("console: %s", s)
	}
	for i := 0; i < len(cases); i += 2 {
		if got := p.eval(cases[i]); got != cases[i+1] {
			t.Errorf("%s\n gave %q\n want %q", cases[i], got, cases[i+1])
		}
	}
	return p
}

func TestXMLInvalidBytes(t *testing.T) {
	for _, tc := range []struct{ data, root string }{
		{"<root>\xff</root>", "parsererror"},
		{"<root>\ufffd</root>", "root"},
	} {
		p := open(t, nil, tc.data, options_{kind: "application/xml; charset=utf-8"}).settle()
		if got := p.eval("document.documentElement.tagName"); got != tc.root {
			t.Errorf("got %q, want %q", got, tc.root)
		}
	}
}

func TestDOM(t *testing.T) {
	check(t, options_{}, `<!DOCTYPE html><title> A  b </title><body class="x y"><p id=p>Hi <b>there</b></p><form name=f><input name=i value=v></form>`,
		`document.title`, "A b",
		`document.body === document.querySelector("body") && document.body === document.documentElement.lastChild`, "true",
		`[document instanceof HTMLDocument, document instanceof Document, document.body instanceof HTMLBodyElement, p instanceof HTMLParagraphElement].join()`, "true,true,true,true",
		`p.innerHTML`, "Hi <b>there</b>",
		`p.outerHTML`, `<p id="p">Hi <b>there</b></p>`,
		`document.body.classList.toggle("z"); document.body.className`, "x y z",
		`p.dataset.fooBar = 1; p.getAttribute("data-foo-bar")`, "1",
		`f.i.value + document.f.elements.length + f.elements.i.type`, "v1text",
		`p.expando = {a: 1}; document.getElementById("p").expando.a`, "1",
		`p.insertAdjacentHTML("beforeend", "<i>!</i>"); p.lastChild.localName + p.childNodes.length`, "i3",
		`p.style.backgroundColor = "red"; p.style.cssText + p.getAttribute("style")`, "background-color: red;background-color: red;",
		`p.style.expando = 1; p.style.cssText = "color: blue"; p.style.cssFloat = "left"; p.getAttribute("style") + p.style.expando`, "color: blue; float: left;1",
		`p.style = "background-color: red"; p.getAttribute("style")`, "background-color: red;",
		`p.style.margin = "1px 2px"; p.style.marginTop + p.style.length`, "1px5",
		`Object.prototype.toString.call(p) + Object.prototype.toString.call(window)`, "[object HTMLParagraphElement][object Window]",
		`document.createElement("a").href = "x"; let a = document.createElement("a"); a.href = "../q?x#y"; a.href + a.pathname + a.hash`, "https://a.test/q?x#y/q#y",
		`Node.prototype.appendChild.call({}, p)`, "threw TypeError: Failed to execute 'appendChild': Illegal invocation",
		`p.appendChild({})`, "threw TypeError: Failed to execute 'appendChild': parameter 1: value is not of type Node",
		`try { p.appendChild(document.body) } catch (e) { e.name + e.code + (e instanceof DOMException) }`, "HierarchyRequestError3true",
		`new DOMParser().parseFromString("<a><b/></a>", "text/xml").documentElement.outerHTML`, "<a><b/></a>",
		`new XMLSerializer().serializeToString(document.createElementNS("urn:x", "q:r"))`, `<q:r xmlns:q="urn:x"/>`,
		`localStorage.k = 5; localStorage.getItem("k") + localStorage.length`, "51",
		`document.cookie = "a=b"; document.cookie`, "a=b;",
		`new URL("?a=1&b=2", document.baseURI).searchParams.get("b")`, "2",
		`JSON.stringify(Object.keys(document.querySelectorAll("p,b")))`, `["0","1"]`,
	)
}

func TestPointerInputIsTrustedAndActivates(t *testing.T) {
	p := open(t, nil, `<button id=b style="position:absolute;left:10px;top:10px;width:40px;height:30px">go</button>
<script>window.events=[]; for(const type of ["pointerdown","mousedown","focus","pointerup","mouseup","click"]) b.addEventListener(type,e=>events.push(type+":"+e.isTrusted+":"+(e.detail||0)))</script>`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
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
	if got, want := p.eval(`events.join("|")`), "pointerdown:true:0|mousedown:true:1|focus:true:0|pointerup:true:0|mouseup:true:1|click:true:1"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestPointerCanceledDownStillClicksAndUsesCommonTarget(t *testing.T) {
	p := open(t, nil, `<button id=b style="position:absolute;left:10px;top:10px;width:80px;height:40px"><i id=a style="display:inline-block;width:30px;height:30px"></i><i id=c style="display:inline-block;width:30px;height:30px"></i></button>
<script>window.events=[]; a.addEventListener("pointerdown",e=>e.preventDefault()); for(const type of ["mousedown","mouseup","click"]) b.addEventListener(type,e=>events.push(type+":"+e.target.id+":"+e.detail))</script>`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		for _, i := range []PointerInput{
			{Action: PointerDown, X: 20, Y: 20, Button: 0},
			{Action: PointerUp, X: 55, Y: 20, Button: 0},
		} {
			if err := p.Pointer(i); err != nil {
				done <- err
				return nil
			}
		}
		done <- nil
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`events.join("|")`), "click:b:1"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestPointerDownTargetIsReleasedWhenRemoved(t *testing.T) {
	p := open(t, nil, `<button id=b style="position:absolute;left:10px;top:10px;width:40px;height:30px"></button>`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	apply := func(input PointerInput) {
		done := make(chan error, 1)
		p.Loop.Post(js.SourceUser, func() error { done <- p.Pointer(input); return nil })
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	apply(PointerInput{Action: PointerDown, X: 20, Y: 20, Button: 0})
	p.eval(`b.remove()`)
	apply(PointerInput{Action: PointerUp, X: 20, Y: 20, Button: 0})
	if p.w.pointerDown != nil {
		t.Fatal("removed pointer target remains held")
	}
}

func TestPointerClickCountAndHeldButtons(t *testing.T) {
	p := open(t, nil, `<button id=b style="position:absolute;left:10px;top:10px;width:40px;height:30px"></button>
<script>window.events=[]; for(const type of ["pointermove","click","dblclick"]) b.addEventListener(type,e=>events.push(type+":"+e.detail+":"+e.buttons+":"+e.pressure))</script>`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		inputs := []PointerInput{
			{Action: PointerDown, X: 20, Y: 20, Button: 0},
			{Action: PointerMove, X: 20, Y: 20, Button: 0},
			{Action: PointerUp, X: 20, Y: 20, Button: 0},
			{Action: PointerDown, X: 20, Y: 20, Button: 0},
			{Action: PointerUp, X: 20, Y: 20, Button: 0},
		}
		for _, input := range inputs {
			if err := p.Pointer(input); err != nil {
				done <- err
				return nil
			}
		}
		done <- nil
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`events.join("|")`), "pointermove:0:1:0.5|click:1:0:0|click:2:0:0|dblclick:2:0:undefined"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestCommonInputAncestorDeepTree(t *testing.T) {
	doc := dom.NewDocument()
	root, err := doc.CreateElement("main")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.AppendChild(root); err != nil {
		t.Fatal(err)
	}
	parent := root
	for range 20000 {
		child, err := doc.CreateElement("div")
		if err != nil {
			t.Fatal(err)
		}
		if err := parent.AppendChild(child); err != nil {
			t.Fatal(err)
		}
		parent = child
	}
	a, err := doc.CreateElement("i")
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.CreateElement("b")
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.AppendChild(a); err != nil {
		t.Fatal(err)
	}
	if err := parent.AppendChild(b); err != nil {
		t.Fatal(err)
	}
	if got := commonInputAncestor(a, b); got != parent {
		t.Fatalf("common ancestor = %p, want %p", got, parent)
	}
}

func TestPointerDoesNotClickDescendantsOfDisabledControls(t *testing.T) {
	p := open(t, nil, `<button disabled style="position:absolute;left:10px;top:10px;width:50px;height:40px"><span id=a style="display:block;width:40px;height:30px"></span></button>
<fieldset disabled style="position:absolute;left:100px;top:10px;width:70px;height:40px"><span id=b style="display:block;width:40px;height:30px"></span></fieldset>
<script>window.clicks=0; document.addEventListener("click",()=>clicks++)</script>`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		for _, x := range []float64{20, 110} {
			if err := p.Pointer(PointerInput{Action: PointerDown, X: x, Y: 20, Button: 0}); err != nil {
				done <- err
				return nil
			}
			if err := p.Pointer(PointerInput{Action: PointerUp, X: x, Y: 20, Button: 0}); err != nil {
				done <- err
				return nil
			}
		}
		done <- nil
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := p.eval(`clicks`); got != "1" {
		t.Fatalf("clicks = %s, want 1 (disabled fieldset does not suppress a span)", got)
	}
}

func TestPointerEnterAndLeaveFollowTreeOrder(t *testing.T) {
	p := open(t, nil, `<div id=p style="position:absolute;left:10px;top:10px;width:100px;height:40px"><i id=a style="display:inline-block;width:40px;height:30px"></i><i id=b style="display:inline-block;width:40px;height:30px"></i></div>
<script>window.events=[]; for(const id of ["p","a","b"]) for(const type of ["pointerenter","pointerleave"]) document.getElementById(id).addEventListener(type,e=>events.push(type+":"+id+":"+(e.relatedTarget?.id||"-")))</script>`, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
	defer p.close()
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		if err := p.Pointer(PointerInput{Action: PointerMove, X: 20, Y: 20}); err != nil {
			done <- err
			return nil
		}
		done <- p.Pointer(PointerInput{Action: PointerMove, X: 60, Y: 20})
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`events.join("|")`), "pointerenter:p:-|pointerenter:a:-|pointerleave:a:b|pointerenter:b:a"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestKeyInputEditsTextWithTrustedEvents(t *testing.T) {
	p := open(t, nil, `<input id=i value=abcd><button id=b></button><script>
window.events=[]; i.addEventListener("keydown",e=>events.push("keydown:"+e.key+":"+e.isTrusted));
i.addEventListener("keypress",e=>events.push("keypress:"+e.key+":"+e.isTrusted));
i.addEventListener("beforeinput",e=>events.push("beforeinput:"+e.inputType+":"+e.data+":"+e.cancelable+":"+e.isTrusted));
i.addEventListener("input",e=>events.push("input:"+e.inputType+":"+e.data+":"+e.isTrusted));
i.addEventListener("keyup",e=>events.push("keyup:"+e.key+":"+e.isTrusted)); i.addEventListener("change",()=>events.push("change"));</script>`, options_{}).settle()
	defer p.close()
	p.eval(`i.focus(); i.setSelectionRange(1,3)`)
	apply := func(in KeyInput) {
		done := make(chan error, 1)
		p.Loop.Post(js.SourceUser, func() error { done <- p.Key(in); return nil })
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	apply(KeyInput{Key: "x", Code: "KeyX", Down: true})
	apply(KeyInput{Key: "x", Code: "KeyX"})
	if got := p.eval(`i.value+"|"+i.selectionStart+"|"+i.selectionEnd`); got != "axd|2|2" {
		t.Fatalf("after edit = %q", got)
	}
	p.eval(`b.focus()`)
	if got, want := p.eval(`events.join("|")`), "keydown:x:true|keypress:x:true|beforeinput:insertText:x:true:true|input:insertText:x:true|keyup:x:true|change"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestKeyInputRespectsMaxLengthAndTab(t *testing.T) {
	p := open(t, nil, `<input id=a maxlength=2 value=ab><input id=b><script>window.changes=0; a.addEventListener("beforeinput",()=>changes++)</script>`, options_{}).settle()
	defer p.close()
	p.eval(`a.focus(); a.setSelectionRange(2,2)`)
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		if err := p.Key(KeyInput{Key: "x", Code: "KeyX", Down: true}); err != nil {
			done <- err
			return nil
		}
		done <- p.Key(KeyInput{Key: "Tab", Code: "Tab", Down: true})
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`[a.value,changes,document.activeElement.id].join("|")`), "ab|1|b"; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}

func TestKeyInputHonorsCanceledBeforeInput(t *testing.T) {
	p := open(t, nil, `<input id=i value=a><script>window.inputs=0; i.addEventListener("beforeinput",e=>e.preventDefault()); i.addEventListener("input",()=>inputs++)</script>`, options_{}).settle()
	defer p.close()
	p.eval(`i.focus(); i.setSelectionRange(1,1)`)
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error { done <- p.Key(KeyInput{Key: "x", Code: "KeyX", Down: true}); return nil })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`[i.value,inputs].join("|")`), "a|0"; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}

func TestKeyInputSpaceActivatesCheckbox(t *testing.T) {
	p := open(t, nil, `<input id=c type=checkbox><script>window.events=[]; c.addEventListener("click",e=>events.push("click:"+e.isTrusted)); c.addEventListener("input",e=>events.push("input:"+e.isTrusted)); c.addEventListener("change",()=>events.push("change"))</script>`, options_{}).settle()
	defer p.close()
	p.eval(`c.focus()`)
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error {
		if err := p.Key(KeyInput{Key: " ", Code: "Space", Down: true}); err != nil {
			done <- err
			return nil
		}
		done <- p.Key(KeyInput{Key: " ", Code: "Space"})
		return nil
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`[c.checked,events.join("|")].join(";")`), "true;click:true|input:true|change"; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}

func TestKeyInputEnterCommitsAndSubmits(t *testing.T) {
	h := &host{}
	p := open(t, h, `<form id=f><input id=i name=x value=a><button id=s>send</button></form><script>
window.events=[]; i.addEventListener("change",()=>events.push("change")); f.addEventListener("submit",e=>{e.preventDefault();events.push("submit:"+e.isTrusted)})</script>`, options_{}).settle()
	defer p.close()
	p.eval(`i.focus(); i.value="b"`)
	done := make(chan error, 1)
	p.Loop.Post(js.SourceUser, func() error { done <- p.Key(KeyInput{Key: "Enter", Code: "Enter", Down: true}); return nil })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, want := p.eval(`events.join("|")`), "submit:true"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestKeyInputArrowsMoveRadioAndSelect(t *testing.T) {
	p := open(t, nil, `<input id=r1 type=radio name=r checked><input id=r2 type=radio name=r><select id=s><option>A</option><option>B</option></select>`, options_{}).settle()
	defer p.close()
	p.eval(`r1.focus()`)
	apply := func(key string) {
		done := make(chan error, 1)
		p.Loop.Post(js.SourceUser, func() error { done <- p.Key(KeyInput{Key: key, Code: key, Down: true}); return nil })
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	apply("ArrowRight")
	p.eval(`s.focus()`)
	apply("ArrowDown")
	if got, want := p.eval(`[r1.checked,r2.checked,s.selectedIndex].join("|")`), "false|true|1"; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}

func TestKeyInputReviewRegressions(t *testing.T) {
	key := func(t *testing.T, p *page, i KeyInput) {
		t.Helper()
		done := make(chan error, 1)
		p.Loop.Post(js.SourceUser, func() error { done <- p.Key(i); return nil })
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	t.Run("readonly", func(t *testing.T) {
		p := open(t, nil, `<input id=i readonly value=x><script>window.b=0;window.a=0;i.addEventListener('beforeinput',()=>b++);i.addEventListener('input',()=>a++)</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus()`)
		key(t, p, KeyInput{Key: "z", Code: "KeyZ", Down: true})
		if got := p.eval(`[i.value,b,a,i.selectionStart].join()`); got != "x,0,0,0" {
			t.Fatal(got)
		}
	})
	t.Run("enter sends cancelable keypress", func(t *testing.T) {
		p := open(t, &host{}, `<form id=f><input id=i><button id=s>go</button></form><script>window.k=0;window.su=0;i.addEventListener('keypress',()=>k++);f.addEventListener('submit',e=>{e.preventDefault();su++})</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus()`)
		key(t, p, KeyInput{Key: "Enter", Code: "Enter", Down: true})
		if got := p.eval(`[k,su].join()`); got != "1,1" {
			t.Fatal(got)
		}
	})
	t.Run("canceled Enter keypress blocks submission", func(t *testing.T) {
		p := open(t, &host{}, `<form id=f><input id=i><button>go</button></form><script>window.su=0;i.addEventListener('keypress',e=>e.preventDefault());f.addEventListener('submit',e=>{e.preventDefault();su++})</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus()`)
		key(t, p, KeyInput{Key: "Enter", Code: "Enter", Down: true})
		if got := p.eval(`su`); got != "0" {
			t.Fatal(got)
		}
	})
	t.Run("keydown focus change retargets keypress", func(t *testing.T) {
		p := open(t, nil, `<input id=a><input id=b><script>window.t='';a.addEventListener('keydown',()=>b.focus());b.addEventListener('keypress',()=>t='b')</script>`, options_{}).settle()
		defer p.close()
		p.eval(`a.focus()`)
		key(t, p, KeyInput{Key: "x", Code: "KeyX", Down: true})
		if got := p.eval(`t`); got != "b" {
			t.Fatal(got)
		}
	})
	t.Run("unfocused keydown targets body", func(t *testing.T) {
		p := open(t, nil, `<script>window.t='';document.addEventListener('keydown',e=>t=e.target.localName)</script>`, options_{}).settle()
		defer p.close()
		key(t, p, KeyInput{Key: "x", Code: "KeyX", Down: true})
		if got := p.eval(`t`); got != "body" {
			t.Fatal(got)
		}
	})
	t.Run("tab skips unrendered inert and closed details and follows slots", func(t *testing.T) {
		src := `<div style="display:none"><button id=hidden></button></div><button id=visibility style="visibility:hidden"></button><button id=inert inert></button><details><button id=closed></button></details><div id=h><span id=light slot=x tabindex=0></span></div><button id=after></button><script>h.attachShadow({mode:'open'}).innerHTML='<button id=before></button><slot name=x></slot>'</script>`
		p := open(t, nil, src, options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}).settle()
		defer p.close()
		key(t, p, KeyInput{Key: "Tab", Code: "Tab", Down: true})
		if got := p.eval(`document.activeElement.id`); got != "h" {
			t.Fatalf("first tab target = %s", got)
		}
		key(t, p, KeyInput{Key: "Tab", Code: "Tab", Down: true})
		if got := p.eval(`[document.activeElement.localName,document.activeElement.shadowRoot?.activeElement?.id,document.querySelector('#h').shadowRoot.querySelector('slot').assignedElements().map(x=>x.id)].join('|')`); got != "span||light" {
			t.Fatal(got)
		}
	})
	t.Run("beforeinput listener can replace value and selection", func(t *testing.T) {
		p := open(t, nil, `<input id=i value=ab><script>i.addEventListener('beforeinput',()=>{i.value='xyz';i.setSelectionRange(1,2)})</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus();i.setSelectionRange(0,0)`)
		key(t, p, KeyInput{Key: "q", Code: "KeyQ", Down: true})
		if got := p.eval(`i.value`); got != "xqz" {
			t.Fatal(got)
		}
	})
	t.Run("backspace removes grapheme", func(t *testing.T) {
		p := open(t, nil, `<input id=i value="a👩‍💻b">`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus();i.setSelectionRange(6,6)`)
		key(t, p, KeyInput{Key: "Backspace", Code: "Backspace", Down: true})
		if got := p.eval(`i.value`); got != "ab" {
			t.Fatal(got)
		}
	})
	t.Run("disabled first submit blocks implicit submit", func(t *testing.T) {
		p := open(t, &host{}, `<form id=f><input id=i><button type=submit disabled></button><button type=submit id=s></button></form><script>window.n=0;f.addEventListener('submit',e=>{e.preventDefault();n++})</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus()`)
		key(t, p, KeyInput{Key: "Enter", Code: "Enter", Down: true})
		if got := p.eval(`n`); got != "0" {
			t.Fatal(got)
		}
	})
	t.Run("script value assignment does not commit change", func(t *testing.T) {
		p := open(t, nil, `<input id=i value=a><script>window.c=0;i.addEventListener('change',()=>c++)</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus();i.value='b'`)
		key(t, p, KeyInput{Key: "Tab", Code: "Tab", Down: true})
		if got := p.eval(`c`); got != "0" {
			t.Fatal(got)
		}
	})
	t.Run("typing does not queue select", func(t *testing.T) {
		p := open(t, nil, `<input id=i value=a><script>window.s=0;i.addEventListener('select',()=>s++)</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus();i.setSelectionRange(1,1);s=0`)
		p.settle()
		p.eval(`s=0`)
		key(t, p, KeyInput{Key: "x", Code: "KeyX", Down: true})
		if got := p.eval(`s`); got != "0" {
			t.Fatal(got)
		}
	})
	t.Run("disabled fieldset span can click", func(t *testing.T) {
		p := open(t, nil, `<fieldset disabled><span id=s></span></fieldset><script>window.c=0;s.addEventListener('click',()=>c++)</script>`, options_{}).settle()
		defer p.close()
		span := p.w.doc.n.GetElementById("s")
		if disabledInputTarget(span) {
			t.Fatal("span under disabled fieldset was treated as disabled control")
		}
	})
	t.Run("tab order honors positive tabindex and negative exclusion", func(t *testing.T) {
		p := open(t, nil, `<button id=a></button><button id=b tabindex=2></button><button id=c tabindex=1></button><button id=d tabindex=-1></button>`, options_{}).settle()
		defer p.close()
		p.eval(`void 0`)
		key(t, p, KeyInput{Key: "Tab", Code: "Tab", Down: true})
		if got := p.eval(`document.activeElement.id`); got != "c" {
			t.Fatalf("active element = %q, want c", got)
		}
	})
	t.Run("radio arrow skips disabled and focuses clicked radio", func(t *testing.T) {
		p := open(t, nil, `<input id=a type=radio name=x checked><input id=b type=radio name=x disabled><input id=c type=radio name=x>`, options_{}).settle()
		defer p.close()
		p.eval(`a.focus()`)
		key(t, p, KeyInput{Key: "ArrowRight", Code: "ArrowRight", Down: true})
		if got := p.eval(`[c.checked,document.activeElement.id].join()`); got != "true,c" {
			t.Fatal(got)
		}
	})
	t.Run("keyup cancellation suppresses space click", func(t *testing.T) {
		p := open(t, nil, `<input id=i type=checkbox><script>window.c=0;i.addEventListener('click',()=>c++);i.addEventListener('keyup',e=>e.preventDefault())</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus()`)
		key(t, p, KeyInput{Key: " ", Code: "Space", Down: true})
		key(t, p, KeyInput{Key: " ", Code: "Space"})
		if got := p.eval(`c`); got != "0" {
			t.Fatal(got)
		}
	})
	t.Run("shift arrows and control A edit selection", func(t *testing.T) {
		p := open(t, nil, `<input id=i value=abcd>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus();i.setSelectionRange(4,4)`)
		key(t, p, KeyInput{Key: "Shift", Code: "ShiftLeft", Down: true})
		key(t, p, KeyInput{Key: "ArrowLeft", Code: "ArrowLeft", Down: true})
		key(t, p, KeyInput{Key: "Shift", Code: "ShiftLeft"})
		if got := p.eval(`[i.selectionStart,i.selectionEnd].join()`); got != "3,4" {
			t.Fatalf("shift selection = %s", got)
		}
		p.eval(`i.setSelectionRange(0,4,'forward')`)
		key(t, p, KeyInput{Key: "Shift", Code: "ShiftLeft", Down: true})
		key(t, p, KeyInput{Key: "ArrowLeft", Code: "ArrowLeft", Down: true, ShiftKey: true})
		if got := p.eval(`[i.selectionStart,i.selectionEnd,i.selectionDirection].join()`); got != "0,3,forward" {
			t.Fatalf("forward shrink = %s", got)
		}
		key(t, p, KeyInput{Key: "Shift", Code: "ShiftLeft"})
		p.eval(`i.setSelectionRange(1,4,'backward')`)
		key(t, p, KeyInput{Key: "Shift", Code: "ShiftLeft", Down: true})
		key(t, p, KeyInput{Key: "ArrowRight", Code: "ArrowRight", Down: true, ShiftKey: true})
		if got := p.eval(`[i.selectionStart,i.selectionEnd,i.selectionDirection].join()`); got != "2,4,backward" {
			t.Fatalf("backward shrink = %s", got)
		}
		key(t, p, KeyInput{Key: "Control", Code: "ControlLeft", Down: true})
		key(t, p, KeyInput{Key: "a", Code: "KeyA", Down: true})
		if got := p.eval(`[i.selectionStart,i.selectionEnd].join()`); got != "0,4" {
			t.Fatalf("select all = %s", got)
		}
	})
	t.Run("textarea Home and End use line boundaries", func(t *testing.T) {
		p := open(t, nil, `<textarea id=i>ab
cd</textarea>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus();i.setSelectionRange(4,4)`)
		key(t, p, KeyInput{Key: "Home", Code: "Home", Down: true})
		if got := p.eval(`i.selectionStart`); got != "3" {
			t.Fatal(got)
		}
		key(t, p, KeyInput{Key: "End", Code: "End", Down: true})
		if got := p.eval(`i.selectionStart`); got != "5" {
			t.Fatal(got)
		}
	})
	t.Run("modifier state and repeat use code", func(t *testing.T) {
		p := open(t, nil, `<input id=i><script>window.a=[];i.addEventListener('keydown',e=>a.push(e.key+':'+e.shiftKey+':'+e.repeat))</script>`, options_{}).settle()
		defer p.close()
		p.eval(`i.focus()`)
		key(t, p, KeyInput{Key: "Shift", Code: "ShiftLeft", Down: true})
		key(t, p, KeyInput{Key: "x", Code: "KeyX", Down: true})
		key(t, p, KeyInput{Key: "x", Code: "KeyX", Down: true})
		if got := p.eval(`a.join('|')`); got != "Shift:true:false|x:true:false|x:true:true" {
			t.Fatal(got)
		}
	})
}

func TestScripts(t *testing.T) {
	h := &host{files: map[string]string{
		"https://a.test/dir/ext.js":   `log("ext", document.readyState, document.currentScript.id, !!document.getElementById("after"))`,
		"https://a.test/dir/defer.js": `log("defer", document.readyState, !!document.getElementById("after"))`,
		"https://a.test/dir/m.js":     `import {x} from "./n.js"; import d from "./d.json" with {type: "json"}; import "mapped"; log("module", x, d.v, import.meta.url, document.currentScript)`,
		"https://a.test/dir/n.js":     `export const x = "n"; `,
		"https://a.test/dir/d.json":   `{"v": 7}`,
		"https://a.test/dir/map.js":   `log("mapped")`,
		"https://a.test/dir/dyn.js":   `export default "dynamic"`,
	}}
	p := open(t, h, `<!DOCTYPE html><script type=importmap>{"imports": {"mapped": "./map.js"}}</script>
<script>
document.addEventListener("DOMContentLoaded", () => log("DOMContentLoaded", document.readyState));
addEventListener("load", e => log("load", document.readyState, e.target === document, e.currentTarget === window));
Promise.resolve().then(() => log("microtask"));
log("inline");
</script>
<script src=defer.js defer></script>
<script id=e src=ext.js onload="log('loaded', this.id)"></script>
<script type=module src=m.js></script>
<script src=gone.js onerror="log('error', event.type)"></script>
<script>document.write("<p id=w>written<script>log('nested', !!document.getElementById('w'))<\/script>"); log("wrote", !!document.getElementById("w"))</script>
<p id=after><script>
let s = document.createElement("script"); s.textContent = "log('inserted')"; document.body.append(s); log("after insert");
import("./dyn.js").then(m => log(m.default));
</script>`, options_{}).settle()
	got := h.take()
	want := `inline
microtask
ext loading e false
loaded e
error error
nested true
wrote true
inserted
after insert
dynamic
defer interactive true
mapped
module n 7 https://a.test/dir/m.js null
DOMContentLoaded interactive
load complete true true`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if s := p.eval(`document.readyState + document.scripts.length`); s != "complete10" {
		t.Error(s)
	}
}

func TestErrors(t *testing.T) {
	h := &host{}
	p := open(t, h, `<script>onerror = (m, f, l, c, e) => { log(m, f, l, e instanceof Error); return true };</script>
<script>
throw new Error("a")</script><script>syntax error</script>
<script>onunhandledrejection = e => { log("rejection", e.reason, e.promise instanceof Promise); e.preventDefault() }; Promise.reject(5)</script>
<body onclick="log(this === document.body, event.type); throw 1">`, options_{}).settle()
	if got, want := h.take(), "Uncaught Error: a "+home+" 3 true\nUncaught SyntaxError: "; !strings.HasPrefix(got, want) || !strings.Contains(got, "rejection 5 true") {
		t.Errorf("got %s", got)
	}
	p.eval("document.body.click()")
	if got := h.take(); !strings.HasPrefix(got, "true click\nUncaught 1 ") {
		t.Errorf("got %s", got)
	}
}

func TestSerialize(t *testing.T) {
	p := open(t, nil, `<!DOCTYPE html><title>x</title><body onload="1"><script>document.body.append("done")</script><script type=" Application/LD+JSON ">{"@type":"Article"}</script>`, options_{}).settle()
	for scripts, want := range map[bool]string{
		true:  `<!DOCTYPE html><html><head><title>x</title></head><body onload="1"><script>document.body.append("done")</script>done<script type=" Application/LD+JSON ">{"@type":"Article"}</script></body></html>`,
		false: `<!DOCTYPE html><html><head><title>x</title></head><body>done<script type=" Application/LD+JSON ">{"@type":"Article"}</script></body></html>`,
	} {
		c := make(chan string, 1)
		p.Loop.Post(js.SourceUser, func() error {
			s, err := p.Serialize(SerializeOptions{Scripts: scripts})
			if err != nil {
				t.Error(err)
			}
			c <- s
			return nil
		})
		if got := <-c; got != want {
			t.Errorf("got %s", got)
		}
	}
}

func TestTextControlSelectEventIsQueuedAndCoalesced(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"); let events = 0; input.addEventListener("select", () => events++); input.setSelectionRange(0, 1); input.setSelectionRange(0, 2); input.setSelectionRange(0, 2); events`); got != "0" {
		t.Fatalf("select fired synchronously: %s", got)
	}
	p.settle()
	if got := p.eval(`events`); got != "1" {
		t.Fatalf("queued select event count = %s, want 1", got)
	}
}

func TestTextControlSelectEventFiresOnDisconnectedControl(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input").cloneNode(true); let events = 0; input.addEventListener("select", () => events++); input.select(); events`); got != "0" {
		t.Fatalf("select fired synchronously on disconnected control: %s", got)
	}
	p.settle()
	if got := p.eval(`events`); got != "1" {
		t.Fatalf("disconnected select event count = %s, want 1", got)
	}
}

func TestClonedTextControlStartsCollapsedAndQueuesSelect(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	if got := p.eval(`let source = document.querySelector("input"); source.setSelectionRange(0, 1); let clone = source.cloneNode(true); let events = 0; clone.addEventListener("select", () => events++); let initial = clone.selectionStart + "," + clone.selectionEnd; clone.setSelectionRange(1, 2); clone.setSelectionRange(2, 3); initial + "|" + events`); got != "0,0|0" {
		t.Fatalf("clone selection before queued event = %s, want 0,0|0", got)
	}
	p.settle()
	if got := p.eval(`events`); got != "1" {
		t.Fatalf("clone select event count = %s, want 1", got)
	}
}

func TestInputTypeChangePreservesDirtyValueAndResetsSelection(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input type="text"><input type="email">`, options_{}).settle()
	if got := p.eval(`let hidden = document.querySelector("input"); hidden.value = "  foobar  "; hidden.type = "hidden"; let text = document.querySelectorAll("input")[1]; text.value = "foobar"; text.type = "text"; [hidden.value, text.selectionStart].join("|")`); got != "  foobar  |0" {
		t.Fatalf("type-change value and selection = %q, want %q", got, "  foobar  |0")
	}
}

func TestInputTypeChangeUpdatesDefaultValueAndDirtyState(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><form><input name="x" type="text"></form>`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"); input.value = "from-value-mode"; input.type = "hidden"; let attr = input.getAttribute("value"); input.setAttribute("value", "from-attribute"); let changed = input.value; let submitted = new FormData(input.form).get("x"); input.type = "checkbox"; let check = input.value; input.type = "text"; let text = input.value; let checkbox = document.createElement("input"); checkbox.type = "checkbox"; checkbox.setAttribute("value", "saved"); checkbox.type = "text"; let checkboxText = checkbox.value; checkbox.type = "checkbox"; let checkboxAgain = checkbox.value; [attr, changed, submitted, check, text, checkboxText, checkboxAgain].join("|")`); got != "from-value-mode|from-attribute|from-attribute|from-attribute|from-attribute|saved|saved" {
		t.Fatalf("type-change defaults = %q, want %q", got, "from-value-mode|from-attribute|from-attribute|from-attribute|from-attribute|saved|saved")
	}
}

func TestValueMissingRemainsTrueWhenValidationIsBarred(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input id="text" required readonly><input id="check" type="checkbox" required disabled><select id="select" required disabled><option value=""></option></select>`, options_{}).settle()
	if got := p.eval(`let clone = document.createElement("input"); clone.type = "text"; document.body.append(clone); clone.required = true; clone.value = ""; [text.validity.valueMissing,check.validity.valueMissing,select.validity.valueMissing,clone.validity.valueMissing].join("|")`); got != "false|true|true|true" {
		t.Fatalf("barred valueMissing = %s, want false|true|true|true", got)
	}
}

func TestSetRangeTextReplacesAndSelectsRange(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"); input.setRangeText("X", 1, 3, "select"); input.value + "|" + input.selectionStart + "|" + input.selectionEnd`); got != "aXd|1|2" {
		t.Fatalf("setRangeText result = %s, want aXd|1|2", got)
	}
}

func TestSetRangeTextClampsEndpoints(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"); input.setSelectionRange(1, 3); input.setRangeText("X", 99, 100); input.value + "|" + input.selectionStart + "|" + input.selectionEnd`); got != "abcdX|1|3" {
		t.Fatalf("setRangeText clamped result = %s, want abcdX|1|3", got)
	}
	if got := p.eval(`try { input.setRangeText("X", 99, 1); "no error" } catch (e) { e.name }`); got != "IndexSizeError" {
		t.Fatalf("setRangeText start > end error = %s, want IndexSizeError", got)
	}
}

func TestSetRangeTextPreserveSelection(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcdef">`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"); input.setSelectionRange(2, 4); input.setRangeText("XYZ"); input.value + "|" + input.selectionStart + "|" + input.selectionEnd`); got != "abXYZef|2|5" {
		t.Fatalf("setRangeText preserve result = %s, want abXYZef|2|5", got)
	}
	if got := p.eval(`input.setSelectionRange(5, 5); input.setRangeText("Q"); input.selectionStart + "|" + input.selectionEnd`); got != "5|5" {
		t.Fatalf("setRangeText preserve at range end = %s, want 5|5", got)
	}
}

func TestSetRangeTextPreserveWithExplicitRange(t *testing.T) {
	tests := []struct {
		name, replacement string
		from, to          int
		want              string
	}{
		{"replace before selection", "XY", 0, 1, "XYbcdefgh|4|6"},
		{"delete through selection start", "", 2, 4, "abefgh|2|3"},
		{"replace across selection end", "WXYZ", 4, 6, "abcdWXYZgh|3|8"},
		{"replace selection", "Q", 2, 7, "abQh|2|3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := open(t, nil, `<!doctype html><body><input value="abcdefgh">`, options_{}).settle()
			expr := fmt.Sprintf(`let input = document.querySelector("input"); input.setSelectionRange(3, 5); input.setRangeText(%q, %d, %d, "preserve"); input.value + "|" + input.selectionStart + "|" + input.selectionEnd`, tt.replacement, tt.from, tt.to)
			if got := p.eval(expr); got != tt.want {
				t.Fatalf("setRangeText preserve result = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestSetRangeTextSelectionModeIDL(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	for _, expr := range []string{
		`try { input.setRangeText("X", 1); "no error" } catch (e) { e.name }`,
		`try { input.setRangeText("X", 1, 2, "bad"); "no error" } catch (e) { e.name }`,
	} {
		if got := p.eval(`globalThis.input = document.querySelector("input"); ` + expr); got != "TypeError" {
			t.Errorf("%s: got %s, want TypeError", expr, got)
		}
	}
}

func TestSetSelectionRangeEndBeforeStartCollapsesAtEnd(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input value="abcd">`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"); input.setSelectionRange(3, 1); input.selectionStart + "|" + input.selectionEnd`); got != "1|1" {
		t.Fatalf("collapsed selection = %s, want 1|1", got)
	}
}

func TestDataTransferFilesCanBeAssignedToInput(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><input type="file">`, options_{}).settle()
	got := p.eval(`let input = document.querySelector("input"); let dt = new DataTransfer(); let file = new File(["abc"], "a.txt", {type:"text/plain"}); dt.items.add(file); input.files = dt.files; [dt.files.length, dt.files[0] === file, input.files[0] === file, input.files === dt.files, input.files[0].name].join("|")`)
	if got != "1|true|true|true|a.txt" {
		t.Fatalf("DataTransfer file assignment = %s, want 1|true|true|true|a.txt", got)
	}
}

func TestDataTransferStoresStringsAndItems(t *testing.T) {
	p := open(t, nil, `<!doctype html><body>`, options_{}).settle()
	got := p.eval(`let dt = new DataTransfer(); let initial = dt.types; dt.setData("TeXT", "hello"); dt.setData("URL", "# comment\nhttps://a.test/\nhttps://b.test/"); let types = dt.types; let first = dt.items[0]; let saved = ""; dt.setData("text", "updated"); let sameTypes = dt.types === types; dt.items[1].getAsString(value => saved = value); let sync = saved; dt.items.add("extra", "application/x-test"); dt.dropEffect = "move"; dt.dropEffect = "invalid"; dt.effectAllowed = "copyMove"; dt.effectAllowed = "invalid"; JSON.stringify([dt.dropEffect, dt.effectAllowed, Object.isFrozen(types), initial.length, dt.getData("TEXT"), dt.getData("url"), dt.getData("text/uri-list"), first.kind, first.type, first.getAsFile(), sync, sameTypes, dt.types.join(","), dt.items.length, dt.items[2].getAsFile(), dt.items.files, dt.items.fileList, typeof dt.items.item])`)
	if got != `["move","copyMove",true,0,"updated","https://a.test/","# comment\nhttps://a.test/\nhttps://b.test/","string","text/plain",null,"",false,"text/uri-list,text/plain,application/x-test",3,null,null,null,"undefined"]` {
		t.Fatalf("DataTransfer string items = %s", got)
	}
	p.settle()
	if got := p.eval(`saved`); got != "updated" {
		t.Fatalf("getAsString callback value = %s, want updated", got)
	}
	for _, expr := range []string{
		`(() => { try { new DataTransferItem() } catch (e) { return e.name } })()`,
		`(() => { try { new DataTransferItemList() } catch (e) { return e.name } })()`,
		`(() => { let dt = new DataTransfer(); dt.items.add("a", "text"); try { dt.items.add("b", "text/plain") } catch (e) { return e.name } })()`,
	} {
		want := "TypeError"
		if strings.Contains(expr, "dt.items.add") {
			want = "NotSupportedError"
		}
		if got := p.eval(expr); got != want {
			t.Errorf("%s: got %s, want %s", expr, got, want)
		}
	}
	if got := p.eval(`(() => { let dt = new DataTransfer(), file = new File([], "f"); let first = dt.items.add("x", "text/x"); let second = dt.items.add(file); let files = dt.files; dt.items.remove(0); dt.items.remove(999); let middle = [dt.items.length, dt.items[0] === second, files.length, files[0] === file, second.kind, second.getAsFile() === file, first.getAsFile()]; dt.items.clear(); return JSON.stringify([middle, dt.items.length, files.length, dt.types.length]) })()`); got != `[[1,true,1,true,"file",true,null],0,0,0]` {
		t.Fatalf("DataTransfer item removal and clearing = %s", got)
	}
}

func TestDataTransferFilesStayLiveWhenAssigned(t *testing.T) {
	p := open(t, nil, `<!doctype html><body><form><input type="file" name="f"></form>`, options_{}).settle()
	if got := p.eval(`let input = document.querySelector("input"), dt = new DataTransfer(); input.files = dt.files; input.files = null; let file = new File(["new"], "later.txt"); dt.items.add(file); [input.files === dt.files, input.files.length, input.files[0] === file, new FormData(input.form).get("f") === file].join("|")`); got != "true|1|true|true" {
		t.Fatalf("live DataTransfer file list = %s, want true|1|true|true", got)
	}
	if got := p.eval(`try { input.files = {}; "no error" } catch (e) { e.name }`); got != "TypeError" {
		t.Fatalf("non-FileList assignment = %s, want TypeError", got)
	}
}

func TestTextAddedToSVGScriptRuns(t *testing.T) {
	check(t, options_{}, `<svg><script></script></svg>`,
		`document.querySelector("svg > script").textContent = "globalThis.ran = 1"; ran`, "1")
}

func TestTypingIntoControls(t *testing.T) {
	for _, c := range []struct{ html, want string }{
		{`<textarea id=i></textarea>`, "1.5"},
		{`<textarea id=i>ab</textarea>`, "1.5ab"},
		{`<input id=i>`, "1.5"},
		{`<input id=i type=email>`, "1.5"},
		{`<input id=i type=number>`, "1.5"},
		{`<input id=i type=password maxlength=2>`, "1."},
		{`<input id=i readonly value=x>`, "x"},
		{`<input id=i type=date>`, ""},
	} {
		p := open(t, nil, c.html, options_{}).settle()
		p.eval(`i.focus(); "x"`)
		for _, key := range []string{"1", ".", "5"} {
			for _, down := range []bool{true, false} {
				done := make(chan error, 1)
				p.Loop.Post(js.SourceUser, func() error {
					done <- p.Key(KeyInput{Key: key, Down: down})
					return nil
				})
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
		}
		if got := p.eval(`i.value`); got != c.want {
			t.Errorf("%s: value %q, want %q", c.html, got, c.want)
		}
		p.close()
	}
}

// Submissions in one task: which of them navigate.
func TestSubmitTwice(t *testing.T) {
	for _, c := range []struct{ script, want string }{
		{`b.onclick = () => { f.submit(); n.value = 2 }; b.click()`, "https://a.test/t?n=2"},
		{`b.onclick = () => { f.target = "_top"; f.submit(); f.target = ""; n.value = 2 }; b.click()`, "https://a.test/t?n=2"},
		{`f.submit(); n.value = 2; f.submit()`, "https://a.test/t?n=2"},
		{`f.submit(); location = "/l"`, "https://a.test/l"},
		{`f.submit(); location.hash = "x"`, "https://a.test/t?n=1"},
		{`f.onsubmit = () => { location = "/l" }; b.click()`, "https://a.test/l https://a.test/t?n=1"},
	} {
		h := &host{}
		p := open(t, h, `<form id=f action="https://a.test/t"><input name=n id=n value=1><button id=b>go</button></form>`, options_{}).settle()
		p.eval(c.script + `; ""`)
		p.settle()
		var got []string
		h.mu.Lock()
		for _, n := range h.nav {
			got = append(got, n.URL)
		}
		h.mu.Unlock()
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %s, want %s", c.script, s, c.want)
		}
		p.close()
	}
}
