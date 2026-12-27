package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testLoadFreshBypassesChromiumCache(t *testing.T, open sessionFactory) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/article" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=3600")
		fmt.Fprintf(w, "<p>Document request %d</p>", requests.Add(1))
	}))
	defer srv.Close()
	b := open(t, Options{})
	ctx := context.Background()
	target := srv.URL + "/article"
	page, err := b.Load(ctx, target, 5*time.Second, 0)
	if err != nil || !strings.Contains(page.HTML, "Document request 1") {
		t.Fatalf("initial page: %v %v", page, err)
	}
	page, err = b.LoadFresh(ctx, target, 5*time.Second, 0, "")
	if err != nil || !strings.Contains(page.HTML, "Document request 2") {
		t.Fatalf("reload reused Chromium's cache: %v %v", page, err)
	}
}

func testNoStoreResponseIsCacheExcluded(t *testing.T, open sessionFactory) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, no-store")
		_, _ = fmt.Fprint(w, "<p>private response</p>")
	}))
	defer srv.Close()
	b := open(t, Options{})
	p, err := b.Load(context.Background(), srv.URL, 5*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !p.CacheExcluded {
		t.Fatal("no-store response was eligible for cache")
	}
}
