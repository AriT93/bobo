package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCacheConfigPrecedence(t *testing.T) {
	resetUI(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	policy := func(t *testing.T, dump bool, set map[string]bool, fv flagValues, env map[string]string) (*settings, func() (time.Duration, int64)) {
		t.Helper()
		s, err := loadSettings(set, fv, func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}
		p, err := cachePolicy(dump, false, false, s.cacheMaxAge, s.cacheMaxSize)
		if err != nil {
			t.Fatal(err)
		}
		return s, func() (time.Duration, int64) { return p.MaxAge, p.MaxBytes }
	}
	for _, dump := range []bool{true, false} {
		_, got := policy(t, dump, map[string]bool{}, flagValues{config: "none"}, nil)
		age, size := got()
		want := time.Hour
		if dump {
			want = 0
		}
		if age != want || size != 200_000_000 {
			t.Fatalf("default policy, dump=%v: %v %d", dump, age, size)
		}
	}
	path := writeConfig(t, "[cache]\nmax_age = '15m'\nmax_size = '2MiB'\n")
	cfgSet := map[string]bool{"config": true}
	_, got := policy(t, true, cfgSet, flagValues{config: path}, nil)
	if age, size := got(); age != 15*time.Minute || size != 2<<20 {
		t.Fatalf("configured policy: %v %d", age, size)
	}
	env := map[string]string{"BOBO_MAX_AGE": "2h", "BOBO_CACHE_MAX_SIZE": "5MB"}
	_, got = policy(t, true, cfgSet, flagValues{config: path}, env)
	if age, size := got(); age != 2*time.Hour || size != 5_000_000 {
		t.Fatalf("environment policy: %v %d", age, size)
	}
	s, got := policy(t, true, map[string]bool{"config": true, "max-age": true}, flagValues{config: path}, env)
	if age, _ := got(); age != 0 || s.cacheMaxAge.source != "flag" {
		t.Fatalf("explicit flag policy: %v %+v", age, s.cacheMaxAge)
	}
	p, err := cachePolicy(true, false, false, setting{}, setting{})
	if err != nil || p.Dir != filepath.Join(os.Getenv("XDG_CACHE_HOME"), "bobo") {
		t.Fatalf("cache dir: %+v %v", p, err)
	}
}

func TestCacheConfigErrors(t *testing.T) {
	for _, tt := range []struct{ body, key string }{
		{"[cache]\nmax_age = 'soon'\n", "cache.max_age"},
		{"[cache]\nmax_age = '-1m'\n", "cache.max_age"},
		{"[cache]\nmax_size = 'lots'\n", "cache.max_size"},
	} {
		resetUI(t)
		path := writeConfig(t, tt.body)
		_, _, err := runCapture(t, "-config", path, "-print-config")
		if exitCode(err) != 2 || !strings.Contains(err.Error(), tt.key) {
			t.Errorf("%q: %v", tt.body, err)
		}
	}
	if _, err := cachePolicy(true, false, false, setting{"-1s", "flag"}, setting{}); err == nil {
		t.Error("negative -max-age accepted")
	}
	if _, err := cachePolicy(true, false, false, setting{"x", "env BOBO_MAX_AGE"}, setting{}); err == nil || !strings.Contains(err.Error(), "BOBO_MAX_AGE") {
		t.Errorf("bad BOBO_MAX_AGE: %v", err)
	}
}
