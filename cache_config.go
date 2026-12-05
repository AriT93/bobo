package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"git.turetzky.org/ari/bobo/internal/pagecache"
)

func xdgDir(env, fallback string) (string, error) {
	if dir := os.Getenv(env); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, fallback), err
}

func cachePolicy(dump, offline, disabled, maxAgeSet bool, maxAge time.Duration) (pagecache.Policy, error) {
	p := pagecache.Policy{Offline: offline}
	if maxAge < 0 {
		return p, errors.New("-max-age must be nonnegative")
	}
	if disabled {
		return p, nil
	}
	configDir, err := xdgDir("XDG_CONFIG_HOME", ".config")
	if err != nil {
		return p, err
	}
	var cfg struct {
		Cache struct {
			MaxAge  string `toml:"max_age"`
			MaxSize string `toml:"max_size"`
		}
	}
	if _, err := toml.DecodeFile(filepath.Join(configDir, "bobo", "config.toml"), &cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, fmt.Errorf("read bobo config: %w", err)
	}
	if !maxAgeSet {
		if value := firstNonEmpty(os.Getenv("BOBO_MAX_AGE"), cfg.Cache.MaxAge); value != "" {
			maxAge, err = time.ParseDuration(value)
			if err != nil || maxAge < 0 {
				return p, fmt.Errorf("invalid cache max_age %q: use a nonnegative duration", value)
			}
		} else if !dump {
			maxAge = time.Hour
		}
	}
	p.MaxAge = maxAge
	value := firstNonEmpty(os.Getenv("BOBO_CACHE_MAX_SIZE"), cfg.Cache.MaxSize, "200MB")
	p.MaxBytes, err = parseCacheSize(value)
	if err != nil {
		return p, err
	}
	dir, err := xdgDir("XDG_CACHE_HOME", ".cache")
	p.Dir = filepath.Join(dir, "bobo")
	return p, err
}

func parseCacheSize(raw string) (int64, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	for _, unit := range []struct {
		suffix string
		bytes  int64
	}{
		{"GIB", 1 << 30}, {"MIB", 1 << 20}, {"KIB", 1 << 10},
		{"GB", 1_000_000_000}, {"MB", 1_000_000}, {"KB", 1_000}, {"B", 1}, {"", 1},
	} {
		n, ok := strings.CutSuffix(value, unit.suffix)
		if !ok {
			continue
		}
		size, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil || size <= 0 || size > (1<<63-1)/unit.bytes {
			return 0, fmt.Errorf("invalid cache max_size %q: use a positive size such as 200MB", raw)
		}
		return size * unit.bytes, nil
	}
	return 0, fmt.Errorf("invalid cache max_size %q", raw)
}
