package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testWorkers(t *testing.T, open sessionFactory) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/dep.js":
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Write([]byte("export const add=n=>n+20"))
		case "/blob.js":
			w.Write([]byte("onmessage=e=>postMessage(e.data+2)"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cdn.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<main>Waiting</main><script>
			const classic = new Worker("classic.js")
			const module = new Worker("module.js", {type:"module"})
			const blob = new Worker(URL.createObjectURL(new Blob(["importScripts('` + cdn.URL + `/blob.js')"],{type:"text/javascript"})))
			classic.onmessage = e => module.postMessage(e.data)
			module.onmessage = e => blob.postMessage(e.data)
			blob.onmessage = e => document.querySelector("main").textContent = "Result " + e.data
			classic.postMessage(10)
			</script>`))
		case "/classic.js":
			w.Write([]byte(`importScripts("helper.js"); onmessage=e=>postMessage(double(e.data))`))
		case "/helper.js":
			w.Write([]byte("function double(n){return n*2}"))
		case "/module.js":
			w.Write([]byte(`import {add} from "` + cdn.URL + `/dep.js"; onmessage=e=>postMessage(add(e.data))`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	b := open(t, Options{})
	p, err := b.Load(context.Background(), srv.URL, 30*time.Second, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.HTML, "Result 42") {
		t.Fatal(p.HTML)
	}
}

// These pages use no external requests. They model the timing and loading
// patterns reported in issues 137 and 115.
func testJavaScriptHeavyFixtures(t *testing.T, open sessionFactory) {
	t.Run("quiet static page returns immediately", func(t *testing.T) {
		srv := htmlServer(`<body><main>Static body text</main></body>`)
		defer srv.Close()
		b := open(t, Options{})
		if _, err := b.Load(context.Background(), srv.URL, 8*time.Second, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		// Capture can also probe for lazy content. Bound just the settle wait.
		if p, err := b.Capture(context.Background(), 100*time.Millisecond); err != nil || !p.Settled {
			t.Fatalf("already-quiet page did not settle within 100ms: %v", err)
		}
	})

	t.Run("hydration and rerender", func(t *testing.T) {
		srv := htmlServer(`<body><div id="root"></div><script>
setTimeout(()=>{root.textContent="Hydrated content"},700);
setTimeout(()=>{root.textContent="Hydrated content after rerender"},1300);
</script></body>`)
		defer srv.Close()
		b := open(t, Options{})
		start := time.Now()
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("settled in %s", time.Since(start).Round(time.Millisecond))
		if !strings.Contains(p.HTML, `id="root">Hydrated content after rerender</div>`) {
			t.Fatalf("late render missing: %s", p.HTML)
		}
	})

	t.Run("client route", func(t *testing.T) {
		srv := htmlServer(`<body><button id="go">next</button><main>First view</main><script>
go.addEventListener('click', e=>{e.preventDefault();history.pushState({},'', '/next');document.querySelector('main').textContent='Second view'});
</script></body>`)
		defer srv.Close()
		b := open(t, Options{})
		_, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		changed := make(chan Change, 1)
		go func() { c, _ := b.WaitChange(context.Background(), time.Now()); changed <- c }()
		time.Sleep(150 * time.Millisecond)
		fields, err := b.FormFields(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		err = b.Activate(context.Background(), fields[0], nil)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case c := <-changed:
			if c != ClientNavigated {
				t.Fatalf("change = %v, want client navigation", c)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("client navigation was not noticed")
		}
		p, err := b.Capture(context.Background(), 500*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(p.URL, "/next") || !strings.Contains(p.HTML, `<main>Second view</main>`) {
			t.Fatalf("route was not recaptured: URL=%s HTML=%s", p.URL, p.HTML)
		}
		if _, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		fields, err = b.FormFields(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := b.Activate(context.Background(), fields[0], nil); err != nil {
			t.Fatal(err)
		}
		p, err = b.Snapshot(context.Background(), 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !p.ClientNavigated {
			t.Fatalf("Snapshot did not identify the history route change: page=%q", p.URL)
		}
	})

	t.Run("intersection lazy content and infinite list", func(t *testing.T) {
		srv := htmlServer(`<body style="height:10000px"><div id="sentinel" style="margin-top:2500px">Loading</div><script>
new IntersectionObserver(es=>{if(es.some(e=>e.isIntersecting)){sentinel.textContent='Lazy body text';let p=document.createElement('p');p.textContent='Infinite list item';document.body.append(p)} }).observe(sentinel);
</script></body>`)
		defer srv.Close()
		b := open(t, Options{})
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.HTML, `>Lazy body text</div>`) || !strings.Contains(p.HTML, `<p>Infinite list item</p>`) {
			t.Fatalf("lazy content missing: %s", p.HTML)
		}
	})

	t.Run("probe scroll detects document growth", func(t *testing.T) {
		srv := htmlServer(`<body style="height:10000px"><main>Short text</main><script>
addEventListener('scroll', function loadOnce(){removeEventListener('scroll',loadOnce);document.body.style.height='12000px';let p=document.createElement('p');p.textContent='Content after probe';document.body.append(p)});
</script></body>`)
		defer srv.Close()
		b := open(t, Options{})
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.HTML, `<p>Content after probe</p>`) {
			t.Fatalf("height-growth content missing: %s", p.HTML)
		}
	})

	t.Run("long pages skip automatic scrolling", func(t *testing.T) {
		srv := htmlServer(`<body><main>` + strings.Repeat("Long article text. ", 100) + `</main><div id="sentinel" style="margin-top:4000px">Loading</div><script>
new IntersectionObserver(es=>{if(es.some(e=>e.isIntersecting))sentinel.textContent='Unexpected scroll'}).observe(sentinel);
</script></body>`)
		defer srv.Close()
		b := open(t, Options{})
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.HTML, `>Loading</div>`) {
			t.Fatal("long page was scrolled automatically")
		}
	})

	t.Run("wait selector overrides scrolling", func(t *testing.T) {
		srv := htmlServer(`<body><div id="sentinel" style="margin-top:4000px">Loading</div><div id="ready">Ready</div><script>
new IntersectionObserver(es=>{if(es.some(e=>e.isIntersecting))sentinel.textContent='Unexpected scroll'}).observe(sentinel);
</script></body>`)
		defer srv.Close()
		b := open(t, Options{})
		p, err := b.LoadWaitFor(context.Background(), srv.URL, 8*time.Second, 2*time.Second, "#ready")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.HTML, `>Loading</div>`) {
			t.Fatal("wait_for page was scrolled automatically")
		}
	})

	t.Run("render after fetched data", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/data", func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(900 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":["alpha fetched","beta fetched"]}`))
		})
		mux.HandleFunc("/xhr", func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(600 * time.Millisecond)
			_, _ = w.Write([]byte("xhr fetched"))
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`<body><div id="root"><p>Loading</p></div><p id="x"></p><script>
fetch('/data').then(r=>r.json()).then(d=>{root.textContent=d.items.join(' ')});
const q=new XMLHttpRequest();q.open('GET','/xhr');q.onload=()=>{x.textContent=q.responseText};q.send();
</script></body>`))
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()
		b := open(t, Options{})
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"alpha fetched beta fetched", "xhr fetched"} {
			if !strings.Contains(p.HTML, want) {
				t.Fatalf("%q missing after fetch: %s", want, p.HTML)
			}
		}
	})

	t.Run("hanging request is bounded by settle", func(t *testing.T) {
		release := make(chan struct{})
		mux := http.NewServeMux()
		mux.HandleFunc("/hang", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`<body><main>Body text</main><script>fetch('/hang')</script></body>`))
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()
		defer close(release) // runs before Close, which waits for the handler
		b := open(t, Options{})
		start := time.Now()
		if _, err := b.Load(context.Background(), srv.URL, 8*time.Second, time.Second); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed > 4*time.Second {
			t.Fatalf("hanging fetch held the load for %s", elapsed)
		}
	})

	t.Run("polling page is bounded", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<body><p>Waiting for poll</p><script>setInterval(()=>fetch('/poll').then(r=>r.text()).then(t=>document.querySelector('p').textContent='Poll '+t),500)</script></body>`))
		})
		mux.HandleFunc("/poll", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(800 * time.Millisecond):
				_, _ = w.Write([]byte("response"))
			}
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()
		b := open(t, Options{})
		start := time.Now()
		if _, err := b.Load(context.Background(), srv.URL, 8*time.Second, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		// Wait until a long-poll request is active, then recapture while the
		// page continues to make overlapping requests.
		time.Sleep(600 * time.Millisecond)
		captureStart := time.Now()
		p, err := b.Capture(context.Background(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("polling capture in %s (page load %s)", time.Since(captureStart).Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		// Requests never stop, so the capture runs to the settle limit and
		// no further; by then the first poll has answered.
		if elapsed := time.Since(captureStart); elapsed > 3*time.Second {
			t.Fatalf("polling capture took %s, over the 2s settle limit", elapsed)
		}
		if !strings.Contains(p.HTML, "Poll response") {
			t.Fatalf("polled data missing: %s", p.HTML)
		}
	})
}
