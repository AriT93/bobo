package firefox

import (
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// trust makes Firefox accept the test servers' certificate in this profile.
func trust(t *testing.T, dir string, servers ...*httptest.Server) {
	t.Helper()
	var list strings.Builder
	for _, s := range servers {
		var hex []string
		for _, b := range sha256.Sum256(s.Certificate().Raw) {
			hex = append(hex, fmt.Sprintf("%02X", b))
		}
		fmt.Fprintf(&list, "%s:\tOID.2.16.840.1.101.3.4.2.1\t%s\t\n", s.Listener.Addr(), strings.Join(hex, ":"))
	}
	if err := os.WriteFile(filepath.Join(dir, "cert_override.txt"), []byte(list.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

// Firefox opens dialogs that BiDi does not report. None may stall a load,
// and a form from a secure page to plain HTTP fails as it does in Chrome.
func TestSilentDialogs(t *testing.T) {
	var mu sync.Mutex
	var got []string
	var secure, plain, public string
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" || r.URL.Path == "/done" {
			mu.Lock()
			got = append(got, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/html")
		q := r.URL.Query()
		form := fmt.Sprintf(`<form method="%s" action="%s"><input name="a" value="b"><button>Go</button></form>`, q.Get("m"), q.Get("u"))
		switch r.URL.Path {
		case "/form":
			fmt.Fprint(w, form)
		case "/submit":
			fmt.Fprint(w, form, `<script>onload=()=>document.forms[0].submit()</script>`)
		case "/redirect":
			http.Redirect(w, r, q.Get("u"), http.StatusTemporaryRedirect)
		case "/reload":
			if r.Method == "GET" {
				fmt.Fprint(w, `<form method="post"></form><script>onload=()=>document.forms[0].submit()</script>`)
			} else {
				fmt.Fprint(w, `<p>posted</p><script>setTimeout(()=>location.reload(),100)</script>`)
			}
		case "/print":
			fmt.Fprint(w, `<p>print</p><script>window.print()</script>`)
		default:
			fmt.Fprint(w, "<p>done</p>")
		}
	}
	s := httptest.NewTLSServer(http.HandlerFunc(handler))
	defer s.Close()
	certs := httptest.NewUnstartedServer(http.HandlerFunc(handler))
	certs.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	certs.StartTLS()
	defer certs.Close()
	p := httptest.NewServer(http.HandlerFunc(handler))
	defer p.Close()
	secure, plain = s.URL, p.URL
	public = strings.Replace(plain, "127.0.0.1", "public.example", 1)
	dir := publicProfile(t, plain)
	trust(t, dir, s, certs)
	root := openTest(t, engine.Options{AllowHeavyResources: true, ProfileDir: dir})
	load := func(t *testing.T, url string) (*engine.Page, error) {
		t.Helper()
		mu.Lock()
		got = nil
		mu.Unlock()
		return root.LoadWaitFor(t.Context(), url, 30*time.Second, 500*time.Millisecond, "")
	}
	sent := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(got, ", ")
	}
	form := func(from, page, method, to string) string {
		return from + page + "?m=" + method + "&u=" + to
	}
	for _, tc := range []struct {
		name, url, sent string
		refused         bool
	}{
		{"secure POST", form(secure, "/submit", "post", public+"/done"), "", true},
		{"secure GET", form(secure, "/submit", "get", public+"/done"), "", true},
		{"secure redirected POST", form(secure, "/submit", "post", secure+"/redirect?u="+public+"/done"), "POST /redirect", true},
		{"secure to loopback", form(secure, "/submit", "post", plain+"/done"), "POST /done", false},
		{"loopback to public", form(plain, "/submit", "post", public+"/done"), "POST /done", false},
		{"client certificate", certs.URL + "/", "", false},
		{"repost", plain + "/reload", "POST /reload", false},
		{"print", plain + "/print", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, tc.url)
			// The form is submitted on load and may still be on its way.
			if err == nil && (tc.refused || tc.sent != "") {
				deadline := time.Now().Add(20 * time.Second)
				for sent() != tc.sent && time.Now().Before(deadline) {
					time.Sleep(50 * time.Millisecond)
				}
				if tc.refused {
					_, err = root.Snapshot(t.Context(), 30*time.Second, 500*time.Millisecond)
				}
			}
			if refused := err == errInsecureForm; refused != tc.refused || err != nil && !refused {
				t.Fatalf("error %v, want refused %v", err, tc.refused)
			}
			if s := sent(); s != tc.sent {
				t.Fatalf("server got %q, want %q", s, tc.sent)
			}
			// The tab still works.
			if _, err := load(t, plain+"/next"); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, method := range []string{"get", "post"} {
		t.Run("submit by user "+method, func(t *testing.T) {
			if _, err := load(t, form(secure, "/form", method, public+"/done")); err != nil {
				t.Fatal(err)
			}
			fields, err := root.(engine.Forms).FormFields(t.Context())
			if err != nil || len(fields) == 0 {
				t.Fatal(err, fields)
			}
			if err := root.(engine.Forms).Submit(t.Context(), fields[0].Origin, fields[0]); err != nil {
				t.Fatal(err)
			}
			if _, err := root.Snapshot(t.Context(), 30*time.Second, 500*time.Millisecond); err != errInsecureForm {
				t.Fatal(err)
			}
			if s := sent(); s != "" {
				t.Fatal("sent", s)
			}
		})
	}
}
