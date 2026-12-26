package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/archive"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/warm"
)

// startDaemon runs an in-process daemon on a short socket path and points
// XDG_RUNTIME_DIR at it. It returns a stop function.
func startDaemon(t *testing.T) (stop func()) {
	return startDaemonWithArchive(t, archive.Client{})
}

func startDaemonWithArchive(t *testing.T, archives archive.Client) func() {
	t.Helper()
	chrome := dumpChrome(t)
	host, err := engines[0].Start(engine.Options{ExecPath: chrome, NoSandbox: os.Getuid() == 0})
	if err != nil {
		t.Fatal(err)
	}
	stop := startDumpHandler(t, warmHandler("chrome", host, archives))
	return sync.OnceFunc(func() {
		stop()
		host.Close()
	})
}

// startDumpHandler serves handler on a private socket and returns once the
// daemon reports ready.
func startDumpHandler(t *testing.T, handler warm.Handler) (stop func()) {
	t.Helper()
	rt, err := os.MkdirTemp("/tmp", "bw")
	if err != nil {
		t.Fatal(err)
	}
	removeDir := sync.OnceFunc(func() { os.RemoveAll(rt) })
	t.Cleanup(removeDir)
	t.Setenv("XDG_RUNTIME_DIR", rt)
	dir, err := warm.Dir()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan struct{}), make(chan struct{})
	var serveErr error
	go func() {
		defer close(done)
		serveErr = warm.Serve(ctx, warm.Config{
			Dir: dir, Idle: time.Minute, Handler: handler,
			Ready: func(string) { close(ready) },
		})
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		<-done
		removeDir()
	})
	t.Cleanup(stop)
	select {
	case <-ready:
	case <-done:
		t.Fatalf("daemon exited before ready: %v", serveErr)
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not become ready")
	}
	return stop
}

// dumpBoth runs bobo with args and returns stdout, stderr and the error.
func dumpBoth(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	base := []string{"-dump", "-settle", "100ms", "-chrome", dumpChrome(t)}
	if os.Getuid() == 0 {
		base = append(base, "-no-sandbox")
	}
	return runCapture(t, append(base, args...)...)
}

var timingRE = regexp.MustCompile(`"fetched_at":"[^"]+"|"elapsed_ms":\d+|\b\d+(\.\d+)?m?s\b`)

func norm(s string) string { return timingRE.ReplaceAllString(s, "T") }

func TestWarmDumpMatchesPrivateBrowser(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, redditChallenge)
	}))
	defer bot.Close()
	stop := startDaemon(t)
	defer stop()
	cases := [][]string{
		{srv.URL + "/one"},
		{"-center", "-width", "52", srv.URL + "/one"},
		{"-json", bot.URL},
		{bot.URL},
		{"-json", srv.URL + "/one", bot.URL, srv.URL + "/two"},
		{srv.URL + "/one", bot.URL},
		{"-json", srv.URL + "/two"},
		{"-links", "-page", srv.URL + "/three"},
		{"-format", "md", srv.URL + "/one"},
		{"-format", "md", "-max-chars", "18", "-offset", "4", srv.URL + "/one", srv.URL + "/two"},
		{"-json", "-max-chars", "18", "-offset", "4", srv.URL + "/one"},
		{"-max-chars", "18", "-offset", "4", srv.URL + "/one"},
		{"-links-only", srv.URL + "/one"},
		{"-select", "p", srv.URL + "/one"},
		{srv.URL + "/one", srv.URL + "/two"},
		{"-json", srv.URL + "/one", deadURL(t), srv.URL + "/empty"},
		{srv.URL + "/empty"},
		{"-select", "h9", srv.URL + "/one"},
		{"-wait-for", "p[", srv.URL + "/one"},
	}
	for _, c := range cases {
		// See TestWarmControlsMatchPrivate: settled must not depend on load.
		c = append([]string{"-settle", "2s"}, c...)
		wOut, wErr, wE := dumpBoth(t, c...)
		pOut, pErr, pE := dumpBoth(t, append([]string{"-no-serve"}, c...)...)
		if norm(wOut) != norm(pOut) || norm(wErr) != norm(pErr) || exitCode(wE) != exitCode(pE) || (wE == nil) != (pE == nil) {
			t.Errorf("%v differs\nwarm: %q %q %v\nprivate: %q %q %v", c, wOut, wErr, wE, pOut, pErr, pE)
		}
		if wE != nil && pE != nil && wE.Error() != pE.Error() {
			t.Errorf("%v error text: %q vs %q", c, wE, pE)
		}
	}
}

