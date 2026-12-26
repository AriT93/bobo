package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagedoc"
	"github.com/chromedp/chromedp"
)

func testPanda(t *testing.T, opts Options, fixture bool) engine.Session {
	t.Helper()
	if _, err := exec.LookPath("lightpanda"); err != nil {
		t.Skip("lightpanda not installed")
	}
	var args []string
	if fixture {
		args = append(args, "--block-cidrs", "-127.0.0.1/32")
	}
	s, err := openLightpanda(opts, args...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestLightpandaRefusesAccess(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()
	s := testPanda(t, Options{}, false)
	ctx := context.Background()
	for _, url := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		if _, err := s.LoadWaitFor(ctx, url, 2*time.Second, 100*time.Millisecond, ""); err == nil {
			t.Errorf("allowed %s", url)
		}
	}
	b := s.(lightpandaSession).Session.(*Browser)
	_, err := chromedp.Run(b.tab, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`fetch("%s").catch(()=>{}); new WebSocket("%s"); void 0`, srv.URL, strings.Replace(srv.URL, "http:", "ws:", 1))))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatal("loopback reached")
	}
}

func TestLightpandaIsolation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "fixture", Value: "seen"})
		fmt.Fprintf(w, `<title>fresh</title><script>if(localStorage.getItem("fixture") || %t)document.title="seen"; localStorage.setItem("fixture","yes")</script>`, r.Header.Get("Cookie") != "")
	}))
	defer srv.Close()
	load := func(s engine.Session, want string) {
		t.Helper()
		p, err := s.LoadWaitFor(context.Background(), srv.URL, 5*time.Second, 100*time.Millisecond, "")
		if err != nil {
			t.Fatal(err)
		}
		if !p.CacheExcluded || !s.Private() {
			t.Fatal("session allowed disk caching")
		}
		if p.Title != want {
			t.Fatalf("got %q, want %q", p.Title, want)
		}
	}
	a := testPanda(t, Options{}, true)
	load(a, "fresh")
	load(a, "seen")
	b := testPanda(t, Options{}, true)
	load(b, "fresh")
}

func TestLightpandaAuth(t *testing.T) {
	srv := authServer()
	defer srv.Close()
	var calls authCalls
	s := testPanda(t, Options{Auth: calls.handler(AuthResponse{Username: authUser, Password: authPass})}, true)
	p, err := s.LoadWaitFor(context.Background(), srv.URL, 5*time.Second, 100*time.Millisecond, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.HTTPStatus != 401 || calls.n() != 0 {
		t.Fatal("challenge was answered")
	}
	if _, err := s.LoadWaitFor(context.Background(), strings.Replace(srv.URL, "http://", "http://user@", 1), 5*time.Second, 100*time.Millisecond, ""); err == nil {
		t.Fatal("accepted URL credentials")
	}
}

func TestLightpandaImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("fixture"))
	}))
	defer srv.Close()
	s := testPanda(t, Options{}, true)
	p, err := s.LoadWaitFor(context.Background(), srv.URL, 5*time.Second, 100*time.Millisecond, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Doc.Kind != docs.Image || !strings.Contains(p.HTML, "7 bytes") {
		t.Fatalf("image body: %s", p.HTML)
	}
}

func TestLightpandaPrivateNetwork(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err != nil || !ip.IsPrivate() || ip.To4() == nil {
			continue
		}
		l, err := net.Listen("tcp4", net.JoinHostPort(ip.String(), "0"))
		if err != nil {
			t.Fatal(err)
		}
		var hits atomic.Int32
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
		srv.Listener.Close()
		srv.Listener = l
		srv.Start()
		defer srv.Close()
		s := testPanda(t, Options{}, false)
		if _, err = s.LoadWaitFor(context.Background(), srv.URL, 5*time.Second, 100*time.Millisecond, ""); err == nil || hits.Load() != 0 {
			t.Fatal("private address reached")
		}
		t.Log("blocked private IPv4 listener")
		return
	}
	t.Skip("no private IPv4 interface")
}

func TestLightpandaRedirect(t *testing.T) {
	var hits atomic.Int32
	l, err := net.Listen("tcp4", "127.0.0.2:0")
	if err != nil {
		t.Skipf("no second loopback address (macOS has only one): %v", err)
	}
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	target.Listener.Close()
	target.Listener = l
	target.Start()
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	s := testPanda(t, Options{}, true)
	_, err = s.LoadWaitFor(context.Background(), srv.URL, 5*time.Second, 100*time.Millisecond, "")
	if err == nil {
		t.Fatal("redirect was not blocked")
	}
	if hits.Load() != 0 {
		t.Fatal("redirect reached blocked listener")
	}
}

func TestLightpandaUnsupported(t *testing.T) {
	backend := Lightpanda()
	for _, opts := range []Options{{ProfileDir: t.TempDir()}, {LocalAccess: []string{"https://example.test"}}, {ExecPath: t.TempDir() + "/missing"}} {
		if s, err := backend.Open(opts); err == nil || s != nil {
			t.Fatal("unexpected session")
		}
	}
	s := testPanda(t, Options{}, false)
	if _, ok := s.(engine.SVGRasterizer); ok {
		t.Fatal("exposed SVG rasterization")
	}
	if _, ok := s.(engine.LocalAccess); ok {
		t.Fatal("exposed local grants")
	}
	if _, ok := s.(engine.Forms); ok {
		t.Fatal("exposed form input")
	}
}

func TestLightpandaImageLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		w.Write(bytes.Repeat([]byte{1}, int(docs.MaxSize(docs.Image))+1))
	}))
	defer srv.Close()
	s := testPanda(t, Options{}, true)
	_, err := s.LoadWaitFor(context.Background(), srv.URL, 10*time.Second, 100*time.Millisecond, "")
	if !errors.Is(err, pagedoc.ErrTooLarge) {
		t.Fatalf("oversize image: %v", err)
	}
}

func TestLightpandaCrossOriginAuth(t *testing.T) {
	var hits, credentials atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "" {
			credentials.Add(1)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="fixture"`)
		w.WriteHeader(401)
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<script src="%s"></script><p>fixture</p>`, target.URL)
	}))
	defer srv.Close()
	var calls authCalls
	s := testPanda(t, Options{Auth: calls.handler(AuthResponse{Username: authUser, Password: authPass})}, true)
	if _, err := s.LoadWaitFor(context.Background(), srv.URL, 5*time.Second, 100*time.Millisecond, ""); err != nil {
		t.Fatal(err)
	}
	if hits.Load() == 0 || credentials.Load() != 0 || calls.n() != 0 {
		t.Fatal("cross-origin challenge not refused")
	}
}
