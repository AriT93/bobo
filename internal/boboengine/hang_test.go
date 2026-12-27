package boboengine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

func helper(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bobo-engine")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version=test", "-o", path, "../../cmd/bobo-engine")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return path
}

// TestSilentServer checks that a server that never answers cannot block a
// session, and that subresources use a known login without a prompt.
func TestSilentServer(t *testing.T) {
	path := helper(t)
	stop := make(chan struct{})
	hung := make(chan struct{}, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/hang":
			hung <- struct{}{}
			select {
			case <-stop:
			case <-r.Context().Done():
			}
		case "/form":
			fmt.Fprint(w, `<form action="/hang"><input name="q"><button>Go</button></form>`)
		case "/later":
			fmt.Fprint(w, `<script>setTimeout(() => { location = "/hang" }, 5000)</script>`)
		case "/script":
			fmt.Fprint(w, `<script src="/hang"></script>`)
		case "/accept":
			fmt.Fprint(w, `<script src="/accept.js"></script>`)
		case "/accept.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprintf(w, "document.title = %q", r.Header.Get("Accept"))
		case "/open":
			fmt.Fprint(w, `<title>open</title><script src="/secret.js"></script>`)
		case "/secret", "/secret.js":
			if u, p, _ := r.BasicAuth(); u != "user" || p != "password" {
				w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.URL.Path == "/secret" {
				fmt.Fprint(w, `<script src="/secret.js"></script>`)
				return
			}
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `document.title = "secret"`)
		}
	}))
	t.Cleanup(func() { close(stop); srv.Close() })
	var prompts atomic.Int32
	s, err := open("test", engine.Options{ExecPath: path, NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1",
		Auth: func(context.Context, engine.AuthChallenge) engine.AuthResponse {
			prompts.Add(1)
			return engine.AuthResponse{Username: "user", Password: "password"}
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ctx := t.Context()
	load := func(path string) *engine.Page {
		t.Helper()
		p, err := s.LoadWaitFor(ctx, srv.URL+path, 30*time.Second, time.Second, "")
		if err != nil {
			t.Fatal(path, err)
		}
		return p
	}
	if p := load("/accept"); p.Title != "*/*" {
		t.Error("a script was asked for as", p.Title)
	}
	if p := load("/open"); p.Title != "open" || prompts.Load() != 0 {
		t.Error("a subresource opened a prompt", p.Title)
	}
	if p := load("/secret"); p.Title != "secret" || prompts.Load() != 1 {
		t.Error("the script did not get the login", p.Title, prompts.Load())
	}
	if _, err := s.LoadWaitFor(ctx, srv.URL+"/script", time.Second, 0, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("wrong timeout error", err)
	}

	load("/form")
	fields, err := s.FormFields(ctx)
	if err != nil || len(fields) == 0 {
		t.Fatal(fields, err)
	}
	short, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := s.Submit(short, fields[0].Origin, fields[0]); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("wrong submit error", err)
	}

	load("/later")
	change, err := s.WaitChange(ctx, time.Now().Add(time.Hour))
	if err != nil || change != engine.Navigated {
		t.Fatal(change, err)
	}
	for len(hung) > 0 {
		<-hung
	}
	go s.Snapshot(ctx, time.Hour, 0)
	<-hung
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Error("Close waits for the server")
	}
}
