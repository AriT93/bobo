package broker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sites are two servers of different sites: 127.0.0.1 and localhost.
type sites struct {
	a, b  string
	files map[string]string // the same for both, by path. A and B are the origins
	heads map[string]http.Header
}

func newSites(t *testing.T, files map[string]string, heads map[string]http.Header) *sites {
	t.Helper()
	s := &sites{files: files, heads: heads}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, ok := s.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		for k, v := range s.heads[r.URL.Path] {
			for _, x := range v {
				w.Header().Add(k, strings.NewReplacer("{A}", s.a, "{B}", s.b).Replace(x))
			}
		}
		if to := w.Header().Get("Location"); to != "" {
			w.WriteHeader(302)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		text = strings.NewReplacer("{A}", s.a, "{B}", s.b, "{COOKIE}", r.Header.Get("Cookie")).Replace(text)
		fmt.Fprint(w, text)
	})
	x, y := httptest.NewServer(h), httptest.NewServer(h)
	t.Cleanup(x.Close)
	t.Cleanup(y.Close)
	s.a, s.b = x.URL, strings.Replace(y.URL, "127.0.0.1", "localhost", 1)
	return s
}

// becomes waits for a value.
func becomes(t *testing.T, p *Page, r *recorder, src, text string) {
	t.Helper()
	var got string
	var err error
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got, err = eval(p, src); err == nil && got == text {
			return
		}
	}
	t.Errorf("%.200s: %q, %v; want %q\n%s", src, got, err, text, r.text())
}

func processes(p *Page) int {
	p.frame.g.mu.Lock()
	defer p.frame.g.mu.Unlock()
	return len(p.frame.g.procs)
}

func TestFrames(t *testing.T) {
	s := newSites(t, map[string]string{
		"/": `<!DOCTYPE html><script>var log = []; onload = () => log.push("load")</script>
<iframe id=same name=n1 src="/in" onload="log.push('same')"></iframe>
<iframe id=other name=n2 src="{B}/in" onload="log.push('other')"></iframe>
<iframe id=doc srcdoc="<p id=x>srcdoc</p><script>parent.log.push('doc ' + origin + ' ' + document.URL)</script>"></iframe>
<iframe id=empty></iframe>`,
		"/in": `<!DOCTYPE html><title>in</title><p id=x>in</p><script>
onmessage = e => e.source.postMessage({got: e.data, from: e.origin, map: new Map([["k", [1, undefined]]])}, "*")
</script>`,
	}, nil)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	becomes(t, p, r, `log.includes("load")`, "true")
	want(t, p, `[...log].sort().join()`, "doc "+s.a+" about:srcdoc,load,other,same")
	want(t, p, `log.at(-1)`, "load")
	want(t, p, `length`, "4")
	want(t, p, `same.contentDocument.getElementById("x").textContent + same.contentWindow.parent.length + (frames[0] === same.contentWindow) + (window.n1 === frames[0])`, "in4truetrue")
	want(t, p, `same.contentDocument instanceof Document`, "false")
	want(t, p, `same.contentDocument instanceof frames[0].Document`, "true")
	want(t, p, `same.contentWindow.frameElement === same && same.contentWindow.parent === window && same.contentWindow.top === window`, "true")
	want(t, p, `empty.contentDocument.URL + empty.contentDocument.body.childNodes.length + empty.contentWindow.origin`, "about:blank0"+s.a)
	want(t, p, `doc.contentDocument.baseURI`, s.a+"/")
	want(t, p, `String(other.contentDocument)`, "null")
	want(t, p, `var names = []; for (const k of ["document", "origin", "name", "eval", "x"]) try { other.contentWindow[k]; names.push(k) } catch (e) { names.push(e.name + (e instanceof DOMException)) } names.join()`,
		strings.TrimSuffix(strings.Repeat("SecurityErrortrue,", 5), ","))
	want(t, p, `try { other.contentWindow.location.href } catch (e) { e.name }`, "SecurityError")
	want(t, p, `[other.contentWindow.closed, other.contentWindow.length, other.contentWindow.parent === window, other.contentWindow.top === window, other.contentWindow.self === other.contentWindow].join()`, "false,0,true,true,true")
	want(t, p, `Object.prototype.toString.call(other.contentWindow)`, "[object Object]")
	want(t, p, `addEventListener("message", e => log.push(JSON.stringify([e.data.got, e.data.from, e.origin, e.data.map.get("k").length, e.source === other.contentWindow]))); log = []; other.contentWindow.postMessage({a: [1n > 0, "é"]}, "*"); 1`, "1")
	becomes(t, p, r, `log.join()`, fmt.Sprintf(`[{"a":[true,"é"]},%q,%q,2,true]`, s.a, s.b))
	if n := processes(p); n != 2 {
		t.Error("processes:", n)
	}
	// Frames that go.
	want(t, p, `var gone = same, w = other.contentWindow, v = same.contentWindow; other.remove(); same.remove(); [w.closed, v.closed, length, String(w.parent), String(v.parent)].join()`, "true,true,2,null,null")
	want(t, p, `var same = window.gone; document.body.append(same); same.contentWindow !== v`, "true")
	becomes(t, p, r, `same.contentDocument?.title`, "in")
}

