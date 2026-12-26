package pagecache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagedoc"
)

func capture(final string, at time.Time) *engine.Page {
	return &engine.Page{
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

func TestExcludedCaptureDeletesExistingSnapshot(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "cache"), MaxBytes: 1 << 20}
	u := "https://example.test/private"
	p.Save(u, "", capture(u, time.Now()))
	excluded := capture(u, time.Now().Add(time.Second))
	excluded.CacheExcluded = true
	p.Save(u, "", excluded)
	p.Offline = true
	if _, err := p.Lookup(u, "", false); !errors.Is(err, ErrMiss) {
		t.Fatalf("excluded stale entry remains: %v", err)
	}
}

func TestCallbackIsNotCached(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "cache"), MaxBytes: 1 << 20}
	u := "https://id.test/callback?code=secret&state=xyz"
	p.Save(u, "", capture(u, time.Now()))
	p.Offline = true
	if _, err := p.Lookup(u, "", false); !errors.Is(err, ErrMiss) {
		t.Fatalf("callback cache lookup error = %v", err)
	}
}

func TestPurgeRemovesPagesAndRedirects(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "cache"), MaxBytes: 1 << 20}
	u := "https://start.test/redirect"
	p.Save(u, "", capture("https://end.test/page", time.Now()))
	if err := p.Purge(); err != nil {
		t.Fatal(err)
	}
	p.Offline = true
	if _, err := p.Lookup(u, "", false); !errors.Is(err, ErrMiss) {
		t.Fatalf("purged entry remains: %v", err)
	}
}

