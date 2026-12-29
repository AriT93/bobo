package broker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
)

// The test binary is also the content process, an honest or a hostile one, and
// a broker to kill. None of this is in the product.
func TestMain(m *testing.M) {
	// Anything but a flag names a child, which must never run the tests.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch mode := os.Args[1]; mode {
		case "content":
			os.Exit(content.Main("test", os.Args[2:]))
		case "victim":
			victim(os.Args[2:])
		default:
			hostile(mode)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

var sandboxed = sync.OnceValue(func() error {
	b, err := New(Config{Version: "test", Program: self(), Args: []string{"content"}, Limits: Limits{Start: 2 * time.Minute}})
	if err != nil {
		return err
	}
	defer b.Close()
	_, err = b.Open(context.Background(), "about:blank")
	return err
})

func self() string {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return exe
}

type recorder struct {
	mu    sync.Mutex
	lines []string
	gone  map[*Page]*PageError
}

func (r *recorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.lines, "\n")
}

// newBroker makes a broker with the sandbox if the system has one. Limits do
// not depend on it.
func newBroker(t *testing.T, mode string, l Limits) (*Broker, *recorder) {
	t.Helper()
	// Times that a test does not choose must not matter on a slow machine.
	def(&l.Task, 5*time.Minute)
	def(&l.Eval, 5*time.Minute)
	def(&l.Answer, time.Minute)
	def(&l.Start, 2*time.Minute)
	c := Config{Version: "test", Program: self(), Args: []string{mode}, Limits: l}
	if err := sandboxed(); err != nil {
		if os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") == "1" {
			t.Fatal(err)
		}
		t.Log("without a sandbox: ", err)
		c.AllowNoSandbox = true
	}
	r := &recorder{gone: map[*Page]*PageError{}}
	c.OnConsole = func(_ *Page, m ipc.ConsoleMessage) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.lines = append(r.lines, m.Level+": "+m.Text)
	}
	c.OnGone = func(p *Page, err *PageError) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.gone[p] = err
	}
	b, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b, r
}

