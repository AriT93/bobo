package broker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/engine/idb"
	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/sandbox"
)

func send(kind byte, id uint32, payload string) {
	b := binary.BigEndian.AppendUint32([]byte{kind}, id)
	b = binary.BigEndian.AppendUint32(b, uint32(len(payload)))
	os.Stdout.Write(append(b, payload...))
}

// awaitDocument reads messages until the broker opens a document.
func awaitDocument() {
	var h [9]byte
	for {
		if _, err := io.ReadFull(os.Stdin, h[:]); err != nil {
			return
		}
		b := make([]byte, binary.BigEndian.Uint32(h[5:]))
		if _, err := io.ReadFull(os.Stdin, b); err != nil {
			return
		}
		if h[0] == 2 && bytes.Contains(b, []byte(`"method":"`+ipc.Load+`"`)) {
			return
		}
	}
}

// hostile is a content process that an attacker controls completely.
func hostile(mode string) {
	hello := `{"protocol":2,"version":"test","role":"x","detail":{"active":true,"sandbox":"\u001b[31mred"}}`
	forever := func() { time.Sleep(time.Hour) }
	switch mode {
	case "h-garbage":
		os.Stdout.Write([]byte(strings.Repeat("garbage", 1000)))
		forever()
	case "h-mute":
		time.Sleep(time.Hour)
	case "h-exit":
		fmt.Fprintln(os.Stderr, "\x1b]0;title\x07 last words")
		os.Exit(3)
	case "h-version":
		hello = `{"protocol":2,"version":"old","role":"x"}`
	case "h-nosandbox":
		hello = `{"protocol":2,"version":"test","role":"x","detail":{"active":false,"sandbox":"none"}}`
	}
	if mode == "h-stubborn" {
		// A process that was taken over after it had entered its sandbox.
		if _, err := sandbox.Enter(0, false); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	send(1, 0, hello)
	// Before its document is there, all that it says of one breaks the protocol.
	awaitDocument()
	if mode != "h-keepalive" {
		go io.Copy(io.Discard, os.Stdin)
	}
	switch mode {
	case "h-worker-number":
		send(2, 2, `{"method":"fetch@999","params":{"url":"https://example.test/"}}`)
	case "h-worker-origin":
		send(2, 2, `{"method":"worker.new","params":{"origin":"https://example.test"}}`)
	case "h-app-link":
		send(4, 0, `{"method":"navigate","params":{"url":"javascript:alert(1)","method":"GET"}}`)
		send(4, 0, `{"method":"navigate","params":{"url":"file:///tmp/local","method":"GET"}}`)
		send(4, 0, `{"method":"navigate","params":{"url":"mailto:test@example.test","method":"GET"}}`)
	case "h-login":
		send(2, 2, `{"method":"login.import","params":{},"body":true}`)
		send(6, 2, `{"Cookies":[]}`)
		send(7, 2, "")
	case "h-idb-origin":
		send(2, 2, `{"method":"idb","params":{"origin":"https://bank.example"}}`)
	case "h-idb-foreign":
		send(2, 2, `{"method":"idb","body":true,"params":{}}`)
		send(6, 2, `{"Op":"commit","Connection":1,"Transaction":2,"Origin":"https://bank.example"}`)
		send(7, 2, "")
	case "h-files-claim":
		send(4, 0, `{"method":"files.set","params":{"Files":[{"Name":"a.txt"}]}}`)
	case "h-files-ask":
		send(2, 2, `{"method":"files.open","params":{"path":"a.txt"}}`)
	case "h-form-inline":
		send(2, 2, `{"method":"navigate.post","params":{"url":"/t","method":"POST","content_type":"text/plain","body":"eA=="}}`)
	case "h-form-two":
		// Neither body ends, so both are read at one time.
		for i := range uint32(2) {
			send(2, 2+2*i, `{"method":"navigate.post","body":true,"params":{"url":"/t","method":"POST","content_type":"text/plain"}}`)
		}
	case "h-form-toolarge":
		send(4, 0, `{"method":"navigate","params":{"url":"/t","method":"POST","content_type":"text/plain","body":"eA==","too_large":true}}`)
	case "h-form-get":
		send(2, 2, `{"method":"navigate.post","params":{"url":"/t","method":"GET"}}`)
	case "h-storage-origin":
		send(2, 2, `{"method":"storage.read","params":{"origin":"https://bank.example"}}`)
	case "h-storage-tab":
		send(2, 2, `{"method":"storage.read","params":{"Session":true,"tab":2}}`)
	case "h-storage-write":
		send(2, 2, `{"method":"storage.write","body":true,"params":{}}`)
		send(6, 2, `{"Key":"eA==","Value":"eQ==","origin":"https://bank.example"}`)
		send(7, 2, "")
	case "h-flood":
		for range 1000 {
			send(4, 0, `{"method":"console","params":{"level":"log","text":"x"}}`)
		}
		// Cancels of a request that has ended are the cheapest message, so this
		// is a flood on slow machines too.
		send(2, 2, `{"method":"fetch","params":{"url":"file:///"}}`)
		cancels := bytes.Repeat([]byte{5, 0, 0, 0, 2, 0, 0, 0, 0}, 10000)
		for {
			os.Stdout.Write(cancels)
		}
	case "h-stderr":
		for {
			fmt.Fprintln(os.Stderr, strings.Repeat("x", 1000))
		}
	case "h-huge":
		os.Stdout.Write([]byte{4, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff})
	case "h-event":
		send(4, 0, `{"method":"page.gone","params":{}}`)
	case "h-method":
		send(2, 2, `{"method":"page.open","params":{"url":"http://localhost"}}`)
	case "h-origin":
		send(2, 2, `{"method":"fetch","params":{"url":"/","origin":"https://bank.example"}}`)
	case "h-space":
		send(2, 2, `{"method":"fetch","params":{"url":"/","address_space":3}}`)
	case "h-forge-nav":
		send(4, 0, `{"method":"navigate","params":{"url":"http://localhost","method":"GET","origin":"http://localhost","address_space":3}}`)
	case "h-post":
		send(4, 0, `{"method":"navigate","params":{"url":"/target","method":"POST","body":"eD0x","content_type":"application/x-www-form-urlencoded"}}`)
	case "h-navigate":
		send(2, 2, `{"method":"fetch","params":{"url":"/","mode":"navigate"}}`)
	case "h-many":
		for i := range uint32(1000) {
			send(2, 2+2*i, `{"method":"fetch","body":true,"params":{"url":"/","method":"POST"}}`)
		}
	case "h-keepalive":
		keepaliveFlood()
	case "h-socket-origin":
		send(2, 2, `{"method":"ws.open","params":{"id":1,"url":"ws://localhost/","origin":"https://bank.example"}}`)
	case "h-socket-size":
		send(2, 2, `{"method":"ws.open","params":{"id":1,"url":"ws://localhost/`+strings.Repeat("a", maxSocketURL)+`"}}`)
	case "h-socket-kind":
		send(2, 2, `{"method":"ws.send","params":{"id":1,"kind":9}}`)
	case "h-socket-code":
		send(2, 2, `{"method":"ws.send","params":{"id":1,"kind":3,"code":1006}}`)
	case "h-navigation":
		send(4, 0, `{"method":"navigate","params":{"url":"http://localhost/","method":"POST","content_type":"a
b"}}`)
	case "h-lie":
		// All that the protocol lets it say.
		send(2, 2, `{"method":"fetch","params":{"url":"/target","mode":"no-cors","credentials":"include","headers":[`+
			`["Origin","https://bank.example"],["Cookie","a=b"],["Referer","https://bank.example/"],["Host","bank.example"],["Sec-Fetch-Site","none"]]}}`)
	}
	forever()
}

func TestHostile(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer s.Close()
	for mode, wanted := range map[string]string{
		"h-worker-number": ipc.CodeProtocol, "h-worker-origin": ipc.CodeProtocol,
		"h-login": ipc.CodeProtocol, "h-garbage": ipc.CodeProtocol, "h-exit": ipc.CodeStart, "h-mute": ipc.CodeStart, "h-version": ipc.CodeStart,
		"h-nosandbox": ipc.CodeSandbox,
		"h-flood":     ipc.CodeFlood, "h-stderr": ipc.CodeFlood, "h-huge": ipc.CodeProtocol, "h-event": ipc.CodeProtocol,
		"h-method": ipc.CodeProtocol, "h-origin": ipc.CodeProtocol, "h-space": ipc.CodeProtocol,
		"h-forge-nav": ipc.CodeProtocol, "h-navigate": ipc.CodeProtocol, "h-many": ipc.CodeProtocol, "h-silent": ipc.CodeSilent,
		"h-socket-origin": ipc.CodeProtocol, "h-socket-size": ipc.CodeProtocol, "h-socket-kind": ipc.CodeProtocol,
		"h-socket-code": ipc.CodeProtocol, "h-navigation": ipc.CodeProtocol,
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			l := Limits{Answer: time.Minute}
			switch mode {
			case "h-mute":
				l.Start = 2 * time.Second
			case "h-silent":
				l.Answer = 2 * time.Second
			}
			b, r := newBroker(t, mode, l)
			if mode == "h-nosandbox" && b.config.AllowNoSandbox {
				t.Skip("runs without a sandbox")
			}
			p, err := b.Open(context.Background(), "about:blank")
			if err != nil {
				if code(err) != wanted {
					t.Errorf("%v, want %s", err, wanted)
				}
				if strings.ContainsAny(err.Error(), "\x1b\x07") {
					t.Errorf("control characters in %q", err)
				}
				return
			}
			if strings.Contains(p.Sandbox(), "\x1b") {
				t.Error("control characters in the status")
			}
			gone(t, p, wanted)
			if _, err := eval(p, "1"); code(err) != wanted {
				t.Error(err)
			}
			b.Close()
			if !r.told(1) {
				t.Error("nobody was told")
			}
			if len(b.pages) > 0 {
				t.Error("the page is still counted")
			}
		})
	}
	t.Cleanup(func() {
		if requests.Load() > 0 {
			t.Error("a request got out")
		}
	})
}

