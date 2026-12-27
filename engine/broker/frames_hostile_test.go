package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
)

// asks sends what a hostile process could, at the place where its requests
// arrive.
func asks(p *Page, method string, params any, body string) (any, error) {
	data, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	v, _, err := p.process.handle(p.ctx, ipc.Of(method, p.number), data, strings.NewReader(body))
	return v, err
}

// inFrame waits for the document of a frame.
func inFrame(t *testing.T, p *Page, i int, path string) *Page {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		g := p.frame.g
		g.mu.Lock()
		var d *Page
		if i < len(p.frame.children) {
			d = p.frame.children[i].doc
		}
		g.mu.Unlock()
		if d != nil && strings.HasSuffix(d.url.Href(), path) {
			return d
		}
	}
	t.Fatalf("no document in frame %d", i)
	return nil
}

// TestHostileFrame is a frame of another origin whose process an attacker has.
func TestHostileFrame(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":   `<!DOCTYPE html><script>var log = []; onmessage = e => log.push(e.origin + " " + (e.source === frames[1]))</script><iframe src="/in"></iframe><iframe src="{B}/in"></iframe>`,
		"/in": `<p>in`,
	}, nil)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	settle(t, p, time.Minute)
	mine, evil := inFrame(t, p, 0, "/in"), inFrame(t, p, 1, "/in")
	if mine.process != p.process || evil.process == p.process {
		t.Fatal("wrong processes")
	}
	denied := func(what string, err error) {
		t.Logf("%s: %v", what, err)
		t.Helper()
		if err == nil {
			t.Error(what, "was allowed")
		}
	}
	blank := ipc.Navigation{URL: "about:blank", Method: "GET"}
	_, err := asks(evil, ipc.FrameNavigate, ipc.FrameNavigation{Frame: p.frame.id, Navigation: blank}, "")
	denied("navigation of the top", err)
	_, err = asks(evil, ipc.FrameNavigate, ipc.FrameNavigation{Frame: mine.frame.id, Navigation: blank}, "")
	denied("navigation of a sibling", err)
	_, err = asks(evil, ipc.FrameNavigate, ipc.FrameNavigation{Frame: evil.frame.id, Text: "srcdoc", Navigation: ipc.Navigation{URL: "about:srcdoc", Method: "GET"}}, "x")
	denied("srcdoc of its own frame", err)
	_, err = asks(evil, ipc.FrameRemove, ipc.FrameID{Frame: mine.frame.id}, "")
	denied("removal of a sibling", err)
	none, name := uint16(0), "x"
	_, err = asks(evil, ipc.FrameSet, ipc.FrameParams{Frame: evil.frame.id, Sandbox: &none}, "")
	denied("a change of its own sandbox", err)
	_, err = asks(evil, ipc.FrameSet, ipc.FrameParams{Frame: p.frame.id, Name: &name}, "")
	denied("a name for the top", err)
	_, err = asks(evil, ipc.FrameClose, ipc.FrameID{Frame: p.frame.id}, "")
	denied("closing the top", err)
	_, err = asks(evil, ipc.FrameOpen, ipc.FrameOpenParams{URL: s.b + "/in"}, "")
	denied("a popup without the user", err)
	p.Act() // an action in the main document is none in a frame of another origin
	_, err = asks(evil, ipc.FrameOpen, ipc.FrameOpenParams{URL: s.b + "/in"}, "")
	denied("a popup with an action elsewhere", err)
	_, err = asks(evil, ipc.FrameNavigate, ipc.FrameNavigation{Frame: 1, Navigation: blank}, "")
	denied("navigation of the top with an action elsewhere", err)
	_, err = asks(evil, ipc.FrameMessage, ipc.MessageParams{Frame: 1, Target: "*", Ports: []uint32{3}}, "[1,[]]")
	denied("a port of the broker's numbers", err)
	_, err = asks(evil, ipc.PortMessage, ipc.PortParams{Port: 99}, "[1,[]]")
	denied("a port that it does not have", err)
	if _, _, err = evil.process.handle(evil.ctx, ipc.Of(ipc.Cookie, 77), nil, strings.NewReader("")); err == nil {
		t.Error("a document of no process was there")
	}
	if _, err := asks(evil, ipc.FrameNavigate, ipc.FrameNavigation{Frame: 1 << 40, Navigation: blank}, ""); err != nil {
		t.Error("a frame that is gone:", err)
	}

	// Whatever it says, the origin and the source of its messages are its own.
	if _, err := asks(evil, ipc.FrameMessage, map[string]any{"frame": 1, "target": "*", "origin": s.a, "source": 1}, "[1,[]]"); err == nil {
		becomes(t, p, r, `log.join()`, s.b+" true")
	}
	want(t, p, `log = []; 1`, "1")
	asks(evil, ipc.FrameMessage, ipc.MessageParams{Frame: 1, Target: s.b}, "[1,[]]") // for another origin
	asks(evil, ipc.FrameMessage, ipc.MessageParams{Frame: 1, Target: "*"}, "}{")     // not what pack writes
	asks(evil, ipc.FrameMessage, ipc.MessageParams{Frame: 1, Target: s.a}, "[1,[]]")
	becomes(t, p, r, `log.at(-1)`, s.b+" true")
	want(t, p, `log.length`, "1")

	// It ends, and the page stays.
	evil.process.fail(ipc.CodeProtocol, "test")
	becomes(t, p, r, `frames[1].length + 1`, "1")
	want(t, p, `frames[0].document.body.textContent`, "in")
	select {
	case <-p.Done():
		t.Error("the page went too")
	default:
	}
}

