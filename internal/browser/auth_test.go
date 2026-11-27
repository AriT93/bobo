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
