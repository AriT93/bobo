package broker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
)

func settle(t *testing.T, p *Page, timeout time.Duration) ipc.Settled {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	s, err := p.Settle(ctx, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func document(t *testing.T, p *Page, scripts bool) *Document {
	t.Helper()
	d, err := p.Document(context.Background(), ipc.DocumentParams{Scripts: scripts})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// serve answers with files. The header is for the first of them, "/".
func serve(t *testing.T, header http.Header, files map[string]string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			for k, vs := range header {
				w.Header()[k] = vs
			}
		}
		switch {
		case strings.HasSuffix(r.URL.Path, ".js"):
			w.Header().Set("Content-Type", "text/javascript")
		case strings.HasSuffix(r.URL.Path, ".css"):
			w.Header().Set("Content-Type", "text/css")
		case strings.HasSuffix(r.URL.Path, ".json"):
			w.Header().Set("Content-Type", "application/json")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		fmt.Fprint(w, text)
	}))
	t.Cleanup(s.Close)
	return s
}

// TestStyleSheets checks that sheets arrive, those of other origins included,
// and that nothing but a sheet does.
func TestStyleSheets(t *testing.T) {
	other := serve(t, nil, map[string]string{"/o.css": `#a{height:7px}`, "/data.json": `#a{height:9px}`, "/page": `#a{height:9px}`})
	files := map[string]string{
		"/": `<!DOCTYPE html><link rel=stylesheet href=a.css><link rel=stylesheet href="` + other.URL + `/o.css">
<link rel=stylesheet href="` + other.URL + `/data.json"><link rel=stylesheet href="` + other.URL + `/page"><div id=a></div><script>var size = [a.offsetWidth, a.offsetHeight].join()</script>`,
		"/a.css": `@import "b.css";`, "/b.css": `#a{width:5px}`,
	}
	for policy, size := range map[string]string{"": "5,7", "style-src " + other.URL: "1264,7"} {
		s := serve(t, http.Header{"Content-Security-Policy": {policy}}, files)
		b, r := newBroker(t, "content", Limits{})
		p := open(t, b, s.URL+"/")
		settle(t, p, time.Minute)
		if want(t, p, `size`, size); t.Failed() {
			t.Error(r.text())
		}
	}
}

func TestLoad(t *testing.T) {
	other := serve(t, nil, map[string]string{"/x.js": `document.body.append("|other"); throw new Error("private")`, "/data.json": `{"secret": 1}`})
	s := serve(t, http.Header{"Set-Cookie": {"open=1", "hidden=2; HttpOnly"}}, map[string]string{
		"/": `<!DOCTYPE html><title>Tést</title><body onload="document.body.append('|load')"><script src=a.js></script>
<script src="` + other.URL + `/x.js"></script><script src="` + other.URL + `/data.json"></script>
<script type=module>import v from "./m.js"; document.body.append("|" + v); let r = await fetch("late.json"); document.body.append("|" + (await r.json()).v);
history.pushState(null, "", "/moved"); console.log("cookie", document.cookie); document.cookie = "own=3"; setTimeout(() => document.body.append("|timer"), 50)</script>`,
		"/a.js":      `document.write("<p>written</p>")`,
		"/m.js":      `export default "module"`,
		"/late.json": `{"v": "fetched"}`,
	})
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL+"/")
	if got := settle(t, p, time.Minute); !got.Loaded || !got.Settled {
		t.Errorf("%+v\n%s", got, r.text())
	}
	d := document(t, p, false)
	if want := `<body><p>written</p>`; !strings.Contains(d.HTML, want) || strings.Contains(d.HTML, "script") {
		t.Error(d.HTML)
	}
	for _, part := range []string{"|other", "|module", "|load", "|fetched", "|timer"} {
		if !strings.Contains(d.HTML, part) {
			t.Errorf("no %q in %s", part, d.HTML)
		}
	}
	if d.Title != "Tést" || d.URL != s.URL+"/moved" || d.Status != 200 {
		t.Errorf("%+v", d)
	}
	if !strings.Contains(document(t, p, true).HTML, "onload=") {
		t.Error("the scripts are gone")
	}
	text := r.text()
	// The error of another origin has no details, and its data does not arrive.
	if !strings.Contains(text, "cookie open=1") || strings.Contains(text, "hidden") || !strings.Contains(text, "Script error.") || strings.Contains(text, "private") || strings.Contains(text, "secret") {
		t.Error(text)
	}
	want(t, p, `document.cookie`, "open=1; own=3")
}

func TestPolicy(t *testing.T) {
	other := serve(t, nil, map[string]string{"/x.js": `log.push("other")`})
	files := map[string]string{
		"/": `<script nonce=n>var log = []</script><script>log.push("inline")</script><script src=a.js></script>
<script nonce=n>try { eval("log.push('eval')") } catch (e) { log.push(e.name) } try { new Function("1") } catch (e) { log.push(e.name) }</script>
<script src="` + other.URL + `/x.js"></script><p onclick="log.push('handler')">`,
		"/a.js": `log.push("own")`,
	}
	s := serve(t, http.Header{"Content-Security-Policy": {"script-src 'self' 'nonce-n'"}}, files)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL+"/")
	settle(t, p, time.Minute)
	want(t, p, `document.querySelector("p").click(); log.join()`, "own,TypeError,TypeError")
	want(t, p, `typeof WebAssembly`, "undefined")
	if !strings.Contains(r.text(), "content security policy") {
		t.Error(r.text())
	}
}

