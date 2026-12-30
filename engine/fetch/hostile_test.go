package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/url"
)

func (c *Client) held() (int64, int) {
	c.buffered.mu.Lock()
	defer c.buffered.mu.Unlock()
	return c.buffered.total, len(c.buffered.sites)
}

// A page decides how many bodies are checked at once and how slowly its
// server sends them, so the memory for them has a limit.
func TestIntegrityBodiesAreBounded(t *testing.T) {
	const size = 20 << 20
	big := make([]byte, size)
	sum := sha256.Sum256([]byte("small"))
	small := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	stall := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/small" {
			io.WriteString(w, "small")
			return
		}
		w.Write(big)
		w.(http.Flusher).Flush()
		select {
		case <-stall:
		case <-r.Context().Done():
		}
	}))
	defer s.Close()
	c := New(Config{Private: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	get := func(ctx context.Context, path, site, integrity string) error {
		u, _ := url.Parse(s.URL+path, nil)
		res, err := c.Do(ctx, Request{URL: u, Origin: u.Origin(), Mode: CORS, TopLevelSite: site, Integrity: integrity, InitiatorAddressSpace: AddressLoopback})
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	var all sync.WaitGroup
	refused := make(chan error, 12)
	for range 12 {
		all.Go(func() { refused <- get(ctx, "/big", "https://greedy.test", small) })
	}
	for range 9 { // at most three of 20 MiB fit in the share of a site
		select {
		case err := <-refused:
			if !errors.Is(err, ErrTooLarge) {
				t.Fatalf("got %v, want ErrTooLarge", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the bodies were not refused")
		}
	}
	if n, _ := c.held(); n > maxSiteBuffered {
		t.Errorf("%d MiB in memory", n>>20)
	}
	if err := get(ctx, "/small", "https://other.test", small); err != nil {
		t.Errorf("another site: %v", err)
	}
	cancel()
	all.Wait()
	close(stall)
	if n, sites := c.held(); n != 0 || sites != 0 {
		t.Errorf("%d bytes of %d sites still count", n, sites)
	}
}

func TestIntegrityBodySizes(t *testing.T) {
	c := New(Config{Private: true})
	for _, size := range []int{0, 1, 32<<10 - 1, 32 << 10, 32<<10 + 1, 1 << 20, maxIntegrityBody, maxIntegrityBody + 1} {
		data, release, err := c.buffer(context.Background(), "", io.NopCloser(io.LimitReader(zeros{}, int64(size))))
		if size > maxIntegrityBody {
			if !errors.Is(err, ErrTooLarge) {
				t.Errorf("%d bytes: %v", size, err)
			}
		} else if err != nil || len(data) != size {
			t.Errorf("%d bytes: got %d, %v", size, len(data), err)
		} else {
			release()
			release()
		}
		if n, sites := c.held(); n != 0 || sites != 0 {
			t.Fatalf("%d bytes: %d still count", size, n)
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// A recording for the cache gives up when memory is short; the page still gets
// the body.
func TestCacheRecordingIsBounded(t *testing.T) {
	body := strings.Repeat("x", 1<<20)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		io.WriteString(w, body)
	}))
	defer s.Close()
	cache, err := NewCache(16<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	c := New(Config{Cache: cache})
	u, _ := url.Parse(s.URL, nil)
	get := func() string {
		res, err := c.Do(context.Background(), Request{URL: u, Origin: u.Origin(), Mode: CORS, TopLevelSite: "https://a.test", InitiatorAddressSpace: AddressLoopback})
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if !c.buffered.take("https://a.test", maxSiteBuffered) {
		t.Fatal("no room")
	}
	if get() != body || len(cache.entries) != 0 {
		t.Errorf("recorded %d without room", len(cache.entries))
	}
	c.buffered.give("https://a.test", maxSiteBuffered)
	if get() != body || len(cache.entries) != 1 {
		t.Errorf("recorded %d with room", len(cache.entries))
	}
	if n, _ := c.held(); n != 0 {
		t.Errorf("%d bytes still count", n)
	}
}

// What another site sends as data must not enter the process of a page only
// because it was asked for as a script.
func TestOpaqueScriptsAreNoData(t *testing.T) {
	for _, tt := range []struct {
		kind, body string
		blocked    bool
	}{
		{"", `{"secret":1}`, true},
		{"text/plain", " \n{ \"a\\\"b\" : 1}", true},
		{"text/plain", "\xef\xbb\xbf{\"a\":1}", true},
		{"text/plain", `[{"secret":1}]`, true},
		{"text/plain", ")]}'\n{}", true},
		{"text/plain", "<!-- x --> <p>secret", true},
		{"", "<!doctype html><p>secret", true},
		{"", "<?xml version='1.0'?><a/>", true},
		{"application/json", `{"secret":1}`, true},
		{"text/plain", `var a = 1`, false},
		{"text/plain", `{ let a = 1 }`, false},
		{"text/plain", `{"use strict"; f()}`, false},
		{"text/plain", "<!-- old\nvar a = 1", false},
		{"text/plain", "(()=>{})()", false},
		{"", `/* c */ f()`, false},
		{"text/plain", "", false},
		{"text/javascript", `{"a":1}`, false},
	} {
		for _, split := range []bool{false, true} {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header()["Content-Type"] = nil
				if tt.kind != "" {
					w.Header().Set("Content-Type", tt.kind)
				}
				if !split {
					io.WriteString(w, tt.body)
					return
				}
				for i := range len(tt.body) {
					io.WriteString(w, tt.body[i:i+1])
					w.(http.Flusher).Flush()
					if i < 8 {
						time.Sleep(2 * time.Millisecond)
					}
				}
			}))
			c := New(Config{Private: true, LocalAccess: []string{"https://page.test"}})
			u, _ := url.Parse(s.URL, nil)
			res, err := c.Do(context.Background(), Request{URL: u, Origin: "https://page.test", Mode: NoCORS, Destination: "script", OpaqueBody: true, InitiatorAddressSpace: AddressLoopback})
			name := fmt.Sprintf("%s %q split %v", tt.kind, tt.body, split)
			switch {
			case tt.blocked:
				if err == nil {
					t.Errorf("%s: not blocked", name)
				}
			case err != nil:
				t.Errorf("%s: %v", name, err)
			default:
				if got, _ := io.ReadAll(res.Body); string(got) != tt.body {
					t.Errorf("%s: got %q", name, got)
				}
			}
			s.Close()
		}
	}
}

func TestOpaqueBodyOnlyForGET(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret()") }))
	defer s.Close()
	c := New(Config{Private: true, LocalAccess: []string{"https://page.test"}})
	u, _ := url.Parse(s.URL, nil)
	res, err := c.Do(context.Background(), Request{URL: u, Method: "POST", Origin: "https://page.test", Mode: NoCORS, Destination: "script", OpaqueBody: true, InitiatorAddressSpace: AddressLoopback})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		if got, _ := io.ReadAll(res.Body); len(got) != 0 {
			t.Errorf("got %q", got)
		}
	}
}

func TestCookieDomainWithDot(t *testing.T) {
	for _, tt := range []struct {
		host, domain string
		ok           bool
	}{
		{"evil.co.uk.", "co.uk.", false}, {"evil.co.uk.", ".co.uk.", false}, {"evil.github.io.", "github.io.", false}, {"evil.com.", "com.", false},
		{"a.example.co.uk.", "example.co.uk.", true}, {"a.example.co.uk", "example.co.uk", true}, {"evil.co.uk", "co.uk", false},
	} {
		j, err := NewJar(nil, true)
		if err != nil {
			t.Fatal(err)
		}
		_ = j.SetCookies(parse(t, "https://"+tt.host+"/"), []string{"a=1; Domain=" + tt.domain}, CookieContext{Navigation: true, Method: "GET"})
		other := "bank." + strings.TrimPrefix(tt.domain, ".")
		if got := j.CookieHeader(parse(t, "https://"+other+"/"), CookieContext{Navigation: true, Method: "GET"}) != ""; got != tt.ok {
			t.Errorf("%s sets %s: %s gets it: %v", tt.host, tt.domain, other, got)
		}
	}
}
