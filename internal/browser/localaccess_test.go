package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"

	"github.com/AriT93/bobo/internal/chrometest"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/idptest"
)

// newLNABrowser starts Chromium with the probe page's port treated as a
// public address, so its requests to 127.0.0.1 need the local network
// permission, as an Okta page's requests to Okta Verify do.
func newLNABrowser(t *testing.T, pageURL string, allow []string) (*Browser, *eventLog) {
	t.Helper()
	path := testChrome(t)
	port := pageURL[strings.LastIndex(pageURL, ":")+1:]
	log := &eventLog{}
	b, err := newBrowser(Options{ExecPath: path, NoSandbox: os.Getuid() == 0, OnEvent: log.add, LocalAccess: allow},
		chromedp.Flag("ip-address-space-overrides", "127.0.0.1:"+port+"=public"))
	chrometest.RequireStarted(t, err)
	t.Cleanup(b.Close)
	return b, log
}

func probeResult(t *testing.T, b *Browser, url string) string {
	t.Helper()
	ctx := context.Background()
	if _, err := b.Load(ctx, url, 10*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if err := b.WaitFor(ctx, `#r:not(:empty)`, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s, _ := chromedp.Run(b.tab, chromedp.Evaluate[string](`document.getElementById("r").textContent`))
		if s != "probe pending" {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "probe pending"
}

func TestLocalAccessBlockedByDefault(t *testing.T) {
	verify := idptest.Verify()
	defer verify.Close()
	page := idptest.ProbePage(verify.URL)
	defer page.Close()
	b, log := newLNABrowser(t, page.URL, nil)
	if got := probeResult(t, b, page.URL); got != "probe failed" {
		t.Fatalf("probe = %q, want it blocked", got)
	}
	e := log.wait(t, EventLocalAccess)
	if e.URL != engine.Origin(page.URL) {
		t.Fatalf("reported %q, want %q", e.URL, engine.Origin(page.URL))
	}

	// Approving the origin for the session lets the next load through.
	if err := b.AllowLocalAccess(e.URL); err != nil {
		t.Fatal(err)
	}
	if got := probeResult(t, b, page.URL); got != "probe OK" {
		t.Fatalf("after approval probe = %q", got)
	}
}

func TestLocalAccessAllowlist(t *testing.T) {
	verify := idptest.Verify()
	defer verify.Close()
	page := idptest.ProbePage(verify.URL)
	defer page.Close()
	b, log := newLNABrowser(t, page.URL, []string{"https://*.okta.com", page.URL})
	if got := probeResult(t, b, page.URL); got != "probe OK" {
		t.Fatalf("probe = %q, want OK for an allowlisted origin", got)
	}
	if _, ok := log.has(EventLocalAccess); ok {
		t.Fatal("reported an allowlisted origin")
	}
}

func TestClientHintsNeverHeadless(t *testing.T) {
	srv := idptest.Headers()
	defer srv.Close()
	b := newTestBrowser(t)
	p, err := b.Load(context.Background(), srv.URL, 10*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(p.HTML), "headless") {
		t.Fatalf("headers say headless: %s", p.HTML)
	}
	brands, err := chromedp.Run(b.tab, chromedp.Evaluate[string](`JSON.stringify(navigator.userAgentData.brands) + " " + navigator.userAgent`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(brands), "headless") {
		t.Fatalf("navigator says headless: %s", brands)
	}
	// The user agent's Chrome version matches the client hints.
	ua := regexp.MustCompile(`Chrome/(\d+)\.`).FindStringSubmatch(p.HTML)
	if ua == nil || !strings.Contains(p.HTML, `v="`+ua[1]+`"`) {
		t.Fatalf("user agent and Sec-CH-UA disagree: %s", p.HTML)
	}
}

// Each server listens on its own port. No local access grant is needed.
func testLoopbackPorts(t *testing.T, open sessionFactory) {
	api := idptest.Verify()
	defer api.Close()
	socket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, _, err := ws.UpgradeHTTP(r, w)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if _, _, err := wsutil.ReadClientData(conn); err != nil {
			t.Error(err)
			return
		}
		if err := wsutil.WriteServerText(conn, []byte("OK")); err != nil {
			t.Error(err)
			return
		}
		// Keep the connection open until the page receives the reply.
		_, _, _ = wsutil.ReadClientData(conn)
	}))
	defer socket.Close()
	page := htmlServer(fmt.Sprintf(`<body><p id="api"></p><p id="socket"></p><script>
 fetch(%q).then(r=>r.text()).then(text=>api.textContent=text);
 const client = new WebSocket(%q);
 client.onopen = () => client.send("ready");
 client.onerror = () => socket.textContent="error";
 client.onmessage = e => { socket.textContent=e.data; client.close() };
 </script></body>`, api.URL, "ws"+strings.TrimPrefix(socket.URL, "http")))
	defer page.Close()
	b := open(t, Options{})
	p, err := b.LoadWaitFor(t.Context(), page.URL, 10*time.Second, 0, "#api:not(:empty) + #socket:not(:empty)")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.HTML, `id="api">OK`) || !strings.Contains(p.HTML, `id="socket">OK`) {
		t.Fatal("missing loopback response")
	}
}