func TestDiffCachePreservesForgeOverview(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	p := Policy{Dir: dir, MaxAge: time.Hour, MaxBytes: 1 << 20}
	raw := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n"
	meta := docs.Meta{Title: "PR title", CommitIndex: -1, PR: &docs.PRMeta{Title: "PR title", State: "open"}, Commits: []docs.CommitNav{{URL: "https://github.com/o/r/pull/1/commits/abc", Label: "abc change"}}}
	at := time.Now()
	p.Save("https://github.com/o/r/pull/1", "", &engine.Page{URL: "https://github.com/o/r/pull/1", Title: "PR title", HTML: "<h1>PR overview</h1><p>summary</p>", HTTPStatus: 200, FetchedAt: at, Doc: docs.Info{Kind: docs.Diff, Source: raw, Meta: meta}})
	hit, err := p.Lookup("https://github.com/o/r/pull/1", "", false)
	if err != nil || hit == nil {
		t.Fatalf("cache lookup: %v %v", hit, err)
	}
	if hit.HTML != "<h1>PR overview</h1><p>summary</p>" || hit.Doc.Meta.PR == nil || hit.Doc.Meta.Commits[0].Label != "abc change" {
		t.Fatalf("cached forge page: %+v", hit)
	}
	metaBytes, err := os.ReadFile(filepath.Join(p.Dir, pagePath("https://github.com/o/r/pull/1"), "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored metadata
	if err := json.Unmarshal(metaBytes, &stored); err != nil || stored.FormatVersion != diffFormatVersion {
		t.Fatalf("diff cache format version = %d, err=%v", stored.FormatVersion, err)
	}
}

func TestOlderDiffCacheEntryIsMiss(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	p := Policy{Dir: dir, MaxAge: time.Hour, MaxBytes: 1 << 20}
	raw := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n"
	pageURL := "https://github.com/o/r/pull/1"
	p.Save(pageURL, "", &engine.Page{URL: pageURL, HTML: "<h1>old metadata</h1>", HTTPStatus: 200, FetchedAt: time.Now(), Doc: docs.Info{Kind: docs.Diff, Source: raw, Meta: docs.Meta{CommitIndex: -1}}})
	path := filepath.Join(dir, pagePath(pageURL), "meta.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m metadata
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m.FormatVersion = 0 // the pre-navigation cache format
	data, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	p.Offline = true
	if hit, err := p.Lookup(pageURL, "", false); hit != nil || !errors.Is(err, ErrMiss) {
		t.Fatalf("old diff entry = %v, %v; want cache miss", hit, err)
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

// Markdown fetched over HTTP is cached as source and converted again on a
// hit; PDFs are skipped; a later HTML capture replaces the source file.
func TestDocumentsCachedAsSource(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: time.Hour, MaxBytes: 1 << 20}
	u := "https://docs.test/readme.md"
	live, err := pagedoc.FromSource(docs.Markdown, []byte("# Heading\n\nBody text.\n"), u)
	if err != nil {
		t.Fatal(err)
	}
	live.HTTPStatus, live.FetchedAt = 200, time.Now()
	p.Save(u, "", live)
	hit, err := p.Lookup(u, "", false)
	if err != nil || hit == nil {
		t.Fatalf("document miss: %v %v", hit, err)
	}
	if !hit.Cached || hit.Doc.Kind != docs.Markdown || hit.Doc.Source != live.Doc.Source || hit.HTML != live.HTML || hit.URL != u {
		t.Fatalf("hit = %+v", hit)
	}
	dir := filepath.Join(p.Dir, pagePath(u))
	if _, err := os.Stat(filepath.Join(dir, sourceFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, htmlFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("converted HTML stored: %v", err)
	}
	p.Save(u, "", capture(u, time.Now().Add(time.Second)))
	if _, err := os.Stat(filepath.Join(dir, sourceFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale source kept: %v", err)
	}
	if hit, _ := p.Lookup(u, "", false); hit == nil || hit.Doc.Kind != docs.HTML {
		t.Fatalf("html recapture: %+v", hit)
	}

	pdf := "https://docs.test/paper.pdf"
	page := capture(pdf, time.Now())
	page.Doc.Kind = docs.PDF
	p.Save(pdf, "", page)
	if hit, err := p.Lookup(pdf, "", false); hit != nil || err != nil {
		t.Fatalf("pdf cached: %v %v", hit, err)
	}
}

func TestLocalFilesNeverCached(t *testing.T) {
	p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: time.Hour, MaxBytes: 1 << 20}
	u := "file:///tmp/notes.md"
	p.Save(u, "", capture(u, time.Now()))
	if _, err := os.Stat(p.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cache written for a local file: %v", err)
	}
}

// The first saves into a new cache race to create the lock file. On macOS,
// openat(O_CREAT) can fail with ENOENT for the losers of that race.
func TestConcurrentFirstSavesAllLand(t *testing.T) {
	now := time.Now()
	for round := range 10 {
		p := Policy{Dir: filepath.Join(t.TempDir(), "bobo"), MaxAge: time.Hour, MaxBytes: 64 << 10}
		var wg sync.WaitGroup
		for i := range 12 {
			wg.Go(func() {
				u := fmt.Sprintf("https://example.test/%d", i)
				p.Save(u, "", capture(u, now))
			})
		}
		wg.Wait()
		for i := range 12 {
			u := fmt.Sprintf("https://example.test/%d", i)
			if hit, err := p.Lookup(u, "", false); hit == nil || err != nil {
				t.Fatalf("round %d: save of %s lost: %v %v", round, u, hit, err)
			}
		}
	}
}

func TestEnginesDoNotShareSnapshots(t *testing.T) {
	const url = "https://a.test/page"
	p := Policy{Dir: filepath.Join(t.TempDir(), "cache"), MaxAge: time.Hour, MaxBytes: 1 << 20}
	other := p
	other.Engine = "other"
	p.Save(url, "", capture(url, time.Now()))
	chrome := p
	chrome.Engine = "chrome" // the same engine as an empty name
	if hit, err := chrome.Lookup(url, "", false); err != nil || hit == nil {
		t.Fatalf("default engine: %v %v", hit, err)
	}
	if hit, err := other.Lookup(url, "", false); hit != nil || err != nil {
		t.Fatalf("another engine's snapshot was used: %v %v", hit, err)
	}
	other.Offline = true
	if _, err := other.Lookup(url, "", false); !errors.Is(err, ErrMiss) {
		t.Fatalf("offline: %v", err)
	}
	other.Offline = false
	other.Save(url, "", capture(url, time.Now()))
	if hit, _ := other.Lookup(url, "", false); hit == nil {
		t.Fatal("no hit for the engine that saved the page")
	}
	if hit, _ := p.Lookup(url, "", false); hit != nil {
		t.Fatal("chrome used another engine's snapshot")
	}
	// A private capture still deletes the page, whichever engine saved it.
	excluded := capture(url, time.Now())
	excluded.CacheExcluded = true
	p.Save(url, "", excluded)
	if hit, _ := other.Lookup(url, "", false); hit != nil {
		t.Fatal("excluded page still cached")
	}
}
