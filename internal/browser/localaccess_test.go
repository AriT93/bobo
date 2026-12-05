package browser

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"git.turetzky.org/ari/bobo/internal/idptest"
)

// newLNABrowser starts Chromium with the probe page's port treated as a
// public address, so its requests to 127.0.0.1 need the local network
// permission, as an Okta page's requests to Okta Verify do.
func newLNABrowser(t *testing.T, pageURL string, allow []string) (*Browser, *eventLog) {
	t.Helper()
	path := FindChrome()
	if path == "" {
		t.Skip("no Chrome/Chromium available")
	}
	port := pageURL[strings.LastIndex(pageURL, ":")+1:]
	log := &eventLog{}
	b, err := New(Options{ExecPath: path, NoSandbox: os.Getuid() == 0, OnEvent: log.add, LocalAccess: allow,
		extraFlags: []chromedp.ExecAllocatorOption{chromedp.Flag("ip-address-space-overrides", "127.0.0.1:"+port+"=public")}})
	if err != nil {
		t.Skipf("cannot start Chrome: %v", err)
	}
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
	if e.URL != normOrigin(page.URL) {
		t.Fatalf("reported %q, want %q", e.URL, normOrigin(page.URL))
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
	b, _ := newEventBrowser(t)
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

func TestOriginPatterns(t *testing.T) {
	for _, c := range []struct {
		pattern, origin string
		want            bool
	}{
		{"https://*.okta.com", "https://acme.okta.com", true},
		{"https://*.okta.com", "https://a.b.okta.com", true},
		{"https://*.okta.com", "https://okta.com", false},
		{"https://*.okta.com", "https://evilokta.com", false},
		{"https://*.okta.com", "http://acme.okta.com", false},
		{"https://*.okta.com", "https://acme.okta.com:8443", false},
		{"https://login.example.com", "https://login.example.com:443", true},
		{"https://login.example.com", "https://x.login.example.com", false},
		{"http://127.0.0.1:9000", "http://127.0.0.1:9000", true},
	} {
		if got := MatchOrigin(c.pattern, c.origin); got != c.want {
			t.Errorf("MatchOrigin(%q, %q) = %v", c.pattern, c.origin, got)
		}
	}
	for p, ok := range map[string]bool{
		"https://*.okta.com": true, "https://sso.example.com": true, "http://localhost:8080": true,
		"okta.com": false, "https://okta.com/path": false, "ftp://x.com": false, "https://*": false, "https://a.*.com": false,
	} {
		if err := ValidOriginPattern(p); (err == nil) != ok {
			t.Errorf("ValidOriginPattern(%q) = %v", p, err)
		}
	}
}