// The requests that keepaliveFlood makes: one with too large a body and many
// that the server does not answer.
const floodRequests = 101

// keepaliveFlood asks for requests that outlive the page and says how many of
// them were answered, which the refused ones are.
func keepaliveFlood() {
	post := func(id uint32, size int) {
		send(2, id, `{"method":"fetch","body":true,"params":{"url":"/k","method":"POST","keepalive":true}}`)
		for ; size > 0; size -= 32 << 10 {
			send(6, id, strings.Repeat("x", min(size, 32<<10)))
		}
		send(7, id, "")
	}
	post(2, maxKeepalive+1)
	for i := range uint32(floodRequests - 1) {
		post(4+2*i, 1)
	}
	var h [9]byte
	for replies := 0; ; {
		if _, err := io.ReadFull(os.Stdin, h[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, os.Stdin, int64(binary.BigEndian.Uint32(h[5:]))); err != nil {
			return
		}
		if h[0] != 3 {
			continue
		}
		if replies++; replies == floodRequests-maxKeepalives || replies == floodRequests {
			send(4, 0, fmt.Sprintf(`{"method":"console","params":{"level":"log","text":"%d"}}`, replies))
		}
	}
}

// TestKeepaliveLimits gives hostile processes pages of their own. The requests
// that may outlive them are bounded in size, for each page and in all.
func TestKeepaliveLimits(t *testing.T) {
	got := make(chan int64, allKeepalives+floodRequests)
	stop := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/k" {
			return
		}
		got <- r.ContentLength
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	defer s.Close()
	defer close(stop)
	b, rec := newBroker(t, "h-keepalive", Limits{})
	said := func(text string) int {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		n := 0
		for _, l := range rec.lines {
			if l == "log: "+text {
				n++
			}
		}
		return n
	}
	pages := allKeepalives / maxKeepalives
	for i := range pages + 1 {
		open(t, b, s.URL+"/page")
		// Pages get their share until all is taken. Then all are refused.
		text, times := "85", i+1
		if i == pages {
			text, times = "101", 1
		}
		for deadline := time.Now().Add(2 * time.Minute); said(text) < times; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("page", i, "did not say", text)
			}
		}
	}
	for range allKeepalives {
		select {
		case n := <-got:
			if n != 1 {
				t.Error("a body of", n, "bytes")
			}
		case <-time.After(time.Minute):
			t.Fatal("too few requests")
		}
	}
	select {
	case <-got:
		t.Error("too many requests")
	case <-time.After(100 * time.Millisecond):
	}
}

