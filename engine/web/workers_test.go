package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/js"
)

func (p *page) waitForLogs(n int) string {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		p.h.mu.Lock()
		ready := len(p.h.log) >= n
		p.h.mu.Unlock()
		if ready {
			return p.h.take()
		}
		select {
		case <-ctx.Done():
			p.t.Fatalf("waiting for %d messages, got %q", n, p.h.take())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestDataTransferIsNotExposedInWorkers(t *testing.T) {
	p := open(t, nil, `<script>new Worker("data:text/javascript,postMessage('DataTransfer' in self)").onmessage=e=>log(e.data)</script>`, options_{}).settle()
	if got := p.waitForLogs(1); !strings.Contains(got, "false") {
		t.Fatalf("worker DataTransfer exposure = %s, want false", got)
	}
}

func TestWorkers(t *testing.T) {
	h := &host{files: map[string]string{
		"https://a.test/dir/classic.js": `importScripts("more.js")
			onmessage=e=>postMessage([self===globalThis, name, typeof document, typeof Window, typeof navigator.serviceWorker, "responseXML" in XMLHttpRequest.prototype, answer + e.data])`,
		"https://a.test/dir/more.js":   "var answer=40",
		"https://a.test/dir/module.js": `import {n} from "./dep.js"; postMessage(n)`,
		"https://a.test/dir/dep.js":    "export const n=42",
	}}
	p := open(t, h, `<script>
	const a=new Worker("classic.js",{name:"test"})
	a.onmessage=e=>log(e.data)
	a.postMessage(2)
	const b=new Worker("module.js",{type:"module"})
	b.onmessage=e=>log(e.data)
	const c=new Worker(URL.createObjectURL(new Blob(["postMessage(43)"],{type:"text/javascript"})))
	c.onmessage=e=>log(e.data)
	</script>`, options_{}).settle()
	logs := p.waitForLogs(3)
	if !strings.Contains(logs, "true,test,undefined,undefined,undefined,false,42") || !strings.Contains(logs, "43") || !strings.Contains(logs, "\n42") && !strings.HasPrefix(logs, "42") {
		t.Fatal(logs)
	}
}

func TestWorkerOpaqueCallbacks(t *testing.T) {
	const cdn = "https://cdn.test/script.js"
	h := &host{opaque: cdn, files: map[string]string{
		"https://a.test/dir/worker.js": `addEventListener("error", e => {
			e.preventDefault()
			postMessage([e.message, e.filename, e.lineno, e.colno, e.error === null])
		})
		importScripts("https://cdn.test/script.js")`,
		cdn: `setTimeout(() => { throw new Error("private") }, 0)
			setTimeout(() => { throw "private" }, 0)`,
	}}
	p := open(t, h, `<script>
	const worker = new Worker("worker.js")
	worker.onmessage = e => log(e.data)
	</script>`, options_{}).settle()
	const muted = "Script error.,,0,0,true"
	if got := p.waitForLogs(2); got != muted+"\n"+muted {
		t.Fatal(got)
	}
}

func TestWorkerMessages(t *testing.T) {
	p := open(t, nil, `<script>
	const blob = new Blob(["onmessage = e => { const {buffer, port, self} = e.data; port.postMessage([self === e.data, port === e.ports[0], new Uint8Array(buffer)[0]]); postMessage(buffer,[buffer]) }"],{type:"text/javascript"})
	const worker = new Worker(URL.createObjectURL(blob))
	const channel = new MessageChannel()
	channel.port1.onmessage = e => log(e.data)
	const object = {buffer: new Uint8Array([42]).buffer, port:channel.port2}
	object.self = object
	worker.onmessage = e => log(new Uint8Array(e.data)[0])
	worker.postMessage(object,[object.buffer,object.port])
	log(object.buffer.byteLength)
	</script>`, options_{}).settle()
	if got := p.waitForLogs(3); got != "0\ntrue,true,42\n42" && got != "0\n42\ntrue,true,42" {
		t.Fatal(got)
	}
}

func TestWorkerLimits(t *testing.T) {
	h := &host{wait: map[string]chan struct{}{"https://a.test/dir/wait.js": make(chan struct{})}}
	p := open(t, h, `<script>
	const workers = Array.from({length:16},()=>new Worker("wait.js"))
	try { new Worker("wait.js") } catch (e) { log(e.name) }
	try { for(let i=0;i<5000;i++) workers[0].postMessage(i) } catch (e) { log(e.name) }
	workers.forEach(w=>w.terminate())
	</script>`, options_{}).settle()
	if got := p.h.take(); got != "QuotaExceededError\nQuotaExceededError" {
		t.Fatal(got)
	}
	p.close()
}

func TestWorkerTermination(t *testing.T) {
	p := open(t, nil, `<script>
	const worker=new Worker("data:text/javascript,postMessage(1);while(true){}")
	worker.onmessage=e=>{log(e.data);worker.terminate()}
	</script>`, options_{}).settle()
	if got := p.waitForLogs(1); got != "1" {
		t.Fatal(got)
	}
	p.close()
}

func TestWorkerNavigation(t *testing.T) {
	p := open(t, nil, `<script>
	new Worker("data:text/javascript,while(true){}")
	</script>`, options_{}).settle()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	select {
	case <-p.Load(Source{URL: home, Body: strings.NewReader("next")}):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	p.WaitWorkers()
	p.all.pool.mu.Lock()
	defer p.all.pool.mu.Unlock()
	if n := len(p.all.pool.workers); n != 0 {
		t.Fatalf("%d workers left", n)
	}
}

func TestWorkerNested(t *testing.T) {
	p := open(t, &host{files: map[string]string{
		"https://a.test/dir/nest.js": `const worker=new Worker("inner.js")
		worker.onmessage=e=>postMessage(e.data+1)`,
		"https://a.test/dir/inner.js": `postMessage(41)`,
	}}, `<script>new Worker("nest.js").onmessage=e=>log(e.data)</script>`, options_{}).settle()
	if got := p.waitForLogs(1); got != "42" {
		t.Fatal(got)
	}
}

func TestWorkerErrors(t *testing.T) {
	p := open(t, &host{files: map[string]string{
		"https://a.test/dir/fail.js": `onerror=(message, file, line, column, error)=>postMessage([error.message, line])
		throw new Error("failure")`,
	}}, `<script>
	const w = new Worker("fail.js")
	w.onmessage = e=>log(e.data)
	w.onerror = e=>{log(e.message,e.filename,e.lineno);e.preventDefault()}
	const missing = new Worker("missing.js")
	missing.onerror = e=>log(e.constructor.name)
	</script>`, options_{}).settle()
	got := p.waitForLogs(3)
	if !strings.Contains(got, "failure,2") || !strings.Contains(got, "failure https://a.test/dir/fail.js 2") || !strings.Contains(got, "Event") {
		t.Fatal(got)
	}
}

func TestWorkerDepth(t *testing.T) {
	p := open(t, &host{files: map[string]string{
		"https://a.test/dir/nest.js": `try {
			const w=new Worker("nest.js")
			w.onmessage=e=>postMessage(e.data+1)
		} catch(e){postMessage(e.name)}`,
	}}, `<script>new Worker("nest.js").onmessage=e=>log(e.data)</script>`, options_{}).settle()
	if got := p.waitForLogs(1); got != "QuotaExceededError111" {
		t.Fatal(got)
	}
}

func TestWorkerAPIs(t *testing.T) {
	p := open(t, &host{files: map[string]string{
		"https://a.test/dir/worker.js": `const xhr=new XMLHttpRequest()
		xhr.open("GET","answer",false)
		xhr.send()
		const reader=new FileReaderSync()
		postMessage([xhr.responseText,reader.readAsText(new Blob(["OK"])),typeof WebAssembly,typeof crypto,typeof document,typeof localStorage,typeof SharedArrayBuffer])`,
		"https://a.test/dir/answer": "42",
	}}, `<script>new Worker("worker.js").onmessage=e=>log(e.data)</script>`, options_{}).settle()
	if got := p.waitForLogs(1); got != "42,OK,object,object,undefined,undefined,undefined" {
		t.Fatal(got)
	}
}

func TestWorkerBroadcast(t *testing.T) {
	p := open(t, nil, `<script>
	const b=new BroadcastChannel("test")
	b.onmessage=e=>log(e.data)
	const worker=new Worker(URL.createObjectURL(new Blob(["const b=new BroadcastChannel('test');b.onmessage=e=>b.postMessage(e.data+1);postMessage('ready')"])))
	worker.onmessage=e=>b.postMessage(41)
	</script>`, options_{}).settle()
	if got := p.waitForLogs(1); got != "42" {
		t.Fatal(got)
	}
}

func TestWorkerMemory(t *testing.T) {
	h := &host{}
	p, err := New(Options{Host: h, JS: js.Options{MemoryLimit: 16 << 20}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ended := make(chan struct{})
	go func() { p.Loop.Run(ctx); close(ended) }()
	defer func() {
		cancel()
		<-ended
		p.RT.Close()
		p.WaitWorkers()
		if got := p.opt.JS.Budget.Used(); got != 0 {
			t.Error(got)
		}
	}()
	done := make(chan struct{})
	p.Loop.Post(js.SourceUser, func() error {
		defer close(done)
		_, err := p.Realm.Eval("test", `const w=new Worker("data:text/javascript,let a=new ArrayBuffer(6291456);postMessage(1);onmessage=()=>new ArrayBuffer(10485760)")
		w.onmessage=()=>{globalThis.started=true;w.postMessage(1)}
		w.onerror=e=>{e.preventDefault();globalThis.failed=e.message||"error"}`)
		return err
	})
	<-done
	test := &page{Page: p, h: h, t: t}
	for test.eval("Boolean(globalThis.failed)") != "true" {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := test.eval("globalThis.started"); got != "true" {
		t.Fatal(got, test.eval("globalThis.failed"))
	}
}

func BenchmarkWorkerStart(b *testing.B) {
	p := open(b, nil, "", options_{}).settle()
	for b.Loop() {
		p.eval(`globalThis.worker=new Worker("data:text/javascript,postMessage(1)");worker.onmessage=e=>log(e.data)`)
		p.settle()
		if got := p.waitForLogs(1); got != "1" {
			b.Fatal(got)
		}
		b.StopTimer()
		p.eval("worker.terminate()")
		p.WaitWorkers()
		b.StartTimer()
	}
}

func BenchmarkWorker(b *testing.B) {
	p := open(b, nil, "", options_{}).settle()
	base := p.opt.JS.Budget.Used()
	p.eval(`globalThis.worker=new Worker("data:text/javascript,postMessage(1)")`)
	p.settle()
	heap := p.opt.JS.Budget.Used() - base
	p.eval("worker.terminate()")
	p.WaitWorkers()
	b.ResetTimer()
	for b.Loop() {
		p.eval(`new Worker("data:text/javascript,postMessage(1)").onmessage=e=>e.target.terminate()`)
		p.settle()
		p.WaitWorkers()
	}
	b.ReportMetric(float64(heap), "js-B/worker")
}