func TestFrameHeaders(t *testing.T) {
	heads := map[string]http.Header{
		"/deny":     {"X-Frame-Options": {"DENY"}},
		"/same":     {"X-Frame-Options": {"SAMEORIGIN"}},
		"/none":     {"Content-Security-Policy": {"frame-ancestors 'none'"}},
		"/self":     {"Content-Security-Policy": {"frame-ancestors 'self'"}, "X-Frame-Options": {"DENY"}},
		"/only":     {"Content-Security-Policy": {"frame-ancestors {A}"}},
		"/redirect": {"Location": {"{B}/plain"}},
		"/csp":      {"Content-Security-Policy": {"frame-src {A}"}},
	}
	files := map[string]string{"/": "<!DOCTYPE html>", "/csp": "<!DOCTYPE html>"}
	for _, name := range []string{"deny", "same", "none", "self", "only", "redirect", "plain"} {
		files["/"+name] = `<script>parent.postMessage("in", "*")</script>`
	}
	s := newSites(t, files, heads)
	b, r := newBroker(t, "content", Limits{})
	for _, c := range []struct {
		page, frame string
		loads       bool
	}{
		{"/", "{A}/plain", true}, {"/", "{B}/plain", true}, {"/", "{A}/redirect", true},
		{"/", "{A}/deny", false}, {"/", "{B}/deny", false},
		{"/", "{A}/same", true}, {"/", "{B}/same", false},
		{"/", "{A}/none", false},
		{"/", "{A}/self", true}, {"/", "{B}/self", false},
		{"/", "{A}/only", true}, {"/", "{B}/only", true},
		{"/csp", "{A}/plain", true}, {"/csp", "{B}/plain", false}, {"/csp", "{A}/redirect", false},
	} {
		p := open(t, b, s.a+c.page)
		settle(t, p, time.Minute)
		address := strings.NewReplacer("{A}", s.a, "{B}", s.b).Replace(c.frame)
		want(t, p, fmt.Sprintf(`var log = [], f = document.createElement("iframe"); onmessage = e => log.push(e.data); f.onload = () => log.push("load"); f.src = %q; document.documentElement.append(f); 1`, address), "1")
		becomes(t, p, r, `log.includes("load")`, "true")
		if got, _ := eval(p, `log.includes("in")`); got != fmt.Sprint(c.loads) {
			t.Errorf("%s in %s: %s", c.frame, c.page, got)
		}
		p.Close()
	}
}

