package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveProfile(t *testing.T) {
	if d, err := ResolveProfile(""); d != "" || err != nil {
		t.Errorf("empty: %q %v", d, err)
	}
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	d, err := ResolveProfile("default")
	if err != nil || d != filepath.Join(state, "bobo", "profile") {
		t.Fatalf("default: %q %v", d, err)
	}
	if fi, err := os.Stat(d); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("dir not created 0700: %v %v", fi, err)
	}
	if err := os.Chmod(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveProfile(d); err != nil {
		t.Errorf("own 0755 default profile: %v", err)
	}
	if fi, err := os.Stat(d); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("default profile not tightened to 0700: %v %v", fi, err)
	}
	custom := filepath.Join(t.TempDir(), "p")
	if d, _ := ResolveProfile(custom); d != custom {
		t.Errorf("custom: %q", d)
	}
	link := filepath.Join(t.TempDir(), "profile-link")
	if err := os.Symlink(custom, link); err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveProfile(link); err != nil || got != link {
		t.Errorf("own symlink to a private profile: %q, %v", got, err)
	}
	loose := filepath.Join(t.TempDir(), "loose")
	if err := os.Mkdir(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveProfile(loose); err != nil {
		t.Fatalf("own 0755 profile: %v", err)
	}
	if fi, err := os.Stat(loose); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("own profile not tightened to 0700: %v %v", fi.Mode().Perm(), err)
	}
	dangling := filepath.Join(t.TempDir(), "dangling")
	if err := os.Symlink(filepath.Join(t.TempDir(), "gone", "x"), dangling); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{ExecPath: filepath.Join(t.TempDir(), "missing"), ProfileDir: dangling, NoSandbox: os.Getuid() == 0}); err == nil || !strings.Contains(err.Error(), "profile dir") {
		t.Errorf("New accepted a dangling profile link: %v", err)
	}
}

func TestProfilePersistsCookies(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/", MaxAge: 3600})
		w.Write([]byte("set"))
	})
	mux.HandleFunc("/check", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, err := r.Cookie("sid"); err == nil {
			w.Write([]byte("<p>cookie " + c.Value + "</p>"))
			return
		}
		w.Write([]byte("<p>no cookie</p>"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	chrome := newTestBrowser(t) // skips when Chrome is missing
	chrome.Close()
	path := testChrome(t)

	visit := func(profile, route string) string {
		b, err := New(Options{ExecPath: path, NoSandbox: os.Getuid() == 0, ProfileDir: profile})
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		p, err := b.Load(context.Background(), srv.URL+route, 20*time.Second, 100*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		return p.HTML
	}

	prof := filepath.Join(t.TempDir(), "profile")
	visit(prof, "/set")
	if got := visit(prof, "/check"); !strings.Contains(got, "cookie abc") {
		t.Errorf("persistent profile lost cookie: %s", got)
	}
	// Ephemeral: set in one run, gone in the next.
	visit("", "/set")
	if got := visit("", "/check"); !strings.Contains(got, "no cookie") {
		t.Errorf("ephemeral profile kept cookie: %s", got)
	}
}
