package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/ui"
)

func TestChromeTabOptions(t *testing.T) {
	for _, tc := range []struct {
		name, engine, login, want string
	}{
		{"the binary of another engine", "/usr/bin/firefox", "", ""},
		{"the browser of the bobo engine", "", "/opt/chrome", "/opt/chrome"},
		{"Firefox for sign-ins", "", "/opt/Firefox/firefox-bin", ""},
	} {
		got := chromeTabOptions(engine.Options{ExecPath: tc.engine, LoginBrowser: tc.login, ProfileDir: "/profile", UserAgent: "bobo", NoSandbox: true})
		if got.ExecPath != tc.want || got.ProfileDir != "" || got.UserAgent != "" || !got.NoSandbox {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestChromeTabsMissingBrowser(t *testing.T) {
	o := &chromeTabs{opts: engine.Options{ExecPath: "/no-such-chrome-binary"}}
	defer o.Close()
	if _, err := o.Open(2, time.Second, 0); err == nil {
		t.Fatal("missing Chrome started a tab")
	}
	if o.host != nil || o.count != 0 {
		t.Fatalf("missing Chrome left owner active: host=%v count=%d", o.host, o.count)
	}
}

func TestChromeTabsShareProcessButNotSourceCookies(t *testing.T) {
	path := browser.FindChrome()
	if path == "" {
		t.Skip("Chrome or Chromium is not installed")
	}
	var mu sync.Mutex
	var sourceCookie, cookieOnHandoff string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			http.SetCookie(w, &http.Cookie{Name: "source", Value: "secret", Path: "/"})
		case "/handoff":
			mu.Lock()
			cookieOnHandoff = r.Header.Get("Cookie")
			mu.Unlock()
		case "/source-check":
			mu.Lock()
			sourceCookie = r.Header.Get("Cookie")
			mu.Unlock()
		}
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	}))
	defer srv.Close()
	opts := engine.Options{ExecPath: path, NoSandbox: os.Getuid() == 0}
	source, err := browser.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	ctx := context.Background()
	if _, err := source.LoadWaitFor(ctx, srv.URL+"/set", 10*time.Second, 100*time.Millisecond, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := source.LoadWaitFor(ctx, srv.URL+"/source-check", 10*time.Second, 100*time.Millisecond, ""); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotSourceCookie := sourceCookie
	mu.Unlock()
	if gotSourceCookie != "source=secret" {
		t.Fatalf("source session did not keep its own cookie: %q", gotSourceCookie)
	}
	o := &chromeTabs{opts: opts}
	defer o.Close()
	first, err := o.Open(2, 10*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	firstHost := o.host
	if _, err := first.Load(ctx, srv.URL+"/handoff"); err != nil {
		t.Fatal(err)
	}
	second, err := o.Open(3, 10*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if o.host != firstHost || o.count != 2 {
		t.Fatalf("Chrome tabs did not share one process: count=%d", o.count)
	}
	mu.Lock()
	gotHandoffCookie := cookieOnHandoff
	mu.Unlock()
	if gotHandoffCookie != "" {
		t.Fatalf("source cookie crossed into Chrome handoff: %q", gotHandoffCookie)
	}
	first.(ui.SessionLoader).Close()
	if o.host == nil || o.count != 1 {
		t.Fatalf("first close stopped the shared process: count=%d", o.count)
	}
	second.(ui.SessionLoader).Close()
	if o.host != nil || o.count != 0 {
		t.Fatalf("last close left Chrome running: count=%d", o.count)
	}
}
