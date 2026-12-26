package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/browser"
	"github.com/AriT93/bobo/internal/chrometest"
	"github.com/AriT93/bobo/internal/engine"
)

const dumpUser, dumpPass = "alice", "FAKE-PW-do-not-leak"

func TestDumpAuthHandler(t *testing.T) {
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	d := newDumpAuth("https://example.com/page")
	r := d.handle(context.Background(), engine.AuthChallenge{Origin: "https://EXAMPLE.com:443"})
	if r.Cancel || r.Username != dumpUser || r.Password != dumpPass {
		t.Fatalf("response %+v", r)
	}
	if d.err() != nil {
		t.Fatal(d.err())
	}
	// Another origin never gets the credentials.
	d = newDumpAuth("https://example.com/page")
	if r := d.handle(context.Background(), engine.AuthChallenge{Origin: "https://evil.test"}); !r.Cancel || r.Password != "" {
		t.Fatalf("sent credentials to another origin: %+v", r)
	}
	if exitCode(d.err()) != 3 || strings.Contains(d.err().Error(), dumpPass) {
		t.Fatalf("err %v code %d", d.err(), exitCode(d.err()))
	}
	// Rejected credentials are not resent.
	d = newDumpAuth("https://example.com/")
	if r := d.handle(context.Background(), engine.AuthChallenge{Origin: "https://example.com", Retry: true}); !r.Cancel || exitCode(d.err()) != 3 {
		t.Fatalf("retry: %+v %v", r, d.err())
	}
}

func TestDumpAuthMissingEnv(t *testing.T) {
	unsetEnv(t)
	d := newDumpAuth("https://example.com/")
	r := d.handle(context.Background(), engine.AuthChallenge{Origin: "https://example.com"})
	if !r.Cancel || exitCode(d.err()) != 3 || !strings.Contains(d.err().Error(), "BOBO_AUTH_USER") {
		t.Fatalf("resp %+v err %v", r, d.err())
	}
}

func TestDumpAuthRequiresHTTPSOrExplicitOrigin(t *testing.T) {
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	for _, tc := range []struct {
		name, target string
		approved     []string
		cancel       bool
	}{
		{name: "public HTTP refused", target: "http://example.test/", cancel: true},
		{name: "loopback HTTP allowed", target: "http://127.0.0.1:8000/"},
		{name: "explicit HTTP allowed", target: "http://example.test/", approved: []string{"http://example.test"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDumpAuthWithOrigins(tc.target, tc.approved)
			r := d.handle(context.Background(), engine.AuthChallenge{Origin: originOf(tc.target)})
			if r.Cancel != tc.cancel {
				t.Fatalf("response %+v, want Cancel=%t (err %v)", r, tc.cancel, d.err())
			}
		})
	}
}

func TestDumpAuthBatchOriginNeedsSeparateApproval(t *testing.T) {
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	d := newDumpAuth("https://first.test/")
	d.begin("https://second.test/")
	r := d.handle(context.Background(), engine.AuthChallenge{Origin: "https://second.test"})
	if !r.Cancel || r.Password != "" {
		t.Fatalf("unapproved batch origin received credentials: %+v", r)
	}
	d = newDumpAuthWithOrigins("https://first.test/", []string{"https://second.test"})
	d.begin("https://second.test/")
	r = d.handle(context.Background(), engine.AuthChallenge{Origin: "https://second.test"})
	if r.Cancel || r.Password != dumpPass {
		t.Fatalf("approved batch origin rejected: %+v", r)
	}
}

func authPage() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != dumpUser || p != dumpPass {
			w.Header().Set("WWW-Authenticate", `Basic realm="vault"`)
			http.Error(w, "<html><title>denied</title><body>denied</body></html>", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><title>Behind the wall</title><body><p>secret paragraph reachable only with credentials</p></body></html>")
	}))
}

func dumpChrome(t *testing.T) string {
	t.Helper()
	return chrometest.RequirePath(t, browser.FindChrome)
}

// dump runs bobo -dump and returns stdout and the error.
func dump(t *testing.T, url string) (string, error) {
	t.Helper()
	args := []string{"-dump", "-settle", "100ms", "-chrome", dumpChrome(t), url}
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	if os.Getuid() == 0 {
		args = append([]string{"-no-sandbox"}, args...)
	}
	err := runTest(args)
	w.Close()
	return <-done, err
}

func TestDumpBasicAuthFromEnv(t *testing.T) {
	srv := authPage()
	defer srv.Close()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	out, err := dump(t, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "secret paragraph") {
		t.Fatalf("dump did not reach the protected page:\n%s", out)
	}
}

func TestDumpBasicAuthWithoutEnvExits3(t *testing.T) {
	srv := authPage()
	defer srv.Close()
	unsetEnv(t)
	_, err := dump(t, srv.URL)
	if err == nil || exitCode(err) != 3 || !strings.Contains(err.Error(), "BOBO_AUTH_USER") {
		t.Fatalf("err = %v (code %d), want exit 3 naming BOBO_AUTH_USER", err, exitCode(err))
	}
}

func TestDumpBasicAuthWrongPasswordExits3(t *testing.T) {
	srv := authPage()
	defer srv.Close()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", "wrong")
	_, err := dump(t, srv.URL)
	if err == nil || exitCode(err) != 3 || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("err = %v (code %d)", err, exitCode(err))
	}
}

// unsetEnv removes the auth variables for this test and restores them after.
func unsetEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"BOBO_AUTH_USER", "BOBO_AUTH_PASS"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
}