// TestLie gives a hostile process a page of its own. What it says about its
// origin does not arrive.
func TestLie(t *testing.T) {
	got := make(chan *http.Request, 10)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got <- r }))
	defer s.Close()
	b, _ := newBroker(t, "h-lie", Limits{})
	open(t, b, s.URL+"/page")
	<-got // the document
	select {
	case r := <-got:
		if r.URL.Path != "/target" || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Referer") != s.URL+"/page" || "http://"+r.Host != s.URL || r.Header.Get("Sec-Fetch-Site") == "none" {
			t.Error(r.URL, r.Host, r.Header)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no request")
	}
}

// TestUninterruptible runs what engine/js lists as impossible to stop.
func TestUninterruptible(t *testing.T) {
	hole := `var o = {length: 2 ** 53 - 1}, a = new Array(2 ** 32 - 1), P = Array.prototype; `
	for name, src := range map[string]string{
		"indexOf": `P.indexOf.call(o, 1)`, "lastIndexOf": `P.lastIndexOf.call(o, 1)`, "includes": `P.includes.call(o, 1)`,
		"join": `a.join("")`, "toString": `a.toString()`, "toLocaleString": `a.toLocaleString()`,
		"reverse": `P.reverse.call(o)`, "copyWithin": `P.copyWithin.call(o, 0, 1)`, "concat": `for (;;) a.concat(a)`,
		"slice": `for (;;) a.slice(1)`, "splice": `P.splice.call(o, 0, 1)`, "shift": `P.shift.call(o)`,
		"unshift": `P.unshift.call({length: 2 ** 53 - 2}, 1)`, "sort": `P.sort.call(o)`, "flat": `P.flat.call(o)`,
		"forEach": `P.forEach.call(o, () => 1)`, "map": `for (;;) P.map.call(a, () => 1)`, "some": `P.some.call(o, () => 0)`,
		"reduce": `P.reduce.call(o, () => 1, 1)`, "String.raw": `String.raw({raw: {length: 2 ** 53 - 1}})`,
		"drop": `a.values().drop(2 ** 40).next()`,
		// These can end at the memory limit first.
		"spread": `[...a]`, "Array.from": `Array.from(a)`, "stringify": `JSON.stringify(a)`, "toArray": `a.values().toArray()`,
		"parser":      `for (;;) new Function("x;".repeat(5e6))`,
		"typed array": `const b = new Uint8Array(4e8); for (;;) b.indexOf(1)`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := newBroker(t, "content", Limits{Limits: content.Limits{Task: 300 * time.Millisecond, Overdue: 700 * time.Millisecond}})
			p := open(t, b, "about:blank")
			_, err := eval(p, hole+src)
			switch c := code(err); c {
			case ipc.CodeScript, ipc.CodeDeadline, ipc.CodeException, ipc.CodeMemory, ipc.CodeBroken:
				t.Log(c)
			default:
				t.Error(err)
			}
		})
	}
}