func TestFramesOverProcessLimit(t *testing.T) {
	const frames = 13
	var src strings.Builder
	src.WriteString(`<script>var log=[]; addEventListener("message", e => log.push(e.data)); addEventListener("load", () => log.push("window"))</script>`)
	for i := range frames {
		child := serve(t, nil, map[string]string{"/": fmt.Sprintf(`<script>parent.postMessage("child-%d", "*")</script>`, i)})
		fmt.Fprintf(&src, `<iframe src=%q onload="log.push('frame-%d')"></iframe>`, child.URL, i)
	}
	parent := serve(t, nil, map[string]string{"/": src.String()})
	b, r := newBroker(t, "content", Limits{Processes: 12})
	p := open(t, b, parent.URL)
	s := settle(t, p, time.Minute)
	if !s.Loaded || !s.Settled {
		t.Fatalf("parent did not load and settle: %+v\n%s", s, r.text())
	}
	want(t, p, `log.filter(x => x === "window").length`, "1")
	for i := range frames {
		want(t, p, fmt.Sprintf(`log.filter(x => x === %q).length`, fmt.Sprintf("frame-%d", i)), "1")
	}
	want(t, p, `for (const f of document.querySelectorAll("iframe")) f.contentWindow.postMessage("ping", "*"); "ok"`, "ok")
	p.frame.g.mu.Lock()
	var empty []int
	for i, f := range p.frame.children {
		if f.doc == nil {
			empty = append(empty, i)
		}
	}
	p.frame.g.mu.Unlock()
	if len(empty) != frames-11 {
		t.Fatalf("empty frames: %v, want %d", empty, frames-11)
	}
	for _, i := range empty {
		want(t, p, fmt.Sprintf(`(()=>{const f=document.querySelectorAll("iframe")[%d]; try { f.contentWindow.document; return "readable" } catch(e) { return String(f.contentDocument === null) + "," + e.name }})()`, i), "true,SecurityError")
	}
	if !strings.Contains(r.text(), "too many processes") {
		t.Fatalf("missing process-limit console message:\n%s", r.text())
	}
}

func TestFrameNavigation(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":    `<!DOCTYPE html><script>var log = []; onmessage = e => log.push(e.data)</script><iframe id=f name=n1 src="/one" onload="log.push('load')"></iframe>`,
		"/one": `<title>one</title><script>parent.postMessage("one " + origin, "*")</script><a id=a href="{B}/two">two</a>`,
		"/two": `<title>two</title><script>parent.postMessage("two " + origin, "*")
onmessage = e => { try { eval(e.data) } catch (x) { parent.postMessage(x.name, "*") } }</script>`,
	}, nil)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	becomes(t, p, r, `log.join()`, "one "+s.a+",load")
	want(t, p, `var w = f.contentWindow, d = f.contentDocument; log = []; f.contentDocument.getElementById("a").click(); 1`, "1")
	becomes(t, p, r, `log.join()`, "two "+s.b+",load")
	want(t, p, `[w === f.contentWindow, String(f.contentDocument), d.title, String(d.defaultView)].join()`, "true,null,one,null")
	want(t, p, `log = []; w.location = "/one"; 1`, "1")
	becomes(t, p, r, `log.join()`, "one "+s.a+",load")
	want(t, p, `f.contentDocument.title + (w === f.contentWindow)`, "onetrue")
	// A frame may not take its parent away without the user.
	want(t, p, `log = []; f.src = "{B}/two".replace("{B}", "`+s.b+`"); 1`, "1")
	becomes(t, p, r, `log.at(-1)`, "load")
	want(t, p, `w.postMessage("top.location = 'about:blank'; parent.postMessage('tried', '*')", "*"); 1`, "1")
	becomes(t, p, r, `log.at(-1)`, "tried")
	want(t, p, `log = []; f.srcdoc = "<script>parent.log.push('sd')</"+"script>"; 1`, "1")
	becomes(t, p, r, `log.join()`, "sd,load")
	want(t, p, `log = []; f.removeAttribute("srcdoc"); f.src = "javascript:'<p id=j>'+(1+1)"; 1`, "1")
	becomes(t, p, r, `f.contentDocument.getElementById("j")?.textContent`, "2")
	want(t, p, `log = []; f.src = URL.createObjectURL(new Blob(["<p>blob<script>parent.log.push(origin)</"+"script>"], {type: "text/html"})); 1`, "1")
	becomes(t, p, r, `log.join()`, s.a+",load")
}

