package web

import (
	"strings"
	"testing"
	"time"
)

const at = "https://a.test/dir/"

func TestSheets(t *testing.T) {
	h := &host{files: map[string]string{
		at + "a.css": `@import "b.css"; @import "print.css" print; #a{width:10px}`,
		at + "b.css": `@import "a.css"; #a{height:20px;width:99px}`,
		at + "c.css": `#a{width:30px}`, at + "print.css": `#a{height:1px}`,
		at + "alt.css": `#a{width:40px}`, at + "bad.css": `@import "none.css"; #b{width:7px}`,
		at + "text": `#a{width:50px}`,
	}, wait: map[string]chan struct{}{at + "b.css": make(chan struct{})}}
	p := open(t, h, `<!DOCTYPE html><link rel=stylesheet href=a.css onload="log('a loaded')"><script>log("inline", a0())
function a0() { return document.querySelector("link").sheet !== 0 }</script>
<link rel=stylesheet href=text onerror="log('wrong type')"><link rel=stylesheet href=missing.css onerror="log('missing')">
<link rel=stylesheet href=bad.css onerror="log('import failed')"><link rel=preload as=style href=c.css onload="log('preload'); this.onload=null">
<link id=alt rel="alternate stylesheet" title=x href=alt.css><div id=a>a</div><div id=b>b</div><script>log("width", a.offsetWidth, a.offsetHeight, b.offsetWidth)</script>
<body onload="log('load')">`, laidOut)
	time.Sleep(20 * time.Millisecond)
	if s := p.h.take(); strings.Contains(s, "inline") || strings.Contains(s, "width") {
		t.Errorf("a script did not wait: %q", s)
	}
	close(h.wait[at+"b.css"])
	p.settle()
	got := p.h.take()
	for _, want := range []string{"a loaded", "inline true", "wrong type", "missing", "import failed", "width 10 20 7", "preload"} {
		if !strings.Contains("\n"+got+"\n", "\n"+want+"\n") {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "\nload") {
		t.Errorf("the load event is not the last: %s", got)
	}
	for _, c := range [][2]string{
		{`var l = document.querySelector("link"); l.disabled = true; a.offsetWidth > 100`, "true"},
		{`l.disabled = false; a.offsetWidth > 100`, "true"}, // it is fetched again
	} {
		if got := p.eval(c[0]); got != c[1] {
			t.Errorf("%s gave %s", c[0], got)
		}
	}
	p.settle()
	for _, c := range [][3]string{
		{`l.media = "print"`, `a.offsetWidth > 100`, "true"},
		{`l.media = "(min-width: 100px)"`, `a.offsetWidth`, "10"},
		{`l.href = "c.css"`, `a.offsetWidth`, "30"},
		{`alt.disabled = true; alt.disabled = false`, `a.offsetWidth`, "40"},
		{`alt.remove(); l.rel = "x"`, `a.offsetWidth > 100`, "true"},
		{`var s = document.createElement("style"); s.textContent = "#a{width:60px}"; document.head.append(s)`, `a.offsetWidth`, "60"},
		{`s.firstChild.data = "#a{width:61px}"`, `a.offsetWidth`, "61"},
		{`s.append("#a{width:62px}")`, `a.offsetWidth`, "62"},
		{`s.media = "print"`, `a.offsetWidth > 100`, "true"},
		{`s.media = ""; s.disabled = true`, `[s.disabled, a.offsetWidth > 100].join()`, "true,true"},
		{`s.disabled = false; s.type = "x"; s.textContent += " "`, `a.offsetWidth > 100`, "true"},
	} {
		p.eval(c[0])
		p.settle()
		if got := p.eval(c[1]); got != c[2] {
			t.Errorf("%s: %s gave %s, not %s", c[0], c[1], got, c[2])
		}
	}
}

// TestSheetTime has a sheet that never comes.
func TestSheetTime(t *testing.T) {
	old := sheetTime
	sheetTime = 30 * time.Millisecond
	defer func() { sheetTime = old }()
	h := &host{wait: map[string]chan struct{}{at + "a.css": make(chan struct{})}}
	p := open(t, h, `<link rel=stylesheet href=a.css onerror="log('error')"><script>log("script")</script><body onload="log('load')">`, laidOut).settle()
	if s := p.h.take(); !strings.HasSuffix(s, "\nload") || !strings.Contains(s, "script") || !strings.Contains(s, "\nerror") {
		t.Error(s)
	}
}

func TestSheetPolicy(t *testing.T) {
	o := laidOut
	o.policies = []string{"style-src 'nonce-n'; img-src 'self'"}
	h := &host{files: map[string]string{at + "a.css": `#a{width:10px}`}}
	p := open(t, h, `<style>#a{height:5px}</style><style nonce=n>#a{height:6px}</style><link rel=stylesheet href=a.css><div id=a></div>
<img src=x.png onload="log('image')"><img src=https://b.test/x.png onerror="log('no image')">`, o).settle()
	s := p.h.take()
	for _, want := range []string{"forbids an inline style sheet", "forbids https://a.test/dir/a.css", "\nimage", "\nno image"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in %s", want, s)
		}
	}
	if len(h.asks) != 0 {
		t.Error("it was requested")
	}
	if v := p.eval(`a.offsetHeight + document.querySelectorAll("style")[1].nonce`); v != "6n" {
		t.Error(v)
		t.Error(s)
	}
}

func TestImages(t *testing.T) {
	p := check(t, laidOut, `<!DOCTYPE html><img id=a src=a.png width=40 height=30><img id=b srcset="b.png 1x, c.png 2x"><img id=c><img id=d src=""><img id=e src=e.png width=200 height=100 style="width:100px;height:auto">`,
		`[a.complete, a.naturalWidth, a.naturalHeight, a.width, a.currentSrc].join()`, "true,40,30,40,https://a.test/dir/a.png",
		`[b.complete, b.naturalWidth, b.currentSrc].join()`, "true,1,https://a.test/dir/b.png",
		`[c.complete, c.naturalWidth, d.complete, d.naturalWidth].join()`, "true,0,true,0",
		`[e.width, e.height].join()`, "100,50",
		`var i = new Image(); i.onload = () => log("loaded", i.complete); i.src = "x.png"; i.decode().then(() => log("decoded")); i.complete`, "false")
	p.settle()
	if s := p.h.take(); s != "decoded\nloaded true" {
		t.Error(s)
	}
}