func TestMemory(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{Memory: 900 << 20, Limits: content.Limits{JSMemory: 100 << 20, WasmMemory: 100 << 20}})
	other := open(t, b, "about:blank")
	p := open(t, b, "about:blank")
	// Inside the limits of the engine a script gets an error.
	for _, src := range []string{
		`let a = []; for (;;) a.push(new ArrayBuffer(1 << 20))`, `let s = "x"; for (;;) s += s`,
		`let m = []; for (;;) { m.push(new WebAssembly.Memory({initial: 100})); new Uint8Array(m.at(-1).buffer).fill(1) }`,
	} {
		_, err := eval(p, src)
		if c := code(err); c != ipc.CodeException && c != ipc.CodeBroken {
			t.Errorf("%s: %v", src, err)
		}
		if code(err) == ipc.CodeBroken {
			p = open(t, b, "about:blank")
		}
	}
	want(t, other, `1`, "1")

	// Past them the parent sees it, whatever the process says.
	b, _ = newBroker(t, "content", Limits{Memory: 400 << 20, Limits: content.Limits{JSMemory: 4 << 30, Kernel: 4 << 30}})
	other, p = open(t, b, "about:blank"), open(t, b, "about:blank")
	if _, err := eval(p, `var a = []; for (let i = 0; i < 600; i++) a.push(new Uint8Array(1 << 20).fill(i)); 1`); err != nil && code(err) != ipc.CodeMemory {
		t.Error(err)
	}
	gone(t, p, ipc.CodeMemory)
	want(t, other, `1`, "1")
}

