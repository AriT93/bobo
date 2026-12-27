package fetch

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCache(t *testing.T) {
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		h := w.Header()
		h.Set("Cache-Control", "max-age=3600")
		h.Set("Vary", "Accept-Language")
		h.Set("ETag", "\"version\"")
		switch r.URL.Path {
		case "/validate":
			h.Set("Cache-Control", "max-age=0")
			if r.Header.Get("If-None-Match") == "\"version\"" {
				h.Set("Cache-Control", "max-age=3600")
				h.Set("X-Validated", "true")
				w.WriteHeader(304)
				return
			}
		case "/never":
			h.Set("Cache-Control", "no-store")
		case "/star":
			h.Set("Vary", "*")
		}
		io.WriteString(w, r.Header.Get("Accept-Language"))
	})
	dir := t.TempDir()
	cache, err := NewCache(8192, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := New(Config{Cache: cache})
	r := Request{URL: parse(t, s.URL), Header: http.Header{"Accept-Language": {"en"}}}
	for _, lang := range []string{"en", "fr", "en"} {
		r.Header.Set("Accept-Language", lang)
		if _, got := read(t, c, r); got != lang {
			t.Fatal(got)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("Vary")
	}
	cache, err = NewCache(8192, dir)
	if err != nil {
		t.Fatal(err)
	}
	c = New(Config{Cache: cache})
	read(t, c, r)
	if calls.Load() != 2 {
		t.Fatal("disk miss")
	}
	r.TopLevelSite = "https://other.test"
	read(t, c, r)
	if calls.Load() != 3 {
		t.Fatal("partition")
	}
	r.URL = parse(t, s.URL+"/validate")
	read(t, c, r)
	res, body := read(t, c, r)
	if body != "en" || res.Status != 200 || res.Header.Get("X-Validated") != "true" {
		t.Fatal("304")
	}
	read(t, c, r)
	if calls.Load() != 5 {
		t.Fatal("freshness")
	}
	for _, path := range []string{"/never", "/star"} {
		r.URL = parse(t, s.URL+path)
		read(t, c, r)
		read(t, c, r)
	}
	if calls.Load() != 9 {
		t.Fatal("uncacheable")
	}
	r.URL = parse(t, s.URL+"/private")
	private := New(Config{Cache: cache, Private: true})
	read(t, private, r)
	read(t, private, r)
	r.Mode = SameOrigin
	r.Cache = OnlyIfCached
	reject(t, c, r, ErrCacheMiss)
	r.Cache = NoStore
	read(t, c, r)
	r.Cache = OnlyIfCached
	reject(t, c, r, ErrCacheMiss)
	r.Cache = Reload
	read(t, c, r)
	r.Cache = OnlyIfCached
	read(t, c, r)
	if calls.Load() != 13 {
		t.Fatal(calls.Load())
	}
}

func TestCacheLimit(t *testing.T) {
	dir := t.TempDir()
	cache, err := NewCache(2048, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := New(Config{Cache: cache})
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=3600")
		io.WriteString(w, "payload")
	})
	var wg sync.WaitGroup
	for i := range 16 {
		r := Request{URL: parse(t, s.URL+"/"+strconv.Itoa(i))}
		wg.Go(func() {
			res, err := c.Do(t.Context(), r)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if _, err := io.Copy(io.Discard, res.Body); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var size int64
	for _, f := range files {
		info, err := f.Info()
		if err != nil {
			t.Fatal(err)
		}
		size += info.Size()
	}
	if size > 2048 || size == 0 || size != cache.size {
		t.Fatal(size)
	}
}

func TestCacheAccess(t *testing.T) {
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		io.WriteString(w, "payload")
	})
	cache, err := NewCache(1<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	c := New(Config{Cache: cache})
	req := Request{URL: parse(t, s.URL), Mode: CORS, Origin: "https://public.test", InitiatorAddressSpace: AddressLoopback, Credentials: Omit}
	read(t, c, req)
	if res, _ := read(t, c, req); res.AddressSpace != AddressLoopback || calls.Load() != 1 {
		t.Fatal(res.AddressSpace, calls.Load())
	}
	req.InitiatorAddressSpace = AddressPublic
	reject(t, c, req, ErrBlocked)
	req.InitiatorAddressSpace = AddressLoopback
	req.Credentials = Include
	reject(t, c, req, ErrCORS)
	req.Credentials = Omit
	req.TopLevelSite = "https://other.test"
	read(t, c, req)
	if calls.Load() != 2 {
		t.Fatal("cross-site cache hit", calls.Load())
	}
	req.TopLevelSite = ""
	c.config.Policy = func(context.Context, Connection) error { return ErrBlocked }
	reject(t, c, req, ErrBlocked)
}

// A site answers from many addresses, and a new version of a page may come with
// the answer that nothing changed.
func TestCacheConfirmed(t *testing.T) {
	var full atomic.Int32
	tag := "\"1\""
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", tag)
		if r.Header.Get("If-None-Match") != "" {
			w.WriteHeader(304)
			return
		}
		full.Add(1)
		io.WriteString(w, "payload")
	})
	for name, c := range map[string]struct {
		peer, tag string
		full      int32
	}{
		"same":          {"127.0.0.1", "\"1\"", 1},
		"other address": {"127.0.0.2", "\"1\"", 1},
		"other space":   {"192.0.2.1", "\"1\"", 2},
		"weak tag":      {"127.0.0.1", "W/\"1\"", 1},
		"other tag":     {"127.0.0.1", "\"2\"", 2},
	} {
		full.Store(0)
		tag = "\"1\""
		cache, err := NewCache(1<<20, "")
		if err != nil {
			t.Fatal(err)
		}
		client := New(Config{Cache: cache})
		req := Request{URL: parse(t, s.URL), Mode: Navigate}
		read(t, client, req)
		for _, e := range cache.entries {
			e.Peer = netip.MustParseAddr(c.peer)
		}
		tag = c.tag
		if res, body := read(t, client, req); body != "payload" || res.AddressSpace != AddressLoopback || full.Load() != c.full {
			t.Error(name, body, res.AddressSpace, full.Load())
		}
	}
}
