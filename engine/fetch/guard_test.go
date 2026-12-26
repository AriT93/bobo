package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	neturl "net/url"
	"testing"
)

// The proxy stands for the public internet: a public IP literal resolves to
// itself and the proxy answers for it.
func TestGuardRedirects(t *testing.T) {
	var reached int
	inner := server(t, func(w http.ResponseWriter, r *http.Request) {
		reached++
		io.WriteString(w, "local")
	})
	outer := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", inner.URL)
		w.WriteHeader(302)
	})
	proxy, err := neturl.Parse(outer.URL)
	if err != nil {
		t.Fatal(err)
	}
	config := Config{Proxy: func(r *http.Request) (*neturl.URL, error) {
		if r.URL.Hostname() == "8.8.8.8" {
			return proxy, nil
		}
		return nil, nil
	}}
	load := func(guard bool) error {
		c := New(config)
		res, err := c.Do(t.Context(), Request{URL: parse(t, "http://8.8.8.8/"), Mode: Navigate, GuardRedirects: guard})
		if err == nil {
			res.Body.Close()
		}
		return err
	}
	if err := load(false); err != nil || reached != 1 {
		t.Fatal(err, reached)
	}
	var local *LocalError
	if err := load(true); !errors.As(err, &local) || !errors.Is(err, ErrBlocked) || local.Origin != "http://8.8.8.8" || reached != 1 {
		t.Fatal(err, reached)
	}
	config.LocalAccess = []string{"http://8.8.8.8"}
	if err := load(true); err != nil || reached != 2 {
		t.Fatal(err, reached)
	}
	// A local server's redirect needs no grant.
	config.LocalAccess = nil
	local2 := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", inner.URL)
		w.WriteHeader(302)
	})
	res, err := New(config).Do(t.Context(), Request{URL: parse(t, local2.URL), Mode: Navigate, GuardRedirects: true})
	if err != nil || reached != 3 {
		t.Fatal(err, reached)
	}
	res.Body.Close()
}

func TestAuthAttempts(t *testing.T) {
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		if _, p, _ := r.BasicAuth(); p != "right" {
			w.Header().Set("WWW-Authenticate", `Basic realm="r"`)
			w.WriteHeader(401)
		}
	})
	var seen []int
	c := New(Config{AuthAttempts: 3, Authenticate: func(ctx context.Context, _, _, _ string) (string, string, bool) {
		n := AuthAttempt(ctx)
		seen = append(seen, n)
		if n == 0 {
			return "u", "wrong", true
		}
		return "u", "right", true
	}})
	res, _ := read(t, c, Request{URL: parse(t, s.URL), Mode: Navigate})
	if res.Status != 200 || len(seen) != 2 || seen[1] != 1 {
		t.Fatal(res.Status, seen)
	}
}

// A redirect through a public or network server limits a loopback page to
// that server's reach.
func TestRedirectLosesReach(t *testing.T) {
	var reached int
	inner := server(t, func(w http.ResponseWriter, r *http.Request) { reached++ })
	outer := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", inner.URL)
		w.WriteHeader(307)
	})
	proxy, err := neturl.Parse(outer.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := New(Config{Proxy: func(r *http.Request) (*neturl.URL, error) {
		if r.URL.Hostname() != "127.0.0.1" {
			return proxy, nil
		}
		return nil, nil
	}})
	for _, via := range []string{"http://8.8.8.8/", "http://10.0.0.1/"} {
		reject(t, c, Request{URL: parse(t, via), Origin: "http://127.0.0.1:1", InitiatorAddressSpace: AddressLoopback, Mode: Navigate}, ErrBlocked)
	}
	if reached != 0 {
		t.Fatal("loopback reached", reached)
	}
}
