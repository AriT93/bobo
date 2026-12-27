package fetch

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"testing"
)

func TestAuth(t *testing.T) {
	other := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credential leak")
		}
		io.WriteString(w, "ok")
	})
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			if r.URL.Path == "/basic" {
				w.Header().Set("WWW-Authenticate", "Basic realm=\"test\"")
			} else {
				w.Header().Set("WWW-Authenticate", "Digest realm=\"a,b\", nonce=\"nonce\", algorithm=SHA-256, qop=\"auth,auth-int\"")
			}
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/basic" {
			if auth != "Basic dXNlcjpwYXNz" {
				t.Error("basic")
			}
		} else {
			_, p := challenge(auth)
			hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
			expected := hash(hash("user:a,b:pass") + ":nonce:00000001:" + p["cnonce"] + ":auth:" + hash("GET:/digest?q=1"))
			if p["response"] != expected || p["uri"] != "/digest?q=1" || p["nc"] != "00000001" {
				t.Error("digest")
			}
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	})
	c := New(Config{Authenticate: func(_ context.Context, origin, realm, scheme string) (string, string, bool) {
		if origin != s.URL || scheme == "digest" && realm != "a,b" || scheme == "basic" && realm != "test" {
			t.Error("challenge")
		}
		return "user", "pass", true
	}})
	for _, path := range []string{"/basic", "/digest?q=1"} {
		r := Request{URL: parse(t, s.URL+path)}
		if _, body := read(t, c, r); body != "ok" {
			t.Fatal(body)
		}
		r.Credentials = Omit
		if res, _ := read(t, c, r); res.Status != 401 {
			t.Fatal("omit")
		}
	}
}