// slowModule has many functions with so many blocks that each takes a while but
// none counts as too complex.
const slowModule = `(() => {
	const leb = n => { const b = []; do { b.push(n & 127 | (n > 127 ? 128 : 0)); n >>>= 7 } while (n); return b };
	const section = (id, body) => [id, ...leb(body.length), ...body];
	const blocks = 1900, count = 2000, body = [0];
	for (let i = 0; i < blocks; i++) body.push(32, 0, 4, 64, 11);
	body.push(11);
	const f = Uint8Array.from([...leb(body.length), ...body]);
	const head = [0, 97, 115, 109, 1, 0, 0, 0, ...section(1, [1, 96, 1, 127, 0]), ...section(3, [...leb(count), ...new Array(count).fill(0)])];
	const size = leb(count).length + f.length * count;
	const code = [10, ...leb(size), ...leb(count)];
	const m = new Uint8Array(head.length + code.length + f.length * count);
	m.set(head); m.set(code, head.length);
	for (let i = 0; i < count; i++) m.set(f, head.length + code.length + i * f.length);
	return m;
})()`

func TestCompile(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{Limits: content.Limits{Compile: time.Second}})
	p := open(t, b, "about:blank")
	want(t, p, `var m = `+slowModule+`; m.length > 1e6`, "true")
	want(t, p, `WebAssembly.compile(m).then(() => console.log("done"), console.log); 1`, "1")
	gone(t, p, ipc.CodeCompile)
}

// TestScriptFlood shows that a script cannot make an honest process look like a
// hostile one.
func TestScriptFlood(t *testing.T) {
	b, r := newBroker(t, "content", Limits{})
	p := open(t, b, "about:blank")
	want(t, p, `for (let i = 0; i < 5000; i++) console.log("x".repeat(10000)); 1`, "1")
	if _, err := eval(p, `for (let i = 0; i < 3000; i++) fetch("http://127.0.0.1:1/").catch(() => 1); 1`); err != nil {
		t.Error(err)
	}
	want(t, p, `new Promise(done => setTimeout(() => { console.log("after"); done(1) }, 100))`, "1")
	// A slow machine may write the long messages no faster than the limit allows.
	want(t, p, `for (let i = 0; i < 50000; i++) console.log(""); 1`, "1")
	want(t, p, `new Promise(done => setTimeout(() => { console.log("after"); done(1) }, 100))`, "1")
	if n := strings.Count(r.text(), "xxx…"); n < 100 || n > 5000 {
		t.Errorf("%d messages", n)
	}
	if !strings.Contains(r.text(), "messages were dropped") {
		t.Error("nothing about dropped messages")
	}
}

func TestManyPages(t *testing.T) {
	const n = 20
	b, r := newBroker(t, "content", Limits{Pages: n, Limits: content.Limits{Task: 300 * time.Millisecond, Overdue: 500 * time.Millisecond}})
	pages := make([]*Page, n)
	errs := make(chan error)
	for i := range pages {
		go func() {
			p, err := b.Open(context.Background(), "about:blank")
			pages[i] = p
			errs <- err
		}()
	}
	for range pages {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Open(context.Background(), "about:blank"); code(err) != ipc.CodeTooMany {
		t.Error(err)
	}
	for i, p := range pages {
		if i%4 == 0 {
			go eval(p, `Array.prototype.indexOf.call({length: 2 ** 53 - 1}, 1)`)
		}
	}
	for i, p := range pages {
		if i%4 == 0 {
			gone(t, p, ipc.CodeScript)
		} else {
			want(t, p, fmt.Sprint(i, " + 1"), fmt.Sprint(i+1))
		}
	}
	b.Close()
	if !r.told(n / 4) {
		t.Error("not every lost page was reported once")
	}
}

// victim is a broker that tells the process ids of its pages and waits.
func victim(args []string) {
	b, err := New(Config{Version: "test", Program: self(), Args: []string{args[0]}, AllowNoSandbox: args[1] == "true"})
	if err != nil {
		panic(err)
	}
	for _, src := range []string{`1`, `for (;;);`, `Array.prototype.indexOf.call({length: 2 ** 53 - 1}, 1)`} {
		p, err := b.Open(context.Background(), "about:blank")
		if err != nil {
			fmt.Println("error", err)
			return
		}
		if args[0] == "content" {
			go eval(p, src)
		}
		fmt.Println(p.process.proc.Pid())
	}
	fmt.Println("ready")
	time.Sleep(time.Hour)
}

func TestNavigationSource(t *testing.T) {
	seen := make(chan *http.Request, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			r.ParseForm()
			seen <- r
		} else {
			w.Header().Set("Set-Cookie", "a=b; SameSite=Strict")
		}
	}))
	defer s.Close()
	nav := make(chan ipc.Navigation, 2)
	b, err := New(Config{Version: "test", Program: self(), Args: []string{"h-post"}, AllowNoSandbox: true, OnNavigate: func(_, _ *Page, n ipc.Navigation) { nav <- n }})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	p, err := b.Open(ctx, s.URL+"/start")
	if err != nil {
		t.Fatal(err)
	}
	var n ipc.Navigation
	select {
	case n = <-nav:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for _, space := range []fetch.AddressSpace{fetch.AddressPublic, fetch.AddressLocal} {
		source := &Page{origin: p.origin, url: p.url, space: space}
		if _, err := b.open(ctx, source, n); !errors.Is(err, fetch.ErrBlocked) {
			t.Fatal(space, err)
		}
	}
	if _, err := b.open(ctx, p, n); err != nil {
		t.Fatal(err)
	}
	r := <-seen
	if r.Method != "POST" || r.Form.Get("x") != "1" || r.Header.Get("Referer") != s.URL+"/start" || r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("Cookie") != "a=b" {
		t.Fatal(r.Method, r.Form, r.Header)
	}
}