func TestFrameBombs(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":     `<!DOCTYPE html><iframe src="/"></iframe><iframe src="/?x"></iframe>`,
		"/many": `<!DOCTYPE html><script>for (let i = 0; i < 300; i++) document.documentElement.append(document.createElement("iframe"))</script>`,
		"/deep": `<!DOCTYPE html><script>let w = window; var n = 0; for (; n < 50; n++) { const f = w.document.createElement("iframe"); w.document.documentElement.append(f); if (!f.contentWindow) break; w = f.contentWindow }</script>`,
		"/own":  `<!DOCTYPE html><script>for (let i = 0; i < 30; i++) { const f = document.createElement("iframe"); f.sandbox = "allow-scripts"; f.srcdoc = "<p>x"; document.documentElement.append(f) }</script>`,
		"/hang": `<!DOCTYPE html><iframe src="{B}/loop"></iframe>`,
		"/loop": `<script>for (;;);</script>`,
	}, nil)
	b, r := newBroker(t, "content", Limits{Pages: 10, Frames: 20, Depth: 4, Processes: 4})
	p := open(t, b, s.a+"/")
	settle(t, p, time.Minute)
	g := p.frame.g
	g.mu.Lock()
	if len(g.frames) > 20 {
		t.Error("frames:", len(g.frames))
	}
	g.mu.Unlock()
	p.Close()
	p = open(t, b, s.a+"/many")
	settle(t, p, time.Minute)
	want(t, p, `length`, "19")
	want(t, p, `document.querySelector("iframe").remove(); document.documentElement.append(document.createElement("iframe")); length`, "19")
	p.Close()
	p = open(t, b, s.a+"/deep")
	settle(t, p, time.Minute)
	want(t, p, `n`, "4")
	p.Close()
	p = open(t, b, s.a+"/own")
	settle(t, p, time.Minute)
	if n := processes(p); n > 4 {
		t.Error("processes:", n)
	}
	p.Close()
	// A frame that never ends does not stop the page.
	p = open(t, b, s.a+"/hang")
	becomes(t, p, r, `1 + 1`, "2")
	inFrame(t, p, 0, "/loop")
	want(t, p, `document.readyState != "" && frames.length`, "1")
}

// TestFrameLocal checks that every document around a frame counts for local
// access, not only the one that asks.
func TestFrameLocal(t *testing.T) {
	c := fetch.New(fetch.Config{Private: true})
	local, _ := url.Parse("http://127.0.0.1:1/", nil)
	req := func(by ...fetch.Embedder) fetch.Request {
		return fetch.Request{Method: "GET", URL: local, Mode: "navigate", Destination: "iframe", Redirect: "follow", Credentials: "include",
			Origin: "http://127.0.0.1:1", InitiatorAddressSpace: fetch.AddressLoopback, Embedders: by}
	}
	public := fetch.Embedder{Origin: "https://public.example", Space: fetch.AddressPublic}
	inside := fetch.Embedder{Origin: "http://127.0.0.1:1", Space: fetch.AddressLoopback}
	var refused *fetch.LocalError
	if _, err := c.Do(t.Context(), req(inside, public)); !errors.As(err, &refused) {
		t.Error("through a frame:", err)
	}
	if _, err := c.Do(t.Context(), req(inside)); errors.As(err, &refused) || err == nil {
		t.Error("from the same machine:", err)
	}
}

// TestFramePartition checks that storage and cookies under another site are not
// those of the site itself.
func TestFramePartition(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":    `<!DOCTYPE html><script>var log = []; onmessage = e => log.push(e.data)</script><iframe src="{B}/in"></iframe>`,
		"/top": `<!DOCTYPE html><script>localStorage.secret = "top"; document.cookie = "strict=1; SameSite=Strict"; document.cookie = "lax=1"</script>`,
		"/in":  `<script>const had = String(localStorage.secret); localStorage.secret = "framed"; parent.postMessage(had + "|" + document.cookie + "|{COOKIE}", "*")</script>`,
	}, nil)
	b, r := newBroker(t, "content", Limits{})
	q := open(t, b, s.b+"/top")
	settle(t, q, time.Minute)
	want(t, q, `localStorage.secret + document.cookie`, "topstrict=1; lax=1")
	p := open(t, b, s.a+"/")
	becomes(t, p, r, `log.join()`, "undefined||")
	want(t, q, `localStorage.secret`, "top")
	const names = `var names; indexedDB.databases().then(l => names = l.map(d => d.name).join()); 1`
	const create = `indexedDB.open("%s").onsuccess = e => { e.target.result.close(); done = 1 }; var done; 1`
	in := inFrame(t, p, 0, "/in")
	want(t, q, fmt.Sprintf(create, "top"), "1")
	becomes(t, q, r, `done`, "1")
	want(t, in, fmt.Sprintf(create, "framed"), "1")
	becomes(t, in, r, `done`, "1")
	want(t, in, names, "1")
	becomes(t, in, r, `names`, "framed")
	want(t, q, names, "1")
	becomes(t, q, r, `names`, "top")
}