func open(t *testing.T, b *Broker, url string) *Page {
	t.Helper()
	p, err := b.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func eval(p *Page, src string) (string, error) {
	v, err := p.Eval(context.Background(), "test.js", src)
	return v.Text, err
}

func want(t *testing.T, p *Page, src, text string) {
	t.Helper()
	if got, err := eval(p, src); err != nil || got != text {
		t.Errorf("%.200s: %q, %v; want %q", src, got, err, text)
	}
}

func code(err error) string {
	var p *PageError
	var e *ipc.Error
	switch {
	case errors.As(err, &p):
		return p.Code
	case errors.As(err, &e):
		return e.Code
	}
	return fmt.Sprint(err)
}

// told waits until n pages were reported as gone. That comes just after their
// Done.
func (r *recorder) told(n int) bool {
	for range 1000 {
		r.mu.Lock()
		got := len(r.gone)
		r.mu.Unlock()
		if got >= n {
			return got == n
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// gone waits for the end of a page.
func gone(t *testing.T, p *Page, wanted string) {
	t.Helper()
	select {
	case <-p.Done():
	case <-time.After(time.Minute):
		t.Fatal("the page is still there")
	}
	if got := code(p.Err()); got != wanted {
		t.Errorf("ended with %v, want %s", p.Err(), wanted)
	}
}

// add is a module with one function that adds two numbers.
var add = "new Uint8Array([0,97,115,109,1,0,0,0,1,7,1,96,2,127,127,1,127,3,2,1,0,7,7,1,3,97,100,100,0,0,10,9,1,7,0,32,0,32,1,106,11])"

func TestEval(t *testing.T) {
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, "about:blank")
	t.Log(p.Sandbox())
	if p.Origin() != "null" {
		t.Error(p.Origin())
	}
	want(t, p, `1 + 1`, "2")
	want(t, p, `var kept = {a: [1, "x"]}; kept`, `{"a":[1,"x"]}`)
	want(t, p, `kept.a.length`, "2")
	want(t, p, `undefined`, "undefined")
	want(t, p, `new Promise(done => setTimeout(done, 20, "later"))`, "later")
	want(t, p, `new Promise(done => { let n = 0; const id = setInterval(() => { if (++n == 3) { clearInterval(id); done(n) } }, 1) })`, "3")
	want(t, p, `new WebAssembly.Instance(new WebAssembly.Module(`+add+`)).exports.add(20, 22)`, "42")
	want(t, p, `WebAssembly.instantiate(`+add+`).then(m => m.instance.exports.add(1, 2))`, "3")
	want(t, p, `typeof SharedArrayBuffer`, "undefined")
	_, offset := time.Now().Zone()
	want(t, p, `new Date().getTimezoneOffset()`, fmt.Sprint(-offset/60))
	t.Run("time zone", func(t *testing.T) {
		if _, err := time.LoadLocation("Asia/Kolkata"); err != nil {
			t.Skip(err)
		}
		t.Setenv("TZ", "Asia/Kolkata")
		want(t, open(t, b, "about:blank"), `new Date().getTimezoneOffset()`, "-330")
	})
	if _, err := eval(p, `throw new TypeError("no")`); code(err) != ipc.CodeException || !strings.Contains(err.Error(), "TypeError: no") {
		t.Error(err)
	}
	if _, err := eval(p, `Promise.reject(new RangeError("async"))`); code(err) != ipc.CodeException || !strings.Contains(err.Error(), "async") {
		t.Error(err)
	}
	if _, err := eval(p, `"x".repeat(1e6)`); code(err) != ipc.CodeTooLarge {
		t.Error(err)
	}
	want(t, p, `console.log("hello", 1, {}); setTimeout(() => { throw new Error("late") }); Promise.reject(7); 1`, "1")
	want(t, p, `new Promise(done => setTimeout(done, 50, "end"))`, "end")
	for _, line := range []string{"log: hello 1 [object Object]", "error: Uncaught Error: late", "error: Uncaught (in promise) 7"} {
		if !strings.Contains(r.text(), line) {
			t.Errorf("%q is not in the console:\n%s", line, r.text())
		}
	}
	p.Close()
	if _, err := eval(p, `1`); code(err) != ipc.CodeClosed {
		t.Error(err)
	}
}

func TestDeadline(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, "about:blank")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	for _, src := range []string{`for (;;);`, `new Promise(() => {})`} {
		if _, err := p.Eval(ctx, "x", src); code(err) != ipc.CodeDeadline {
			t.Errorf("%s: %v", src, err)
		}
	}
	ctx, cancel = context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := p.Eval(ctx, "x", `for (;;);`); err != context.Canceled {
		t.Error(err)
	}
	want(t, p, `"still here"`, "still here")
}

func TestFetch(t *testing.T) {
	var mu sync.Mutex
	var seen []*http.Request
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r)
		mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "secret", Value: "cookie", HttpOnly: true})
		w.Header().Set("X-Test", "yes")
		fmt.Fprintf(w, `{"method":%q}`, r.Method)
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Write(b)
	})
	mux.HandleFunc("/again", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/echo", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 5<<20)) })
	mux.HandleFunc("/add.wasm", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/wasm")
		b, _ := base64.StdEncoding.DecodeString("AGFzbQEAAAABBwFgAn9/AX8DAgEABwcBA2FkZAAACgkBBwAgACABagsAAAA=")
		w.Write(b[:len(b)-3])
	})
	s, other := httptest.NewServer(mux), httptest.NewServer(mux)
	defer s.Close()
	defer other.Close()
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL+"/page?q#f")
	if p.Origin() != s.URL {
		t.Error(p.Origin())
	}
	want(t, p, `fetch("data").then(r => r.json()).then(j => j.method)`, "GET")
	want(t, p, `fetch("/data", {method: "POST", body: "x", headers: {"X-A": "b", "Cookie": "a=b", "Origin": "https://bank.example"}})
		.then(r => [r.status, r.ok, r.type, r.headers.get("x-test"), r.headers.get("set-cookie"), r.url])`, `[200,true,"basic","yes",null,"`+s.URL+`/data"]`)
	mu.Lock()
	last := seen[len(seen)-1]
	mu.Unlock()
	if h := last.Header; h.Get("X-A") != "b" || h.Get("Cookie") != "secret=cookie" || h.Get("Origin") != s.URL || h.Get("Referer") != s.URL+"/page?q" {
		t.Error(h)
	}
	want(t, p, `fetch("/echo", {method: "POST", body: "é".repeat(1e6)}).then(r => r.text()).then(s => s.length)`, "1000000")
	want(t, p, `fetch("/again", {method: "POST", body: new Uint8Array([65, 66])}).then(r => r.text().then(s => s + r.redirected))`, "ABtrue")
	want(t, p, `fetch("/big").then(r => r.arrayBuffer()).then(b => b.byteLength)`, fmt.Sprint(5<<20))
	want(t, p, `WebAssembly.instantiateStreaming(fetch("/add.wasm")).then(m => m.instance.exports.add(2, 3))`, "5")
	want(t, p, `fetch("/x").then(r => r.text().then(() => r.text())).catch(e => e.name)`, "TypeError")
	// More requests than the protocol has room for, and bodies that nobody reads.
	want(t, p, `Promise.all(Array.from({length: 400}, (_, i) => fetch("/n" + i))).then(a => a.length)`, "400")
	// Another origin without CORS. The script does not learn the reason.
	want(t, p, `fetch("`+other.URL+`").catch(String)`, "TypeError: Failed to fetch")
	want(t, p, `fetch("`+other.URL+`", {mode: "no-cors"}).then(r => [r.type, r.status, r.url])`, `["opaque",0,""]`)
	want(t, p, `fetch("file:///etc/passwd").catch(e => e.name)`, "TypeError")
	want(t, p, `fetch("/", {method: "TRACE"}).catch(e => e.name)`, "TypeError")
	if !strings.Contains(r.text(), "CORS") {
		t.Error(r.text())
	}
	// A page that did not come from this computer cannot reach it.
	q := open(t, b, "about:blank")
	want(t, q, `fetch("`+s.URL+`", {mode: "no-cors"}).catch(e => e.name)`, "TypeError")

	for _, bad := range []string{"file:///etc/passwd", "data:,x", "nonsense"} {
		if _, err := b.Open(context.Background(), bad); code(err) != ipc.CodeBadURL {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestReferrerThroughContentAndBroker(t *testing.T) {
	var mu sync.Mutex
	seen := make(map[string]string)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.RequestURI()] = r.Header.Get("Referer")
		mu.Unlock()
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<base href="/other/"><script src="script.js"></script><img src="image.png"><link rel="stylesheet" href="style.css"><iframe srcdoc="&lt;img src='/srcdoc-image.png'&gt;&lt;script&gt;fetch('/echo?case=srcdoc')&lt;/script&gt;"></iframe>`)
		case "/policy-page":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Referrer-Policy", "origin")
			fmt.Fprint(w, `<script referrerpolicy="" src="/policy-script.js"></script><img referrerpolicy="" src="/policy-image.png"><link rel="stylesheet" referrerpolicy="" href="/policy-style.css">`)
		case "/other/script.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `globalThis.scriptLoaded=true`)
		case "/other/style.css":
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, `body { color: black }`)
		case "/other/image.png":
			w.Header().Set("Content-Type", "image/png")
			fmt.Fprint(w, "not-a-real-image")
		case "/other/worker.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `fetch("/worker-data").then(() => { const x=new XMLHttpRequest; x.onload=()=>postMessage("done"); x.open("GET", "/worker-xhr"); x.send() })`)
		case "/policy-script.js":
			w.Header().Set("Content-Type", "text/javascript")
		case "/policy-style.css":
			w.Header().Set("Content-Type", "text/css")
		case "/policy-image.png":
			w.Header().Set("Content-Type", "image/png")
		case "/echo":
			w.Header().Set("Access-Control-Allow-Origin", "*")
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: ready\n\n")
		case "/worker-data":
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer s.Close()
	b, _ := newBroker(t, "content", Limits{})
	b.config.AllowHeavyResources = true
	p := open(t, b, s.URL+"/page?q=base")
	defer p.Close()

	want(t, p, `fetch("/echo?case=default").then(r => r.text())`, "")
	want(t, p, `fetch("/echo?case=empty", {referrer:""}).then(r => r.text())`, "")
	want(t, p, `fetch("/echo?case=same", {referrer:`+fmt.Sprintf("%q", s.URL+"/chosen?q=ok")+`}).then(r => r.text())`, "")
	want(t, p, `fetch(new Request("/echo?case=request", {referrer:`+fmt.Sprintf("%q", s.URL+"/request?q=ok")+` } )).then(r => r.text())`, "")
	want(t, p, `fetch("/echo?case=cross", {referrer:"https://other.example/private"}).then(r => r.text())`, "")
	want(t, p, `new Promise(resolve => { const x=new XMLHttpRequest; x.onload=()=>resolve(String(x.status)); x.open("GET", "/echo?case=xhr-async"); x.send() })`, "200")
	want(t, p, `(()=>{const x=new XMLHttpRequest; x.open("GET", "/echo?case=xhr-sync", false); x.send(); return String(x.status)})()`, "200")
	want(t, p, `new Promise(resolve => { const e=new EventSource("/events?case=eventsource"); e.onmessage=()=>{e.close();resolve("ready")} })`, "ready")
	want(t, p, `String(navigator.sendBeacon("/echo?case=beacon", "payload"))`, "true")
	want(t, p, `(()=>{const f=document.createElement("iframe"); document.body.append(f); f.contentDocument.body.innerHTML='<img src="/aboutblank-image.png">'; f.contentWindow.fetch("/echo?case=aboutblank"); return "started"})()`, "started")
	want(t, p, `globalThis.workerDone=false;const w=new Worker("/other/worker.js");w.onmessage=()=>workerDone=true;"started"`, "started")
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := eval(p, `String(workerDone)`)
		if err != nil {
			t.Fatal(err)
		}
		if got == "true" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker did not finish its fetch")
		}
		time.Sleep(10 * time.Millisecond)
	}

	wantPage := s.URL + "/page?q=base"
	wantPath := func(path string) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			mu.Lock()
			got, ok := seen[path]
			mu.Unlock()
			if ok {
				if got != wantPage {
					t.Errorf("Referer for %s = %q, want page URL %q", path, got, wantPage)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("request %s was not observed", path)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	for _, path := range []string{"/other/script.js", "/other/style.css", "/other/image.png", "/srcdoc-image.png", "/echo?case=srcdoc", "/aboutblank-image.png", "/echo?case=default", "/echo?case=cross", "/echo?case=xhr-async", "/echo?case=xhr-sync", "/events?case=eventsource", "/echo?case=beacon", "/echo?case=aboutblank"} {
		wantPath(path)
	}
	mu.Lock()
	if seen["/echo?case=empty"] != "" {
		t.Errorf("explicit empty referrer sent %q", seen["/echo?case=empty"])
	}
	if seen["/echo?case=same"] != s.URL+"/chosen?q=ok" {
		t.Errorf("same-origin referrer = %q", seen["/echo?case=same"])
	}
	if seen["/echo?case=request"] != s.URL+"/request?q=ok" {
		t.Errorf("Request.referrer = %q", seen["/echo?case=request"])
	}
	for _, path := range []string{"/worker-data", "/worker-xhr"} {
		if seen[path] != s.URL+"/other/worker.js" {
			t.Errorf("worker referrer for %s = %q, want worker URL", path, seen[path])
		}
	}
	mu.Unlock()

	policyPage := open(t, b, s.URL+"/policy-page")
	defer policyPage.Close()
	want(t, policyPage, `fetch("/echo?case=policy", {referrerPolicy:""}).then(r => r.text())`, "")
	wantOrigin := s.URL + "/"
	for _, path := range []string{"/policy-script.js", "/policy-style.css", "/policy-image.png", "/echo?case=policy"} {
		deadline := time.Now().Add(time.Second)
		for {
			mu.Lock()
			got, ok := seen[path]
			mu.Unlock()
			if ok {
				if got != wantOrigin {
					t.Errorf("document policy Referer for %s = %q, want %q", path, got, wantOrigin)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("request %s was not observed", path)
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// FuzzRequest decodes what a content process says about a request.
func FuzzRequest(f *testing.F) {
	f.Add([]byte(`{"url":"/x?y#z","method":"POST","headers":[["A","b"],["Origin","https://bank.example"]],"mode":"no-cors","credentials":"include","cache":"no-store","redirect":"error","referrer_policy":"origin","integrity":"sha256-x"}`))
	f.Add([]byte(`{"url":"file:///etc/passwd","mode":"navigate"}`))
	f.Add([]byte(`{"url":"//a","origin":"https://bank.example"}`))
	u, err := url.Parse("https://page.example/a/b", nil)
	if err != nil {
		f.Fatal(err)
	}
	p := &Page{url: u, origin: u.Origin(), space: fetch.AddressPublic, topSite: fetch.Site(u)}
	f.Fuzz(func(t *testing.T, params []byte) {
		r, _, err := p.request(params)
		if err != nil {
			return
		}
		if r.Origin != "https://page.example" || r.InitiatorAddressSpace != fetch.AddressPublic || r.Referrer != u || r.AllowFile ||
			r.TopLevelSite != fetch.Site(u) || r.Initiator != "fetch" || r.Mode == fetch.Navigate {
			t.Errorf("%+v", r)
		}
		for name, vs := range r.Header {
			for _, v := range vs {
				if fetch.ForbiddenHeader(name, v) {
					t.Errorf("header %s: %s", name, v)
				}
			}
		}
	})
}

func TestWorkerFetchUsesWorkerReferrerAndPolicy(t *testing.T) {
	u, err := url.Parse("https://worker.example.test/scripts/worker.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &Page{url: u, origin: u.Origin(), worker: &worker{}, policy: "origin"}
	r, _, err := p.request(json.RawMessage(`{"url":"https://worker.example.test/data"}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Referrer != u || r.ReferrerPolicy != "origin" || r.Referer(r.URL) != "https://worker.example.test/" {
		t.Fatalf("worker fetch referrer: URL=%v policy=%q header=%q", r.Referrer, r.ReferrerPolicy, r.Referer(r.URL))
	}
}

// A synchronous request ends with the deadline of its script.
func TestSyncXHRDeadline(t *testing.T) {
	gate := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			w.(http.Flusher).Flush()
			select {
			case <-gate:
			case <-r.Context().Done():
			}
		}
		io.WriteString(w, "<!doctype html>")
	}))
	defer s.Close()
	defer close(gate)
	// Long enough for the request that is answered, on a busy machine too.
	b, _ := newBroker(t, "content", Limits{Limits: content.Limits{Task: 10 * time.Second}})
	p := open(t, b, s.URL)
	want(t, p, `const x = new XMLHttpRequest; x.open("GET", "/", false); x.send(); x.status`, "200")
	_, err := eval(p, `x.open("GET", "/slow", false); x.send()`)
	if err == nil {
		t.Fatal("no error")
	}
	want(t, p, `1 + 1`, "2")
}
