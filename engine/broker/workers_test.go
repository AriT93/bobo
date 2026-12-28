package broker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkerImports(t *testing.T) {
	var blocked atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/classic":
			fmt.Fprint(w, "postMessage(1)")
		case "/module":
			w.Header().Set("Access-Control-Allow-Origin", "*")
			fmt.Fprint(w, "export const n=2")
		case "/secret":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "postMessage('leaked')")
		case "/error":
			fmt.Fprint(w, "throw new Error('secret')")
		case "/blocked":
			blocked.Add(1)
		}
	}))
	defer cdn.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<script>
			const cdn=%q
			var results=[]
			function run(url,options){
				const w=new Worker(url,options)
				w.onmessage=e=>results.push(e.data)
				w.onerror=e=>{results.push(e.message||"load");e.preventDefault()}
			}
			run(cdn+"/blocked")
			run("module",{type:"module"})
			run("restricted")
			run(URL.createObjectURL(new Blob(["importScripts('"+cdn+"/classic')"])))
			run(URL.createObjectURL(new Blob(["importScripts('"+cdn+"/error')"])))
			run(URL.createObjectURL(new Blob(["try{importScripts('"+cdn+"/error')}catch(e){postMessage(e.name)}"])))
			run(URL.createObjectURL(new Blob(["try{importScripts('"+cdn+"/secret')}catch(e){postMessage(e.name)}"])))
			</script>`, cdn.URL)
		case "/module":
			fmt.Fprintf(w, `import {n} from %q;postMessage(n)`, cdn.URL+"/module")
		case "/restricted":
			w.Header().Set("Content-Security-Policy", "script-src 'self'; script-src-elem *")
			fmt.Fprintf(w, `try{importScripts(%q)}catch(e){postMessage("policy")}`, cdn.URL+"/blocked")
		}
	}))
	defer s.Close()
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL)
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		got, err := eval(p, "globalThis.results?.sort().join(',')")
		if err != nil {
			t.Fatal(err)
		}
		if got == "1,2,NetworkError,NetworkError,The script at another origin failed.,load,policy" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(got)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if blocked.Load() != 0 {
		t.Fatal("forbidden request reached the server")
	}
}

func TestWorkers(t *testing.T) {
	var foreign atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { foreign.Add(1) }))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Security-Policy", "worker-src 'self' data:; connect-src 'none'")
			fmt.Fprint(w, `<script>
			var results=[]
			for(const url of ["worker.js","bad.js","redirect.js","data:text/javascript,postMessage(origin)"]){
				const worker=new Worker(url)
				worker.onmessage=e=>{results.push(e.data);worker.terminate()}
				worker.onerror=e=>{results.push(e.constructor.name);worker.terminate()}
			}
			</script>`)
		case "/worker.js":
			w.Header().Set("Content-Security-Policy", "connect-src 'self'; script-src 'self'")
			fmt.Fprint(w, `fetch("text",{keepalive:true}).then(r=>r.text()).then(v=>postMessage(v))`)
		case "/text":
			fmt.Fprint(w, "answer")
		case "/bad.js":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "postMessage('bad')")
		case "/redirect.js":
			http.Redirect(w, r, other.URL, http.StatusFound)
		}
	}))
	defer s.Close()
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, s.URL)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := p.Settle(ctx, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	for {
		got, err := eval(p, "results.sort().join(',')")
		if err != nil {
			t.Fatal(err)
		}
		if got == "Event,Event,answer,null" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("worker results %q", got)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if foreign.Load() != 0 {
		t.Fatal("cross-origin request")
	}
	p.Close()
	p.g.mu.Lock()
	defer p.g.mu.Unlock()
	if n := len(p.workers); n != 0 {
		t.Fatalf("%d workers left", n)
	}
}
