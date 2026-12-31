package boboengine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

func TestCaptureWaitsForVisibleTextOnUnsettledPage(t *testing.T) {
	oldWait := emptyTextSettleWait
	emptyTextSettleWait = 3 * time.Second
	t.Cleanup(func() { emptyTextSettleWait = oldWait })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/chunks":
			fmt.Fprint(w, `<body><div id="app">Loading</div><div hidden>hidden fake text</div><script>const ignored = "script fake text"</script><noscript>noscript fake text</noscript><script type="module" src="/main.js"></script>`)
		case "/main.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `document.querySelector("#app").replaceChildren(); await import("/slow-one.js"); await import("/slow-two.js"); document.querySelector("#app").textContent="chunks ready";`)
		case "/slow-one.js", "/slow-two.js":
			time.Sleep(180 * time.Millisecond)
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `export const ready = true`)
		case "/empty":
			fmt.Fprint(w, `<body><noscript>not visible page text</noscript>`)
		case "/busy":
			fmt.Fprint(w, `<body><div id="visible"></div><div hidden>hidden fake text</div><script>const ignored = "script fake text";setTimeout(()=>document.querySelector("#visible").textContent="arrived",1000);setInterval(()=>document.body.appendChild(document.createElement("i")),10)</script><noscript>noscript fake text</noscript>`)
		case "/empty-busy":
			fmt.Fprint(w, `<body><div hidden>hidden fake text</div><script>const ignored = "script fake text";setInterval(()=>document.body.appendChild(document.createElement("i")),10)</script><noscript>noscript fake text</noscript>`)
		}
	}))
	defer server.Close()
	path := helper(t)
	s, err := open("test", engine.Options{ExecPath: path, NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1", ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ctx := t.Context()

	start := time.Now()
	p, err := s.LoadWaitFor(ctx, server.URL+"/chunks", 30*time.Second, 100*time.Millisecond, "")
	if err != nil || p == nil || !containsText(p.HTML, "chunks ready") {
		t.Fatalf("slow imports were captured before rendering: page=%v err=%v", p, err)
	}
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Fatalf("capture returned before sequential imports completed: %s", elapsed)
	}

	emptyTextSettleWait = 20 * time.Second
	start = time.Now()
	p, err = s.LoadWaitFor(ctx, server.URL+"/busy", 30*time.Second, 100*time.Millisecond, "")
	if err != nil || p == nil || !containsText(p.HTML, "arrived") {
		t.Fatalf("capture missed delayed visible text: page=%v err=%v", p, err)
	}
	if elapsed := time.Since(start); elapsed >= emptyTextSettleWait/2 {
		t.Fatalf("capture waited %s after visible text stabilized, want under half the %s limit", elapsed, emptyTextSettleWait)
	}

	emptyTextSettleWait = 3 * time.Second
	// A page whose timers stall on a busy machine looks settled, so this gives
	// it a longer quiet time and more than one try.
	var elapsed time.Duration
	for range 3 {
		start = time.Now()
		if _, err := s.LoadWaitFor(ctx, server.URL+"/empty-busy", 30*time.Second, time.Second, ""); err != nil {
			t.Fatal(err)
		}
		if elapsed = time.Since(start); elapsed >= emptyTextSettleWait-500*time.Millisecond {
			break
		}
	}
	if elapsed < emptyTextSettleWait-500*time.Millisecond {
		t.Fatalf("unsettled empty page wait = %s, want close to the %s limit", elapsed, emptyTextSettleWait)
	}

	start = time.Now()
	if _, err := s.LoadWaitFor(ctx, server.URL+"/empty", 30*time.Second, 100*time.Millisecond, ""); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > emptyTextSettleWait/2 {
		t.Fatalf("settled empty page waited for fallback: %s", elapsed)
	}
}

func containsText(html, text string) bool {
	return len(html) > 0 && strings.Contains(html, text)
}
