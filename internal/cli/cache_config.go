package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/pagecache"
)

const defaultCacheSize = "200MB"

func xdgDir(env, fallback string) (string, error) {
	if dir := os.Getenv(env); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, fallback), err
}

// cachePolicy resolves the disk cache policy from the effective max_age and
// max_size settings (flag > env > config > default). An unset max_age is 0
// for dumps and one hour in the TUI.
func cachePolicy(dump, offline, disabled bool, maxAge, maxSize setting) (pagecache.Policy, error) {
	p := pagecache.Policy{Offline: offline}
	if disabled {
		return p, nil
	}
	if maxAge.value == "" {
		if !dump {
			p.MaxAge = time.Hour
		}
	} else {
		d, err := time.ParseDuration(maxAge.value)
		if err != nil || d < 0 {
			if maxAge.source == "flag" {
				return p, errors.New("-max-age must be nonnegative")
			}
			return p, fmt.Errorf("invalid cache max_age %q (%s): use a nonnegative duration", maxAge.value, maxAge.source)
		}
		p.MaxAge = d
	}
	var err error
	p.MaxBytes, err = parseCacheSize(firstNonEmpty(maxSize.value, defaultCacheSize))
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
