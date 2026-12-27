package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newNavBrowser() *Browser {
	b := &Browser{}
	b.nav.base = -1
	return b
}

// A navigation that starts after the submission and is still loading must
// hold Snapshot back until it finishes, however long that takes.
func TestWaitNavigationHoldsUntilLoadFinishes(t *testing.T) {
	b := newNavBrowser()
	b.nav.markAction()
	base := b.nav.takeBase()

	go func() {
		time.Sleep(100 * time.Millisecond)
		b.nav.mu.Lock()
		b.nav.starts++
		b.nav.loading = true
		b.nav.mu.Unlock()
		time.Sleep(2 * time.Second) // slow response
		b.nav.mu.Lock()
		b.nav.loading = false
		b.nav.mu.Unlock()
	}()
	start := time.Now()
	b.waitNavigation(context.Background(), base)
	if d := time.Since(start); d < 2*time.Second {
		t.Fatalf("returned after %v, before the response arrived", d)
	}
}

// With no navigation the wait is bounded by navStartWait, not the timeout.
func TestWaitNavigationFallsBackWhenNothingNavigates(t *testing.T) {
	b := newNavBrowser()
	start := time.Now()
	b.waitNavigation(context.Background(), b.nav.takeBase())
	d := time.Since(start)
	if d < navStartWait || d > navStartWait+time.Second {
		t.Errorf("waited %v, want about %v", d, navStartWait)
	}
}

// A navigation that finished between Submit and Snapshot is still seen.
func TestWaitNavigationSeesAlreadyFinishedNavigation(t *testing.T) {
	b := newNavBrowser()
	b.nav.markAction()
	b.nav.mu.Lock()
	b.nav.starts++
	b.nav.mu.Unlock()
	start := time.Now()
	b.waitNavigation(context.Background(), b.nav.takeBase())
	if d := time.Since(start); d > navStartWait/2 {
		t.Errorf("waited %v for a navigation that already finished", d)
	}
}

// Cancelling the context releases the wait.
func TestWaitNavigationHonorsCancel(t *testing.T) {
	b := newNavBrowser()
	b.nav.mu.Lock()
	b.nav.starts, b.nav.loading = 1, true
	b.nav.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	b.waitNavigation(ctx, 0)
	if time.Since(start) > time.Second {
		t.Error("cancel did not release the wait")
	}
}

// A load cancelled while the page is still settling must report the
// cancellation, not capture the DOM and succeed (#14).
func testLoadCancelledDuringSettleDoesNotCapture(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<body><div id="root"></div><script>setInterval(function(){document.body.appendChild(document.createElement("p")).textContent="tick"},50)</script></body>`)
	defer srv.Close()
	b := open(t, Options{})

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(700 * time.Millisecond); cancel() }()
	start := time.Now()
	p, err := b.Load(ctx, srv.URL, 20*time.Second, 10*time.Second)
	if err == nil {
		t.Fatalf("cancelled load succeeded with a captured page (%d bytes)", len(p.HTML))
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("cancel took %v to take effect", d)
	}

	// The browser stays usable and an uncancelled load still captures.
	if _, err := b.Load(context.Background(), srv.URL, 20*time.Second, 200*time.Millisecond); err != nil {
		t.Fatalf("load after cancel: %v", err)
	}
}

// A load cancelled while Chrome is still waiting for the response must not
// leave that navigation running into the next load of the same URL, even
// when the server never answers (#184).
func testLoadCancelledDuringNavigateThenReload(t *testing.T, open sessionFactory) {
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	var held atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" && held.CompareAndSwap(false, true) {
			arrived <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<body><p>ready</p></body>`))
	}))
	defer srv.Close()
	defer close(release)
	b := open(t, Options{})

	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-arrived; cancel() }()
	if _, err := b.Load(ctx, srv.URL+"/slow", 20*time.Second, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	p, err := b.Load(context.Background(), srv.URL+"/slow", 20*time.Second, 0)
	if err != nil {
		t.Fatalf("load after cancel: %v", err)
	}
	if !strings.Contains(p.HTML, "ready") {
		t.Fatalf("load after cancel captured %q", p.HTML)
	}
}
