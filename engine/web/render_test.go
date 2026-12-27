package web

import (
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
)

var laidOut = options_{layout: Rendered(layout.Options{Width: 800, Height: 600})}

func TestRendered(t *testing.T) {
	p := check(t, laidOut, `<!DOCTYPE html><style>body{margin:0} #a{width:100px;height:50px} .no{display:none} input:checked+b{display:none} :focus{outline-style:solid}
@media (max-width:500px){#a{width:40px}} x-y:not(:defined){display:none}</style>
<div id=a>one <span class=no>two</span></div><input id=c type=checkbox><b id=b>b</b><x-y id=x>x</x-y><div id=h></div><input id=i placeholder=p>`,
		`[a.offsetWidth, a.getBoundingClientRect().height, a.innerText, getComputedStyle(a).width].join()`, "100,50,one,100px",
		`a.firstElementChild.checkVisibility() + "," + a.checkVisibility()`, "false,true",
		`a.style.visibility = "hidden"; let v = [a.checkVisibility(), a.checkVisibility({visibilityProperty: true})].join(); a.style.visibility = ""; v`, "true,false",
		`c.checked = true; b.offsetWidth`, "0",
		`c.click(); b.offsetWidth > 0`, "true",
		`i.focus(); getComputedStyle(i).outlineStyle`, "solid",
		`i.matches(":placeholder-shown") + "," + (i.value = "v", i.matches(":placeholder-shown"))`, "true,false",
		`x.checkVisibility() + "," + (customElements.define("x-y", class extends HTMLElement {}), x.checkVisibility())`, "false,true",
		// Hits do not show what is in a shadow tree.
		`h.attachShadow({mode: "open"}).innerHTML = "<p id=in style='height:20px;margin:0'></p>"; let r = h.getBoundingClientRect();
		 let e = document.elementFromPoint(5, r.top + 5), f = h.shadowRoot.elementFromPoint(5, r.top + 5); [e.id, f.id, document.elementsFromPoint(5, r.top + 5).map(e => e.localName)].join()`, "h,in,div,body,html",
		`h.shadowRoot.innerHTML = "<div id=s style='height:30px;overflow:auto'><p style='height:100px;margin:0'></p></div>"; let s = h.shadowRoot.getElementById("s"); s.scrollTop = 500; [s.scrollTop, s.firstChild.getBoundingClientRect().top - s.getBoundingClientRect().top].join()`, "70,-70",
		`a.scrollTop = 9; scrollTo(0, 1e5); [a.scrollTop, scrollY].join()`, "0,0",
		`h.shadowRoot.innerHTML = "<p style='height:2000px'></p>"; scrollTo(0, 1e5); let y = Math.abs(scrollY + 600 - document.documentElement.scrollHeight) < 1 && scrollY > 1400; scrollTo(0, 0); y`, "true",
		`let m = matchMedia("(max-width: 500px)"); m.onchange = e => log(e.type, e.matches, a.offsetWidth); addEventListener("resize", () => log("resize", innerWidth)); m.matches`, "false",
	)
	p.Loop.Post(js.SourceUser, func() error { p.SetViewport(400, 300); return nil })
	p.settle()
	if s := p.h.take(); s != "resize 400\nchange true 40" {
		t.Errorf("after the viewport changed: %q", s)
	}
}

// TestRenderedParsing reads text that the parser still adds to.
func TestRenderedParsing(t *testing.T) {
	check(t, laidOut, `<p id=p>a<script>window.a = p.innerText</script><b>b</b> c<script>window.b = p.innerText</script>`,
		`a + "," + b`, "a,ab c")
}

func TestRenderedDeadline(t *testing.T) {
	o := laidOut
	o.limit = 50 * time.Millisecond
	p := open(t, nil, `<body>`, o).settle()
	p.eval(`for (;;) { document.body.append(document.createElement("p")); document.body.offsetHeight }`)
	if s := p.h.take(); s != "" && s != "a script was stopped because it took too long" {
		t.Error(s)
	}
}

func TestLinkLabels(t *testing.T) {
	p := open(t, nil, `<style>.h{display:none} .c{display:contents} b{text-transform:uppercase}</style>
<a href=1>one</a><a href=2 class=h>two</a><a href=3 data-bobo-link-label=no>t<i class=h>h</i>ree</a><a href=4 class=c><b>four</b></a><a class=h>five</a><svg><a href=6>six</a></svg>`, laidOut).settle()
	got := make(chan string, 1)
	p.Loop.Post(js.SourceUser, func() error {
		s, err := p.Serialize(SerializeOptions{Labels: true})
		if err != nil {
			s = err.Error()
		}
		got <- s
		return nil
	})
	_, s, _ := strings.Cut(<-got, "<body>")
	want := `<a href="1">one</a><a href="2" class="h" data-bobo-link-label="">two</a><a href="3" data-bobo-link-label="tree">t<i class="h">h</i>ree</a><a href="4" class="c" data-bobo-link-label="FOUR"><b>four</b></a><a class="h">five</a><svg><a href="6">six</a></svg></body></html>`
	if s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	if s := p.eval(`document.querySelectorAll("[data-bobo-link-label]").length`); s != "1" {
		t.Errorf("the page has %s labels", s)
	}
}