func TestWarmDocumentDumpsMatchPrivate(t *testing.T) {
	// Local documents go through the real socket and daemon handler without
	// needing a Chromium process.
	var calls atomic.Int32
	handle := warmHandler("chrome", nil, archive.Client{})
	stop := startDumpHandler(t, func(ctx context.Context, req warm.Request) warm.Response {
		calls.Add(1)
		return handle(ctx, req)
	})
	defer stop()

	for _, fixture := range []string{"sample.md", "vault/sample.org"} {
		path := filepath.Join(repoRoot, "internal", "docs", "testdata", fixture)
		for _, flags := range [][]string{
			{"-width", "40", "-links", "-colors", "truecolor"},
			{"-width", "80", "-json"},
			{"-width", "120", "-format", "md"},
			{"-width", "80", "-page"},
		} {
			args := append([]string{"-dump", "-config", "none"}, flags...)
			args = append(args, path)
			wOut, wErr, warmErr := runCapture(t, args...)
			pOut, pErr, privateErr := runCapture(t, append([]string{"-no-serve"}, args...)...)
			if warmErr != nil || privateErr != nil || norm(wOut) != norm(pOut) || norm(wErr) != norm(pErr) || strings.ContainsRune(wOut, '\x1b') {
				t.Errorf("%s %v: warm/private mismatch\nwarm: %q %q %v\nprivate: %q %q %v", fixture, flags, wOut, wErr, warmErr, pOut, pErr, privateErr)
			}
		}
	}
	if got := calls.Load(); got != 8 {
		t.Errorf("daemon handled %d/8 requests", got)
	}
}

// The daemon must really be the one answering: stopped, the same call still
// works through a private browser.
func TestWarmDumpUsesDaemonAndFallsBack(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	stop := startDaemon(t)
	// A request only the daemon can answer without -chrome: pass a bogus
	// -chrome so a private browser would fail.
	out, _, err := dumpBoth(t, "-chrome", "/nonexistent/chrome", srv.URL+"/one")
	if err != nil || !strings.Contains(out, "Page one") {
		t.Fatalf("daemon did not serve: %v %q", err, out)
	}
	stop()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	out, _, err = dumpBoth(t, srv.URL+"/one")
	if err != nil || !strings.Contains(out, "Page one") {
		t.Fatalf("fallback failed: %v %q", err, out)
	}
}

func cookieServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "SECRET1", Path: "/"})
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><title>set</title><body><p>cookie set here, enough body text to count</p><script>localStorage.setItem("k","v")</script></body></html>`)
	})
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		c := "none"
		if ck, err := r.Cookie("sid"); err == nil {
			c = ck.Value
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><title>show</title><body><p>server saw cookie `+c+`</p><p id=ls></p><script>document.getElementById("ls").textContent="storage "+(localStorage.getItem("k")||"empty")+" jscookie "+(document.cookie||"empty")</script></body></html>`)
	})
	return httptest.NewServer(mux)
}

func TestWarmCookiesAndStorageNotShared(t *testing.T) {
	srv := cookieServer()
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()
	if _, _, err := dumpBoth(t, srv.URL+"/set"); err != nil {
		t.Fatal(err)
	}
	out, _, err := dumpBoth(t, srv.URL+"/show")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "server saw cookie none") || !strings.Contains(out, "storage empty jscookie empty") {
		t.Fatalf("state leaked between daemon calls:\n%s", out)
	}
	if strings.Contains(out, "SECRET1") {
		t.Fatalf("cookie leaked:\n%s", out)
	}
}

func TestWarmCredentialsPerRequestOnly(t *testing.T) {
	srv := authPage()
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	out, _, err := dumpBoth(t, srv.URL)
	if err != nil || !strings.Contains(out, "secret paragraph") {
		t.Fatalf("daemon dump with credentials: %v\n%s", err, out)
	}
	// The next call has no credentials in its environment. The daemon
	// must not remember the earlier ones, and the browser context is new.
	unsetEnv(t)
	out, _, err = dumpBoth(t, srv.URL)
	if err == nil || exitCode(err) != 3 || strings.Contains(out, "secret paragraph") || !strings.Contains(err.Error(), "BOBO_AUTH_USER") {
		t.Fatalf("credentials survived across requests: %v\n%s", err, out)
	}
	// Credentials are never sent for another origin.
	other := authPage()
	defer other.Close()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer redir.Close()
	_, _, err = dumpBoth(t, redir.URL)
	if err == nil || exitCode(err) != 3 || !strings.Contains(err.Error(), "refusing to send") {
		t.Fatalf("credentials went to another origin: %v", err)
	}
}