// TestBrokerPolicy asks as a process that ignores the policy would.
func TestBrokerPolicy(t *testing.T) {
	other := serve(t, nil, map[string]string{"/x": `x`})
	s := serve(t, http.Header{"Content-Security-Policy": {"default-src 'self'"}}, map[string]string{"/": "", "/x": "x"})
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL+"/")
	want(t, p, `fetch("/x").then(r => r.status)`, "200")
	want(t, p, `fetch("`+other.URL+`/x", {mode: "no-cors"}).catch(String)`, "TypeError: Failed to fetch")
}

func TestNavigation(t *testing.T) {
	s := serve(t, nil, map[string]string{"/": `<form method=post action=/post><input name=a value="1 2"></form><script>location = "/next?x"; location.href = "file:///etc"; document.forms[0].submit()</script>`})
	b, _ := newBroker(t, "content", Limits{})
	c := make(chan ipc.Navigation, 10)
	b.config.OnNavigate = func(_, _ *Page, n ipc.Navigation) { c <- n }
	p := open(t, b, s.URL+"/")
	settle(t, p, time.Minute)
	if n := <-c; n.URL != s.URL+"/next?x" || n.Method != "GET" {
		t.Error(n)
	}
	if n := <-c; n.URL != s.URL+"/post" || n.Method != "POST" || string(n.Body) != "a=1+2" {
		t.Error(n)
	}
}

// TestHostilePages has documents that try to run or grow forever. The page
// ends or goes on, and the broker keeps its word in every case.
func TestHostilePages(t *testing.T) {
	for name, src := range map[string]string{
		"write loop":        `<script>for (;;) document.write("<b>x")</script>`,
		"write itself":      `<script>function f() { document.write("<script>f()<\/script>") } f()</script>`,
		"observer":          `<body><script>new MutationObserver(() => { document.body.innerHTML = "<i>x</i>" }).observe(document.body, {childList: true}); document.body.innerHTML = "x"</script>`,
		"inserted scripts":  `<body><script>function f() { let s = document.createElement("script"); s.textContent = "f()"; document.body.append(s) } f()</script>`,
		"load handlers":     `<body><script>function f() { let s = document.createElement("script"); s.src = "/a.js"; s.onload = f; document.body.append(s) } f()</script>`,
		"events":            `<body><script>onx = () => dispatchEvent(new Event("x")); addEventListener("x", onx); onx()</script>`,
		"deep tree":         `<body><script>let n = document.body; for (let i = 0; i < 200000; i++) n = n.appendChild(document.createElement("a")); n.textContent = "deep"; document.body.cloneNode(true).outerHTML.length; document.body.querySelectorAll("a a").length</script>`,
		"custom elements":   `<body><script>customElements.define("x-y", class extends HTMLElement { connectedCallback() { this.append(document.createElement("x-y")) } }); document.body.append(document.createElement("x-y"))</script>`,
		"xml depth":         `<script>new DOMParser().parseFromString("<a>".repeat(300000) + "</a>".repeat(300000), "text/xml")</script>`,
		"timers":            `<body><script>(function f() { document.body.append("x"); setTimeout(f) })()</script>`,
		"attribute handler": `<body onclick="this.click()"><script>document.body.click()</script>`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := serve(t, nil, map[string]string{"/": "<title>t</title>" + src, "/a.js": ""})
			b, r := newBroker(t, "content", Limits{})
			b.config.Limits.Task, b.config.Limits.Overdue = 2*time.Second, 2*time.Minute
			p := open(t, b, s.URL+"/")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got, err := p.Settle(ctx, 100*time.Millisecond)
			if err != nil {
				t.Fatal(err, r.text())
			}
			d, err := p.Document(context.Background(), ipc.DocumentParams{})
			if err != nil {
				t.Fatal(err, r.text())
			}
			if d.Title != "t" {
				t.Errorf("%+v %.300s", d, d.HTML)
			}
			t.Logf("%+v, %d bytes, console %.300q", got, len(d.HTML), r.text())
		})
	}
}

func TestImages(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		if r.URL.Path == "/cors" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		if r.Referer() != "" {
			t.Error("unexpected referrer")
		}
		fmt.Fprint(w, `<svg width="12" height="7"/>`)
	}))
	defer other.Close()
	s := serve(t, nil, map[string]string{"/": `<!doctype html><img id=a referrerpolicy=no-referrer src="` + other.URL + `/image">
 <img id=b referrerpolicy=no-referrer crossorigin src="` + other.URL + `/cors">
 <img id=c referrerpolicy=no-referrer crossorigin src="` + other.URL + `/blocked">`})
	b, _ := newBroker(t, "content", Limits{})
	b.config.AllowHeavyResources = true
	p := open(t, b, s.URL)
	settle(t, p, time.Minute)
	want(t, p, `[a.naturalWidth,a.offsetHeight,b.naturalWidth,c.naturalWidth].join()`, "12,7,12,0")
}

func TestHTTPOnLoopback(t *testing.T) {
	s := serve(t, nil, map[string]string{"/": `<script src="/script.js"></script>`, "/script.js": "window.loaded = true"})
	b, _ := newBroker(t, "content", Limits{})
	b.config.Client = fetch.New(fetch.Config{
		Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		LookupIP: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	})
	p := open(t, b, strings.Replace(s.URL, "127.0.0.1", "example.test", 1))
	settle(t, p, 30*time.Second)
	want(t, p, "window.loaded", "true")
}
