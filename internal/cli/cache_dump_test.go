package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/archive"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/forge"
	"git.turetzky.org/bobo/bobo/internal/pagecache"
	"git.turetzky.org/bobo/bobo/internal/siterules"
	"git.turetzky.org/bobo/bobo/internal/warm"
)

type authenticatedCacheTestClient struct{ calls int }

func (*authenticatedCacheTestClient) CacheAuthenticated() bool { return true }
func (*authenticatedCacheTestClient) PR(context.Context, forge.Ref) (*forge.PR, error) {
	return nil, nil
}
func (*authenticatedCacheTestClient) Commits(context.Context, forge.Ref) ([]forge.Commit, error) {
	return nil, nil
}
func (*authenticatedCacheTestClient) FileCommits(context.Context, forge.Ref) ([]forge.Commit, error) {
	return nil, nil
}
func (*authenticatedCacheTestClient) Versions(context.Context, forge.Ref) ([]forge.Version, error) {
	return nil, nil
}
func (c *authenticatedCacheTestClient) Diff(context.Context, forge.Ref) ([]byte, error) {
	c.calls++
	return []byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n+new\n"), nil
}
func (*authenticatedCacheTestClient) DiffRange(context.Context, forge.Ref, string, string) ([]byte, error) {
	return nil, nil
}
func (*authenticatedCacheTestClient) WebURL(r forge.Ref) string {
	return "https://github.com/o/r/commit/" + r.SHA
}

