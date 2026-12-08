package browser

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// These pages use no external requests. They model the timing and loading
// patterns reported in issues 137 and 115.
func TestJavaScriptHeavyFixtures(t *testing.T) {
	t.Run("hydration and rerender", func(t *testing.T) {
		srv := htmlServer(`<body><div id="root"></div><script>
setTimeout(()=>{root.textContent="Hydrated content"},700);
setTimeout(()=>{root.textContent="Hydrated content after rerender"},1300);
</script></body>`)
		defer srv.Close()
		b := newTestBrowser(t)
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
		srv := htmlServer(`<body><a id="go" href="/next">next</a><main>First view</main><script>
go.addEventListener('click', e=>{e.preventDefault();history.pushState({},'', '/next');document.querySelector('main').textContent='Second view'});
</script></body>`)
		defer srv.Close()
		b := newTestBrowser(t)
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		changed := make(chan Change, 1)
		go func() { c, _ := b.WaitChange(context.Background(), time.Now()); changed <- c }()
		time.Sleep(150 * time.Millisecond)
		_, err = chromedp.Run(b.tab, chromedp.Click("#go"))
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
		p, err = b.Capture(context.Background(), 500*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(p.URL, "/next") || !strings.Contains(p.HTML, `<main>Second view</main>`) {
			t.Fatalf("route was not recaptured: URL=%s HTML=%s", p.URL, p.HTML)
		}
		if _, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		b.nav.markActionURL(srv.URL)
		if _, err := chromedp.Run(b.tab, chromedp.Click("#go")); err != nil {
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
		b := newTestBrowser(t)
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.HTML, `>Lazy body text</div>`) || !strings.Contains(p.HTML, `<p>Infinite list item</p>`) {
			t.Fatalf("lazy content missing: %s", p.HTML)
		}
	})

	t.Run("long pages skip automatic scrolling", func(t *testing.T) {
		srv := htmlServer(`<body><main>` + strings.Repeat("Long article text. ", 100) + `</main><div id="sentinel" style="margin-top:4000px">Loading</div><script>
new IntersectionObserver(es=>{if(es.some(e=>e.isIntersecting))sentinel.textContent='Unexpected scroll'}).observe(sentinel);
</script></body>`)
		defer srv.Close()
		b := newTestBrowser(t)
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
		b := newTestBrowser(t)
		p, err := b.LoadWaitFor(context.Background(), srv.URL, 8*time.Second, 2*time.Second, "#ready")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.HTML, `>Loading</div>`) {
			t.Fatal("wait_for page was scrolled automatically")
		}
	})

	t.Run("polling page is bounded", func(t *testing.T) {
		srv := htmlServer(`<body><p>Poll target</p><script>setInterval(()=>{document.querySelector('p').textContent='Poll '+Date.now()},500)</script></body>`)
		defer srv.Close()
		b := newTestBrowser(t)
		start := time.Now()
		p, err := b.Load(context.Background(), srv.URL, 8*time.Second, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("polling capture in %s", time.Since(start).Round(time.Millisecond))
		if !strings.Contains(p.HTML, `<p>Poll `) {
			t.Fatalf("no polling text captured: %s", p.HTML)
		}
	})
}
