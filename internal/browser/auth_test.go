package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
)

const authUser, authPass = "alice", "FAKE-PW-do-not-leak"

func authServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != authUser || p != authPass {
			w.Header().Set("WWW-Authenticate", `Basic realm="vault"`)
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("<html><title>denied</title><body>denied</body></html>"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html><title>secret page</title><body><p>welcome behind the wall</p></body></html>"))
	}))
}

type authCalls struct {
	mu    sync.Mutex
	calls []AuthChallenge
}

func (a *authCalls) n() int { a.mu.Lock(); defer a.mu.Unlock(); return len(a.calls) }

func (a *authCalls) handler(answers ...AuthResponse) AuthHandler {
	return func(_ context.Context, c AuthChallenge) AuthResponse {
		a.mu.Lock()
		defer a.mu.Unlock()
		i := min(len(a.calls), len(answers)-1)
		a.calls = append(a.calls, c)
		return answers[i]
	}
}

func TestBasicAuthProvidedCredentialsLoadPage(t *testing.T) {
	srv := authServer()
	defer srv.Close()
	b := newTestBrowser(t)
	var ac authCalls
	if err := b.SetAuthHandler(ac.handler(AuthResponse{Username: authUser, Password: authPass})); err != nil {
		t.Fatal(err)
	}
	p, err := b.Load(context.Background(), srv.URL, 20*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "secret page" || !strings.Contains(p.HTML, "welcome behind the wall") {
		t.Fatalf("page not loaded behind auth: title=%q", p.Title)
	}
	c := ac.calls[0]
	if c.Realm != "vault" || c.Scheme != "basic" || c.Origin != srv.URL || c.Retry || c.Proxy {
		t.Errorf("challenge = %+v, want realm vault, scheme basic, origin %s", c, srv.URL)
	}

	// Cached per origin: a second page on the same origin does not prompt.
	if _, err := b.Load(context.Background(), srv.URL+"/other", 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if ac.n() != 1 {
		t.Errorf("handler called %d times, want 1 (cached per origin)", ac.n())
	}
}

func TestBasicAuthCancelShowsChallengePage(t *testing.T) {
	srv := authServer()
	defer srv.Close()
	b := newTestBrowser(t)
	var ac authCalls
	if err := b.SetAuthHandler(ac.handler(AuthResponse{Cancel: true})); err != nil {
		t.Fatal(err)
	}
	p, err := b.Load(context.Background(), srv.URL, 20*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title == "secret page" {
		t.Fatal("cancelled auth still reached the protected page")
	}
}

// Wrong credentials must not loop: the handler is asked again with Retry set,
// the bad answer is not cached, and a good one then succeeds.
func TestBasicAuthRejectedCredentialsRetry(t *testing.T) {
	srv := authServer()
	defer srv.Close()
	b := newTestBrowser(t)
	var ac authCalls
	err := b.SetAuthHandler(ac.handler(
		AuthResponse{Username: authUser, Password: "wrong"},
		AuthResponse{Username: authUser, Password: authPass}))
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.Load(context.Background(), srv.URL, 20*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "secret page" {
		t.Fatalf("title %q after retry", p.Title)
	}
	if ac.n() != 2 || ac.calls[0].Retry || !ac.calls[1].Retry {
		t.Errorf("calls = %+v, want a fresh ask then a Retry ask", ac.calls)
	}
}

// Time at the prompt must not count against the load timeout.
func TestBasicAuthPromptDoesNotConsumeTimeout(t *testing.T) {
	srv := authServer()
	defer srv.Close()
	b := newTestBrowser(t)
	err := b.SetAuthHandler(func(context.Context, AuthChallenge) AuthResponse {
		time.Sleep(2500 * time.Millisecond) // user typing
		return AuthResponse{Username: authUser, Password: authPass}
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.Load(context.Background(), srv.URL, 2*time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "secret page" {
		t.Fatalf("title %q: timeout fired while the prompt was open", p.Title)
	}
}

func TestBasicAuthPasswordNotLogged(t *testing.T) {
	srv := authServer()
	defer srv.Close()
	probe := newTestBrowser(t)
	probe.Close()
	path := FindChrome()
	if path == "" {
		path = "/usr/bin/google-chrome"
	}
	logs := &lockedBuf{}
	b, err := New(Options{ExecPath: path, NoSandbox: os.Getuid() == 0, Log: logs})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var ac authCalls
	if err := b.SetAuthHandler(ac.handler(AuthResponse{Username: authUser, Password: authPass})); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Load(context.Background(), srv.URL, 20*time.Second, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), authPass) {
		t.Error("password reached the diagnostics log")
	}
}

// A page on origin A that embeds resources from origin B demanding basic
// auth must not be able to raise a prompt: the challenge is cancelled, the
// handler is never asked, and the block is reported (#28).
func TestBasicAuthCrossOriginSubresourcesAreBlocked(t *testing.T) {
	var mu sync.Mutex
	var gotCreds bool
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hits++
		if _, _, ok := r.BasicAuth(); ok {
			gotCreds = true
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Your bank"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer other.Close()
	top := htmlServer(`<html><title>top</title><body><p>top page text</p>
<img src="` + other.URL + `/a.png"><script src="` + other.URL + `/a.js"></script>
<iframe src="` + other.URL + `/frame"></iframe></body></html>`)
	defer top.Close()

	b := newTestBrowser(t)
	var ac authCalls
	var bmu sync.Mutex
	var blocked []AuthChallenge
	b.OnAuthBlocked(func(c AuthChallenge) { bmu.Lock(); blocked = append(blocked, c); bmu.Unlock() })
	if err := b.SetAuthHandler(ac.handler(AuthResponse{Username: authUser, Password: authPass})); err != nil {
		t.Fatal(err)
	}
	p, err := b.Load(context.Background(), top.URL, 20*time.Second, 500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "top" {
		t.Fatalf("title %q", p.Title)
	}
	if ac.n() != 0 {
		t.Fatalf("handler asked %d time(s) for cross-origin subresources: %+v", ac.n(), ac.calls)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits == 0 {
		t.Skip("embedded resources were never requested")
	}
	if gotCreds {
		t.Error("credentials were sent to the cross-origin server")
	}
	bmu.Lock()
	defer bmu.Unlock()
	if len(blocked) == 0 || blocked[0].Origin != other.URL || blocked[0].Realm != "Your bank" {
		t.Errorf("block not reported: %+v", blocked)
	}
}

func TestMayPromptOnlyMainFrameDocumentOfChallengerOrigin(t *testing.T) {
	b := newNavBrowser()
	b.tab = context.Background() // no target: frame check is skipped
	mk := func(rt network.ResourceType, url string) *fetch.EventAuthRequired {
		return &fetch.EventAuthRequired{ResourceType: rt, Request: &network.Request{URL: url}}
	}
	c := AuthChallenge{Origin: "https://Wall.test:443"}
	if !b.mayPrompt(mk(network.ResourceTypeDocument, "https://wall.test/x"), c) {
		t.Error("main document of the challenger refused")
	}
	for name, e := range map[string]*fetch.EventAuthRequired{
		"image":        mk(network.ResourceTypeImage, "https://wall.test/x.png"),
		"script":       mk(network.ResourceTypeScript, "https://wall.test/x.js"),
		"other origin": mk(network.ResourceTypeDocument, "https://evil.test/x"),
	} {
		if b.mayPrompt(e, c) {
			t.Errorf("%s challenge allowed", name)
		}
	}
}
