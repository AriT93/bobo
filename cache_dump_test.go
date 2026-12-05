package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/pagecache"
	"git.turetzky.org/ari/bobo/internal/warm"
)

// Isolate CLI tests from the user's cache and config.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bobo-tests-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.Unsetenv("BOBO_MAX_AGE")
	os.Unsetenv("BOBO_CACHE_MAX_SIZE")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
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
	resp := warmHandler(nil)(context.Background(), req)
	if resp.ExitCode != 0 || !strings.Contains(string(resp.Stdout), "Cached page with no browser running.") {
		t.Fatalf("cache hit needs browser: %+v", resp)
	}
}