// The parity test above reads stdout through the test process, and the
// in-process daemon writes to that same stdout. This test reads the daemon's
// Response instead, which is the only thing the client replays.
func TestWarmBotCheckResponseMatchesPrivate(t *testing.T) {
	srv := batchServer()
	defer srv.Close()
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, redditChallenge)
	}))
	defer bot.Close()
	host, err := engines[0].Start(engine.Options{ExecPath: dumpChrome(t), NoSandbox: os.Getuid() == 0})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	handler := warmHandler("chrome", host, archive.Client{})
	base := warm.Request{Width: 80, Timeout: 10 * time.Second, Settle: 100 * time.Millisecond}
	cases := []struct {
		name string
		args []string
		req  warm.Request
	}{
		{"json", []string{"-json", bot.URL}, warm.Request{URLs: []string{bot.URL}, JSON: true}},
		{"plain", []string{bot.URL}, warm.Request{URLs: []string{bot.URL}}},
		{"batch json", []string{"-json", srv.URL + "/one", bot.URL, srv.URL + "/two"},
			warm.Request{URLs: []string{srv.URL + "/one", bot.URL, srv.URL + "/two"}, Batch: true, JSON: true}},
	}
	for _, c := range cases {
		req := base
		req.URLs, req.Batch, req.JSON = c.req.URLs, c.req.Batch, c.req.JSON
		resp := handler(context.Background(), req)
		pOut, pErr, pE := dumpBoth(t, append([]string{"-no-serve"}, c.args...)...)
		if resp.ExitCode != exitCode(pE) {
			t.Errorf("%s: daemon exit %d, private %d (%v)", c.name, resp.ExitCode, exitCode(pE), pE)
		}
		if norm(string(resp.Stdout)) != norm(pOut) {
			t.Errorf("%s: daemon stdout %q, private %q", c.name, resp.Stdout, pOut)
		}
		if norm(string(resp.Stderr)) != norm(pErr) {
			t.Errorf("%s: daemon stderr %q, private %q", c.name, resp.Stderr, pErr)
		}
	}
}

func TestWarmDumpPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<head><link rel="next" href="/two"><style>.hide {display: none}</style></head>
			<body><p>Selected content.</p><nav><a class="hide" href="/hidden">Previous</a>
			<a href="/zero"><span class="hide">Go to the </span>Previous</a></nav></body>`)
	}))
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()

	args := []string{"-json", "-select", "p", srv.URL + "/one"}
	warmArgs := append([]string{"-chrome", "/missing/chrome"}, args...)
	// dumpBoth sets a valid -chrome before these args. The later override
	// requires a warm response, since a private browser would fail to start.
	warmOut, stderr, err := dumpBoth(t, warmArgs...)
	if err != nil {
		t.Fatalf("warm dump: %v (%s)", err, stderr)
	}
	privateOut, stderr, err := dumpBoth(t, append([]string{"-no-serve"}, args...)...)
	if err != nil {
		t.Fatalf("private dump: %v (%s)", err, stderr)
	}
	if norm(warmOut) != norm(privateOut) {
		t.Fatalf("warm dump differs: %s\nprivate dump: %s", warmOut, privateOut)
	}
	row := jsonLines(t, warmOut)[0]
	if row["next_url"] != srv.URL+"/two" || row["prev_url"] != srv.URL+"/zero" {
		t.Fatalf("missing pagination: %s", warmOut)
	}
}

// Feeds and the canonical URL come from the page, so the daemon must
// report them exactly as a private browser does.
func TestWarmDumpFeeds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<head><link rel="canonical" href="/canon">
			<link rel="alternate" type="application/atom+xml" title="Atom" href="feed.atom"></head>
			<body><p>Feed page.</p></body>`)
	}))
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()

	args := []string{"-json", srv.URL + "/dir/page"}
	warmOut, stderr, err := dumpBoth(t, append([]string{"-chrome", "/missing/chrome"}, args...)...)
	if err != nil {
		t.Fatalf("warm dump: %v (%s)", err, stderr)
	}
	privateOut, stderr, err := dumpBoth(t, append([]string{"-no-serve"}, args...)...)
	if err != nil {
		t.Fatalf("private dump: %v (%s)", err, stderr)
	}
	if norm(warmOut) != norm(privateOut) {
		t.Fatalf("warm dump differs: %s\nprivate dump: %s", warmOut, privateOut)
	}
	want := `"canonical_url":"` + srv.URL + `/canon","feeds":[{"url":"` + srv.URL + `/dir/feed.atom","title":"Atom","type":"application/atom+xml"}]`
	if !strings.Contains(warmOut, want) {
		t.Fatalf("missing feeds: %s", warmOut)
	}
}
