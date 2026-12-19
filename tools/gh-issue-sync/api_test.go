package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentialsAndUntrustedResponses(t *testing.T) {
	var unintended atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unintended.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer other.Close()
	for _, tc := range []struct {
		name    string
		failure func(http.ResponseWriter, *http.Request)
	}{
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/"+testFJToken, http.StatusTemporaryRedirect)
		}},
		{"HTTP error", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, testFJToken, http.StatusForbidden)
		}},
		{"invalid JSON", func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, testFJToken)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newMirror(t)
			host := httptest.NewServer(http.HandlerFunc(tc.failure))
			defer host.Close()
			out, err := f.run("-forgejo-host", host.URL)
			if err == nil {
				t.Fatal("expected error")
			}
			for _, secret := range []string{testGHToken, testFJToken} {
				if strings.Contains(out, secret) || strings.Contains(err.Error(), secret) {
					t.Error("diagnostic contains a token")
				}
			}
		})
	}
	if unintended.Load() != 0 {
		t.Error("an API redirect was followed")
	}
}

func TestGitHubRateLimit(t *testing.T) {
	t.Run("Retry-After", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if requests.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			writeJSON(w, []issue{{Number: 1}})
		}))
		defer server.Close()
		a, err := newAPI("GitHub", server.URL, "owner/repo", testGHToken)
		if err != nil {
			t.Fatal(err)
		}
		got, err := list[issue](t.Context(), a, a.repo+"/issues", nil)
		if err != nil || len(got) != 1 || requests.Load() != 2 {
			t.Fatalf("expected one successful retry, got %d requests and error %v", requests.Load(), err)
		}
	})
	t.Run("remaining exhausted on successful page", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", fmt.Sprint(time.Now().Add(time.Hour).Unix()))
			w.Header().Set("Link", "<?page=2>; rel=\"next\"")
			writeJSON(w, []issue{{Number: 1}})
		}))
		defer server.Close()
		a, err := newAPI("GitHub", server.URL, "owner/repo", testGHToken)
		if err != nil {
			t.Fatal(err)
		}
		_, err = list[issue](t.Context(), a, a.repo+"/issues", nil)
		if err == nil || !strings.Contains(err.Error(), "rate-limited until") || requests.Load() != 1 {
			t.Fatalf("expected pagination to stop before the next request, got %d requests and error %v", requests.Load(), err)
		}
	})
}