// TestFrameFlood sends more than a page takes, with channels that nobody gets.
func TestFrameFlood(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":   `<!DOCTYPE html><script>var n = 0; onmessage = () => n++</script><iframe src="{B}/in"></iframe>`,
		"/in": `<p>in`,
	}, nil)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	settle(t, p, time.Minute)
	evil := inFrame(t, p, 0, "/in")
	for i := range 20000 {
		target := "*"
		if i%2 == 0 {
			target = s.b // does not fit
		}
		if _, err := asks(evil, ipc.FrameMessage, ipc.MessageParams{Frame: 1, Target: target, Ports: []uint32{uint32(2*i + 2)}}, `[1,[]]`); err != nil {
			t.Fatal(err)
		}
	}
	becomes(t, p, r, `n > 0`, "true")
	settle(t, p, time.Minute)
	g := p.frame.g
	g.mu.Lock()
	if len(g.ports) > 2*maxPorts {
		t.Error("channels:", len(g.ports))
	}
	g.mu.Unlock()
	want(t, p, `1 + 1`, "2")
	evil.process.fail(ipc.CodeProtocol, "test")
	<-evil.process.ended
	g.mu.Lock()
	if len(g.ports) != 0 {
		t.Error("channels of a process that is gone:", len(g.ports))
	}
	g.mu.Unlock()
}

// TestFrameMemory checks that the frames share the memory of the page, and that
// the page outlives a frame that takes too much.
func TestFrameMemory(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":    `<!DOCTYPE html><script>var loads = 0</script><iframe src="{B}/big" onload="loads++"></iframe><iframe sandbox="allow-scripts" src="/big" onload="loads++"></iframe>`,
		"/big": `<script>var all = []; for (let i = 0; i < 90; i++) all.push(new Uint8Array(1 << 20).fill(1))</script>`,
	}, nil)
	b, r := newBroker(t, "content", Limits{Memory: 160 << 20})
	p := open(t, b, s.a+"/")
	// Each alone would fit. The one that ends gives a second load event, or its
	// first.
	settle(t, p, time.Minute)
	for end := time.Now().Add(20 * time.Second); processes(p) > 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("both frames stay ", r.text())
		}
	}
	becomes(t, p, r, `loads >= 2`, "true")
	becomes(t, p, r, `frames.length`, "2")
	if err := p.Err(); err != nil {
		t.Error(err)
	}
}

// TestFrameLocalPublic frames this computer from a page elsewhere, for which a
// proxy stands.
func TestFrameLocalPublic(t *testing.T) {
	var hits atomic.Int32
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<script>parent.postMessage("inside", "*")</script>`)
	}))
	defer inside.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, inside.URL, http.StatusFound)
		case "/nested":
			fmt.Fprintf(w, `<iframe src=%q></iframe><iframe src="/redirect"></iframe>`, inside.URL)
		default:
			fmt.Fprintf(w, `<!DOCTYPE html><script>var log = []; onmessage = e => log.push(e.data)</script>
<iframe src=%q></iframe><iframe src="/redirect"></iframe><iframe src="http://other.example/nested"></iframe>
<iframe sandbox="allow-scripts" srcdoc='<script>location = %q</script>'></iframe>`, inside.URL, inside.URL)
		}
	}))
	defer proxy.Close()
	b, r := newBroker(t, "content", Limits{})
	b.config.Client = fetch.New(fetch.Config{Private: true, Proxy: func(r *http.Request) (*neturl.URL, error) {
		if strings.HasSuffix(r.URL.Hostname(), ".example") {
			return neturl.Parse(proxy.URL)
		}
		return nil, nil
	}})
	asked := make(chan string, 100)
	b.config.OnLocal = func(_ *Page, origin string) { asked <- origin }
	p := open(t, b, "http://public.example/")
	settle(t, p, time.Minute)
	if n := hits.Load(); n != 0 {
		t.Errorf("%d requests reached this computer", n)
	}
	want(t, p, `log.length`, "0")
	if len(asked) == 0 {
		t.Error("nobody was asked: ", r.text())
	}
	// With a grant it loads.
	b.config.Client.Grant("http://public.example")
	want(t, p, `frames[0].location = "`+inside.URL+`"; 1`, "1")
	becomes(t, p, r, `log.join()`, "inside")
}
