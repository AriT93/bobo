package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCacheConfigPrecedence(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("BOBO_MAX_AGE", "")
	t.Setenv("BOBO_CACHE_MAX_SIZE", "")
	for _, dump := range []bool{true, false} {
		p, err := cachePolicy(dump, false, false, false, 0)
		age := time.Hour
		if dump {
			age = 0
		}
		if err != nil || p.MaxAge != age || p.MaxBytes != 200_000_000 {
			t.Fatalf("default policy, dump=%v: %+v %v", dump, p, err)
		}
	}
	dir := filepath.Join(configDir, "bobo")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[cache]\nmax_age = '15m'\nmax_size = '2MiB'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := cachePolicy(true, false, false, false, 0)
	if err != nil || p.MaxAge != 15*time.Minute || p.MaxBytes != 2<<20 {
		t.Fatalf("configured policy: %+v %v", p, err)
	}
	t.Setenv("BOBO_MAX_AGE", "2h")
	t.Setenv("BOBO_CACHE_MAX_SIZE", "5MB")
	p, err = cachePolicy(true, false, false, false, 0)
	if err != nil || p.MaxAge != 2*time.Hour || p.MaxBytes != 5_000_000 {
		t.Fatalf("environment policy: %+v %v", p, err)
	}
	p, err = cachePolicy(true, false, false, true, 0)
	if err != nil || p.MaxAge != 0 || p.Dir != filepath.Join(os.Getenv("XDG_CACHE_HOME"), "bobo") {
		t.Fatalf("explicit flag policy: %+v %v", p, err)
	}
}