// An authenticated forge fetch is never saved, and it removes a copy saved
// earlier, so content seen with credentials does not outlive the session.
func TestAuthenticatedForgeFetchIsNotCached(t *testing.T) {
	url := "https://github.com/o/r/commit/0123456789abcdef0123456789abcdef01234567"
	cache := pagecache.Policy{Dir: filepath.Join(t.TempDir(), "cache"), MaxAge: time.Hour, MaxBytes: 1 << 20}
	cache.Save(url, "", &browser.Page{URL: url, HTML: "<p>stale private review</p>", HTTPStatus: 200, FetchedAt: time.Now()})
	client := &authenticatedCacheTestClient{}
	d := &dumpIO{cache: cache, forgeClient: client}
	p, err := d.load(url, "", time.Second, 0, nil, siterules.Rule{}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 1 {
		t.Fatalf("forge diff calls = %d; want a fresh fetch", client.calls)
	}
	if !p.CacheExcluded {
		t.Fatal("authenticated forge page was cacheable")
	}
	cache.Offline = true
	if _, err := cache.Lookup(url, "", false); !errors.Is(err, pagecache.ErrMiss) {
		t.Fatalf("stale authenticated snapshot remains: %v", err)
	}
}

func TestOfflineDumpUsesCapturedDOM(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		io.WriteString(w, `<title>Cache test</title><p id="result">Before JS</p><script>document.querySelector("p").textContent = "After JS"</script>`)
	}))
	defer srv.Close()
	args := []string{"-json", "-page", srv.URL + "/start"}
	fresh, _, err := dumpBoth(t, append([]string{"-no-serve"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	for _, target := range []string{srv.URL + "/start", srv.URL + "/end"} {
		out, _, err := dumpBoth(t, "-no-serve", "-chrome", "/missing/chrome", "-offline", "-max-age", "0s", "-json", "-page", target)
		if err != nil {
			t.Fatal(err)
		}
		f, c := jsonLines(t, fresh)[0], jsonLines(t, out)[0]
		if f["cached"] != nil || c["cached"] != true || f["fetched_at"] == nil || c["url"] != target {
			t.Fatalf("unexpected cache metadata: fresh %s; cached %s", fresh, out)
		}
		if !strings.Contains(c["text"].(string), "After JS") {
			t.Fatalf("missing JavaScript output: %s", out)
		}
		for _, field := range []string{"final_url", "text", "title", "mode", "http_status", "settled", "elapsed_ms", "fetched_at"} {
			if f[field] != c[field] {
				t.Errorf("%s differs: %v vs %v", field, f[field], c[field])
			}
		}
	}
	out, _, err := dumpBoth(t, "-no-serve", "-offline", "-chrome", "/missing/chrome", srv.URL+"/missing")
	if exitCode(err) != 3 || !strings.Contains(err.Error(), "not in cache") || out != "" {
		t.Fatalf("offline miss: %q %v", out, err)
	}
}

func TestDumpCacheExclusions(t *testing.T) {
	unsetEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			user, pass, _ := r.BasicAuth()
			if user != dumpUser || pass != dumpPass {
				w.Header().Set("WWW-Authenticate", `Basic realm="Cache test"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		case "/not-found":
			w.WriteHeader(http.StatusNotFound)
		}
		io.WriteString(w, "<p>Content for the cache exclusion test.</p>")
	}))
	defer srv.Close()
	t.Setenv("BOBO_AUTH_USER", dumpUser)
	t.Setenv("BOBO_AUTH_PASS", dumpPass)
	for _, tc := range []struct {
		path string
		opts []string
	}{
		{"/auth", nil},
		{"/profile", []string{"-profile", t.TempDir()}},
		{"/not-found", nil},
		{"/disabled", []string{"-no-cache"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			target := srv.URL + tc.path
			args := append([]string{"-no-serve"}, tc.opts...)
			if out, _, err := dumpBoth(t, append(args, target)...); err != nil || !strings.Contains(out, "Content for the cache exclusion test") {
				t.Fatalf("fresh dump: %q %v", out, err)
			}
			if _, _, err := dumpBoth(t, "-no-serve", "-offline", target); exitCode(err) != 3 || !strings.Contains(err.Error(), "not in cache") {
				t.Fatalf("excluded capture was saved: %v", err)
			}
		})
	}
}

func TestWarmCacheMatchesPrivate(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := batchServer()
	defer srv.Close()
	stop := startDaemon(t)
	defer stop()

	url := srv.URL + "/one"
	if _, _, err := dumpBoth(t, "-chrome", "/missing/chrome", url); err != nil {
		t.Fatalf("warm capture: %v", err)
	}
	srv.Close()
	for _, flags := range [][]string{{"-offline"}, {"-max-age", "1h"}, {"-offline", "-no-cache"}, {"-max-age", "1ns"}} {
		args := append([]string{"-json", "-chrome", "/missing/chrome"}, flags...)
		args = append(args, url)
		wOut, _, wErr := dumpBoth(t, args...)
		pOut, _, pErr := dumpBoth(t, append([]string{"-no-serve"}, args...)...)
		miss := len(flags) > 1 && (flags[1] == "-no-cache" || flags[1] == "1ns")
		if miss {
			if exitCode(wErr) != 3 || exitCode(pErr) != 3 || wOut != "" || pOut != "" {
				t.Fatalf("%v should miss: warm %q %v; private %q %v", flags, wOut, wErr, pOut, pErr)
			}
		} else if wErr != nil || pErr != nil || wOut != pOut || jsonLines(t, wOut)[0]["cached"] != true {
			t.Fatalf("%v should hit: warm %q %v; private %q %v", flags, wOut, wErr, pOut, pErr)
		}
	}
}

func TestWarmHitDoesNotNeedBrowserContext(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bobo")
	url := "https://example.test/"
	pagecache.Policy{Dir: dir, MaxBytes: 64 << 10}.Save(url, "", &browser.Page{
		URL: url, HTML: "<p>Cached page with no browser running.</p>", FetchedAt: time.Now(), HTTPStatus: 200,
	})
	req := warm.Request{URLs: []string{url}, Width: 80, Timeout: time.Second, Offline: true,
		CacheDir: dir, CacheMaxBytes: 64 << 10}
	resp := warmHandler(nil, archive.Client{})(context.Background(), req)
	if resp.ExitCode != 0 || !strings.Contains(string(resp.Stdout), "Cached page with no browser running.") {
		t.Fatalf("cache hit needs browser: %+v", resp)
	}
}

func TestCachedDumpSelectorParity(t *testing.T) {
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	const target = "https://example.test/"
	policy := pagecache.Policy{Dir: filepath.Join(cacheHome, "bobo"), MaxBytes: 64 << 10}
	policy.Save(target, "", &browser.Page{
		URL: target, HTML: `<p id="result">Kept paragraph.</p><p>Omitted paragraph.</p>`,
		FetchedAt: time.Unix(1700000000, 0), HTTPStatus: 200,
	})
	handler := warmHandler(nil, archive.Client{})
	for _, tc := range []struct {
		name     string
		args     []string
		selected bool
		css      string
		json     bool
		code     int
	}{
		{name: "omitted"},
		{name: "plain", args: []string{"-select", "#result"}, selected: true, css: "#result"},
		{name: "json", args: []string{"-select", "#result", "-json"}, selected: true, css: "#result", json: true},
		{name: "explicit empty", args: []string{"-select="}, selected: true, code: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-config", "none", "-dump", "-no-serve", "-offline"}, tc.args...)
			out, stderr, err := runCapture(t, append(args, target)...)
			resp := handler(t.Context(), warm.Request{
				URLs: []string{target}, Width: 80, Timeout: time.Second, Offline: true,
				CacheDir: policy.Dir, CacheMaxBytes: policy.MaxBytes,
				HasSelect: tc.selected, Select: tc.css, JSON: tc.json,
			})
			if exitCode(err) != tc.code || resp.ExitCode != tc.code {
				t.Fatalf("expected exit %d, private error %v, warm error %q", tc.code, err, resp.Error)
			}
			if out != string(resp.Stdout) || stderr != string(resp.Stderr) {
				t.Fatalf("private output %q %q differs from warm %q %q", out, stderr, resp.Stdout, resp.Stderr)
			}
			if err != nil {
				if err.Error() != resp.Error {
					t.Fatalf("private error %q differs from warm %q", err, resp.Error)
				}
				return
			}
			if !strings.Contains(out, "Kept paragraph.") || strings.Contains(out, "Omitted paragraph.") == tc.selected {
				t.Fatalf("unexpected selector output: %q", out)
			}
		})
	}
}

// A cache hit goes through Markdown output and paging exactly like a fresh
// load, privately and through the warm daemon.
func TestCacheHitMarkdownAndPaging(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var body strings.Builder
	body.WriteString("<title>Paged</title><article><h1>Paged</h1>")
	for i := range 40 {
		fmt.Fprintf(&body, "<p>Paragraph %d of the cached article, long enough to count as content.</p>", i)
	}
	body.WriteString("</article>")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body.String())
	}))
	defer srv.Close()
	url := srv.URL + "/a"
	cases := [][]string{{"-format", "md", "-max-chars", "300"}, {"-json", "-max-chars", "300", "-offset", "100"}}
	var fresh []string
	for _, flags := range cases {
		out, _, err := dumpBoth(t, append(append([]string{"-no-serve"}, flags...), url)...)
		if err != nil {
			t.Fatal(err)
		}
		fresh = append(fresh, out)
	}
	srv.Close()
	stop := startDaemon(t)
	defer stop()
	for i, flags := range cases {
		for _, mode := range [][]string{{"-no-serve"}, nil} {
			args := append(append(append(mode, "-offline"), flags...), url)
			out, _, err := dumpBoth(t, args...)
			if err != nil {
				t.Fatalf("%v: %v", args, err)
			}
			if flags[0] == "-json" {
				f, c := jsonLines(t, fresh[i])[0], jsonLines(t, out)[0]
				if c["cached"] != true || f["markdown"] != c["markdown"] || f["next_offset"] != c["next_offset"] || f["truncated"] != true {
					t.Fatalf("%v: fresh %s; cached %s", args, fresh[i], out)
				}
			} else if out != fresh[i] || !strings.Contains(out, "Paragraph 0 of the cached article") {
				t.Fatalf("%v: fresh %q; cached %q", args, fresh[i], out)
			}
		}
	}
}

func TestOfflineArchiveIsUsageError(t *testing.T) {
	for _, mode := range []string{"auto", "always"} {
		_, _, err := runCapture(t, "-dump", "-offline", "-archive", mode, "https://example.test/")
		if exitCode(err) != 2 {
			t.Errorf("-archive %s -offline: %v", mode, err)
		}
	}
}

func TestPrintConfigCache(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[cache]\nmax_size = '5MB'\n")
	out, _, err := runCapture(t, "-config", path, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[cache]\n", `# max_age = "1h"  # default`, `max_size = "5MB"  # config`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	t.Setenv("BOBO_MAX_AGE", "10m")
	if out, _, _ = runCapture(t, "-config", path, "-print-config"); !strings.Contains(out, `max_age = "10m"  # env BOBO_MAX_AGE`) {
		t.Errorf("env max_age not shown:\n%s", out)
	}
}
