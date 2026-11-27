package browser

import (
	"context"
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
