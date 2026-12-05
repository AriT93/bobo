package pagecache

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/browser"
)

func capture(final string, at time.Time) *browser.Page {
	return &browser.Page{
		URL: final, HTML: "<p>captured text</p>", HTTPStatus: 200, FetchedAt: at, Settled: true,
	}
}

func TestAgeAndReload(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: time.Hour, MaxBytes: 64 << 10}
	requested := "https://start.test/redirect"
	final := "https://end.test/article"
	p.Save(requested, "#result", capture(final, time.Now().Add(-2*time.Hour)))
	if hit, err := p.Lookup(requested, "", false); hit != nil || err != nil {
		t.Fatalf("stale snapshot: %v %v", hit, err)
	}
	p.Offline = true
	if hit, err := p.Lookup(requested, "#result", false); err != nil || hit.URL != final {
		t.Fatalf("offline redirect: %v %v", hit, err)
	}
	if _, err := p.Lookup(requested, "#another", false); !errors.Is(err, ErrMiss) {
		t.Fatalf("mismatched wait selector: %v", err)
	}
	p.Offline = false
	p.Save(final, "", capture(final, time.Now()))
	if hit, err := p.Lookup(requested, "", false); err != nil || hit == nil {
		t.Fatalf("final URL refresh lost redirect: %v %v", hit, err)
	}
	if hit, err := p.Lookup(final, "", true); hit != nil || err != nil {
		t.Fatalf("reload used cache: %v %v", hit, err)
	}
}

func TestFilesPrivateAndOldestEvicted(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxBytes: 500}
	now := time.Now()
	alias, oldest := "https://first.test/redirect", "https://first.test/oldest"
	p.Save(alias, "", capture(oldest, now.Add(-time.Hour)))
	p.Save("https://second.test/newest", "", capture("https://second.test/newest", now))
	p.Offline = true
	for _, gone := range []string{alias, oldest} {
		if _, err := p.Lookup(gone, "", false); !errors.Is(err, ErrMiss) {
			t.Fatalf("expected eviction for %s: %v", gone, err)
		}
	}
	if _, err := p.Lookup("https://second.test/newest", "", false); err != nil {
		t.Fatalf("newest was evicted: %v", err)
	}
	paths := map[string]os.FileMode{
		"": 0o700, "pages": 0o700, "pages/second.test": 0o700, ".lock": 0o600,
		pagePath("https://second.test/newest"):                             0o700,
		filepath.Join(pagePath("https://second.test/newest"), "page.html"): 0o600,
		filepath.Join(pagePath("https://second.test/newest"), "meta.json"): 0o600,
	}
	for path, mode := range paths {
		info, err := os.Stat(filepath.Join(p.Dir, path))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != mode {
			t.Errorf("%q mode = %04o, want %04o", path, got, mode)
		}
	}
	if _, err := os.Stat(filepath.Join(p.Dir, aliasPath(alias))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("evicted redirect record remains: %v", err)
	}
}

func TestConcurrentUpdatesKeepMetadataAndDOMTogether(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: time.Hour, MaxBytes: 64 << 10}
	url := "https://example.test/page"
	now := time.Now()
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			p.Save(url, "", capture(url, now.Add(time.Duration(i)*time.Second)))
			if hit, err := p.Lookup(url, "", false); hit == nil || err != nil {
				t.Errorf("concurrent lookup: %v %v", hit, err)
			}
		})
	}
	wg.Wait()
	hit, err := p.Lookup(url, "", false)
	if err != nil || hit == nil || !hit.FetchedAt.Equal(now.Add(11*time.Second)) {
		t.Fatalf("newest capture lost: %v %v", hit, err)
	}
}

func TestExcludedURLForms(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxBytes: 64 << 10}
	now := time.Now()
	public, secret := "https://example.test/", "https://user:secret@example.test/"
	p.Save(public, "", capture(secret, now))
	p.Save(secret, "", capture(public, now))
	p.Save("file:///etc/example", "", capture("file:///etc/example", now))
	if _, err := os.Stat(p.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ineligible captures created a cache: %v", err)
	}
}

func TestOlderRedirectDoesNotReplaceNewerRoute(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: time.Hour, MaxBytes: 64 << 10}
	start, old, latest := "https://example.test/start", "https://example.test/old", "https://example.test/latest"
	now := time.Now()
	p.Save(start, "", capture(latest, now))
	p.Save(start, "", capture(old, now.Add(-time.Minute)))
	hit, err := p.Lookup(start, "", false)
	if err != nil || hit == nil || hit.URL != latest {
		t.Fatalf("older redirect won: %v %v", hit, err)
	}
	// A newer direct capture can arrive via a different requested URL.
	p.Save("https://example.test/other", "", capture(start, now.Add(time.Second)))
	hit, err = p.Lookup(start, "", false)
	if err != nil || hit == nil || hit.URL != start {
		t.Fatalf("new direct URL lost to older redirect: %v %v", hit, err)
	}
}
