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

func TestLoadFreshBypassesChromiumCache(t *testing.T) {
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
	b := newTestBrowser(t)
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