func TestHostileStorage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer s.Close()
	for _, mode := range []string{"h-storage-origin", "h-storage-tab", "h-storage-write", "h-idb-origin", "h-idb-foreign"} {
		t.Run(mode, func(t *testing.T) {
			b, _ := newBroker(t, mode, Limits{})
			p, err := b.Open(t.Context(), s.URL)
			if err != nil {
				if code(err) != ipc.CodeProtocol {
					t.Fatal(err)
				}
				return
			}
			gone(t, p, ipc.CodeProtocol)
			if len(b.storage.areas) != 0 {
				t.Fatal("storage changed")
			}
		})
	}
}

func TestHostileAppLink(t *testing.T) {
	b, _ := newBroker(t, "h-app-link", Limits{})
	links := make(chan string, 3)
	b.config.OnNavigate = func(_, _ *Page, n ipc.Navigation) { links <- n.URL }
	open(t, b, "about:blank")
	select {
	case link := <-links:
		if link != "mailto:test@example.test" {
			t.Fatal(link)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("missing app link")
	}
}

func TestHostileIDB(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	p, q := open(t, b, server.URL), open(t, b, server.URL)
	call := func(p *Page, r idb.Request) idb.Result {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		_, body, err := p.databaseRequest([]byte("{}"), bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer body.Close()
		var out idb.Result
		if err := json.NewDecoder(body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	opened := call(p, idb.Request{Op: "open", Name: "test"})
	r := idb.Request{Connection: opened.Connection, Transaction: opened.Transaction, Op: "createStore", Store: "s"}
	if got := call(q, r); got.Error != "InvalidStateError" {
		t.Fatal(got)
	}
	if got := call(p, r); got.Error != "" {
		t.Fatal(got)
	}
	r.Op = "put"
	r.Key = &idb.Key{Kind: idb.String, Text: strings.Repeat("0", idb.MaxKey+4)}
	if got := call(p, r); got.Error != "DataError" {
		t.Fatal(got)
	}
	r.Key = &idb.Key{Kind: idb.Number, Text: "1"}
	if got := call(p, r); got.Error != "" {
		t.Fatal(got)
	}
	r.Op = "cursor"
	r.Direction = "next"
	for range idb.MaxCursors {
		if got := call(p, r); got.Cursor == 0 {
			t.Fatal(got)
		}
	}
	if got := call(p, r); got.Error != "QuotaExceededError" {
		t.Fatal(got)
	}
	r.Op = "createStore"
	for i := 1; i < idb.MaxStores; i++ {
		r.Store = fmt.Sprint(i)
		if got := call(p, r); got.Error != "" {
			t.Fatal(got)
		}
	}
	r.Store = "overflow"
	if got := call(p, r); got.Error != "QuotaExceededError" {
		t.Fatal(got)
	}
	p.Close()
	if got := call(q, idb.Request{Op: "open", Name: "test"}); !got.Upgrade {
		t.Fatal(got)
	}
}