func TestFrameSandbox(t *testing.T) {
	s := newSites(t, map[string]string{
		"/": `<!DOCTYPE html><script>var log = []; onmessage = e => log.push(e.data + "|" + e.origin + "|" + (e.source === window[e.data[0]]))</script>
<iframe sandbox="allow-scripts" src="/in?0"></iframe><iframe sandbox="allow-scripts allow-same-origin" src="/in?1"></iframe>
<iframe id=mute sandbox="allow-same-origin" src="/in?2"></iframe><iframe src="/csp?3"></iframe>`,
		"/in": `<script>
let r = location.search[1] + " " + origin
try { document.cookie = "x=1"; r += " cookie" } catch (e) { r += " " + e.name }
try { document.cookie; r += " read" } catch (e) { r += " " + e.name }
try { localStorage.x = 1; r += " storage" } catch (e) { r += " " + e.name }
try { r += " " + parent.document.URL.length } catch (e) { r += " " + e.name }
r += " " + window.open("/in")
parent.postMessage(r, "*")
</script>`,
	}, map[string]http.Header{"/csp": {"Content-Security-Policy": {"sandbox allow-scripts"}}})
	s.files["/csp"] = s.files["/in"]
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	becomes(t, p, r, `log.length`, "3")
	want(t, p, `log.sort().join("\n")`, strings.Join([]string{
		"0 null SecurityError SecurityError SecurityError SecurityError null|null|true",
		fmt.Sprintf("1 %s cookie read storage %d null|%s|true", s.a, len(s.a)+1, s.a),
		"3 null SecurityError SecurityError SecurityError SecurityError null|null|true",
	}, "\n"))
	want(t, p, `mute.contentDocument.scripts.length`, "1")
	if n := processes(p); n != 3 {
		t.Error("processes:", n)
	}
}

func TestFramePorts(t *testing.T) {
	s := newSites(t, map[string]string{
		"/": `<!DOCTYPE html><script>var log = []</script><iframe id=f src="{B}/in"></iframe><iframe id=g sandbox="allow-scripts" src="/in"></iframe>`,
		"/in": `<script>onmessage = e => { const p = e.ports[0]; p.onmessage = m => {
	if (m.ports[0]) m.ports[0].postMessage("via " + m.data); else p.postMessage("echo " + m.data + new Uint8Array(m.data.buffer ?? 0).length) }; p.postMessage("hi " + e.data) }</script>`,
	}, nil)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	settle(t, p, time.Minute)
	want(t, p, `var c = new MessageChannel; c.port1.onmessage = e => log.push(e.data); c.port1.postMessage("early"); f.contentWindow.postMessage("x", "*", [c.port2]); 1`, "1")
	becomes(t, p, r, `log.join()`, "hi x,echo early0")
	// A port of one process goes to a third through this one.
	want(t, p, `log = []; var d = new MessageChannel; d.port1.onmessage = e => log.push(e.data); c.port1.postMessage("deep", [d.port2]); 1`, "1")
	becomes(t, p, r, `log.join()`, "via deep")
	want(t, p, `log = []; g.contentWindow.postMessage("y", "*", [c.port1]); 1`, "1")
	want(t, p, `try { f.contentWindow.postMessage(1, "*", [c.port1]) } catch (e) { e.name }`, "DataCloneError")
	want(t, p, `try { f.contentWindow.postMessage(() => 1, "*") } catch (e) { e.name }`, "DataCloneError")
}

// evalUser is eval after something that the user did.
func evalUser(p *Page, src string) (string, error) {
	p.Act()
	return eval(p, src)
}

// TestPopup follows a popup of another origin, as bobo does, with the messages
// between it and its opener.
func TestPopup(t *testing.T) {
	s := newSites(t, map[string]string{
		"/":    `<!DOCTYPE html><script>var log = []; onmessage = e => log.push(e.data + " " + e.origin + " " + (e.source === w))</script><a id=a target=_blank href="{B}/in">x</a>`,
		"/in":  `<script>window.opener?.postMessage("hello", "*"); onmessage = e => { e.source.postMessage("got " + e.data, e.origin); close() }</script>`,
		"/cut": `<script>window.opener?.postMessage("hello", "*")</script>`,
	}, map[string]http.Header{"/cut": {"Cross-Origin-Opener-Policy": {"same-origin"}}})
	b, r := newBroker(t, "content", Limits{})
	popups, closing := make(chan *Popup, 10), make(chan *Page, 10)
	b.config.OnPopup = func(_ *Page, o *Popup) { popups <- o }
	b.config.OnClosing = func(p *Page) { closing <- p }
	p := open(t, b, s.a+"/")
	settle(t, p, time.Minute)
	want(t, p, `String(window.open("`+s.b+`/in"))`, "null") // nobody did anything
	next := func() *Popup {
		t.Helper()
		select {
		case o := <-popups:
			return o
		case <-time.After(5 * time.Second):
			t.Fatal("no popup\n" + r.text())
			return nil
		}
	}
	act := func(src, text string) {
		t.Helper()
		if v, err := evalUser(p, src); err != nil || v != text {
			t.Errorf("%s: %q, %v", src, v, err)
		}
	}
	act(`var w = window.open("`+s.b+`/in", "name"); String(w.closed) + w.opener.length + window.open("`+s.b+`/in")`, "false0null") // one for each action
	q, err := b.Adopt(t.Context(), next())
	if err != nil {
		t.Fatal(err)
	}
	if q.process == p.process || q.frame.g != p.frame.g {
		t.Error("the popup is in the wrong process or group")
	}
	becomes(t, p, r, `log.join()`, "hello "+s.b+" true")
	want(t, p, `try { w.document } catch (e) { e.name }`, "SecurityError")
	want(t, p, `log = []; w.postMessage("x", "*"); 1`, "1")
	becomes(t, p, r, `log.join()`, "got x "+s.b+" true")
	select {
	case o := <-closing:
		if o != q {
			t.Error("another page closes")
		}
		o.Close()
	case <-time.After(5 * time.Second):
		t.Error("it does not close")
	}
	becomes(t, p, r, `w.closed`, "true")

	// No opener: a link, a feature, or a policy of the popup.
	for _, src := range []string{`a.click(); "null"`, `String(window.open("` + s.b + `/in", "", "noopener"))`} {
		act(src, "null")
		if q, err = b.Adopt(t.Context(), next()); err != nil {
			t.Fatal(err)
		}
		if q.frame.g == p.frame.g {
			t.Error("one group:", src)
		}
		becomes(t, q, r, `String(window.opener)`, "null")
		q.Close()
	}
	act(`log = []; w = window.open("`+s.a+`/cut"); 1`, "1")
	if q, err = b.Adopt(t.Context(), next()); err != nil {
		t.Fatal(err)
	}
	if q.frame.g == p.frame.g {
		t.Error("the policy did not cut the popup off")
	}
	want(t, q, `String(window.opener)`, "null")
	becomes(t, p, r, `w.closed`, "true")
	want(t, p, `log.length`, "0")
}

func TestRemoveFrameSource(t *testing.T) {
	s := newSites(t, map[string]string{"/": `<iframe id="child" src="/in"></iframe>`, "/in": "<p>before</p>"}, nil)
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	settle(t, p, 30*time.Second)
	want(t, p, `child.contentDocument.body.textContent`, "before")
	want(t, p, `child.removeAttribute("src"); child.contentDocument.body.textContent`, "before")
	becomes(t, p, r, `child.contentDocument.URL`, "about:blank")
}

func TestFrameSVGDocument(t *testing.T) {
	s := newSites(t, map[string]string{"/": `<iframe id="child" src="/in"></iframe>`, "/in": "<p>before</p>"}, nil)
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	settle(t, p, 30*time.Second)
	want(t, p, `child.contentDocument !== null && child.getSVGDocument() === null`, "true")
}

func TestDiscardNestedFrame(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, "about:blank")
	settle(t, p, 30*time.Second)
	want(t, p, `var child = document.createElement("iframe");
 document.body.append(child);
 var nested = child.contentDocument.createElement("iframe");
 child.contentDocument.body.append(nested);
 var saved = nested.contentWindow;
 child.remove();
 nested.contentWindow === null && saved.parent === null`, "true")
}
