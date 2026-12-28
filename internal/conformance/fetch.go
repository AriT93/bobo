package conformance

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Source is an upstream git repository pinned to one commit.
type Source struct {
	Name   string
	URL    string
	Commit string
	Paths  []string // directories to check out
}

// CacheDir returns $CONFORMANCE_CACHE, or bobo-conformance in the user
// cache directory.
func CacheDir() (string, error) {
	if d := os.Getenv("CONFORMANCE_CACHE"); d != "" {
		return filepath.Abs(d)
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "bobo-conformance"), nil
}

// Fetch returns a checkout of the pinned commit under cache, fetching it with
// a shallow sparse clone if needed. It fails if the checkout is at another
// commit or has been modified.
func (s Source) Fetch(cache string) (string, error) {
	dir := filepath.Join(cache, s.Name+"-"+s.Commit)
	git := func(args ...string) (string, error) {
		base := []string{"-C", dir, "-c", "core.autocrlf=false", "-c", "core.longpaths=true"}
		cmd := exec.Command("git", append(base, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(string(out)), nil
	}
	// The marker is written last, so an interrupted fetch is repeated. It has
	// the directories, so that a checkout from before a new one was added is not
	// used.
	marker := filepath.Join(dir, ".git", "bobo-fetched")
	paths := strings.Join(s.Paths, "\n")
	if got, err := os.ReadFile(marker); err != nil || string(got) != paths {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		for _, args := range [][]string{
			{"init", "-q"},
			{"config", "remote.origin.url", s.URL},
			append([]string{"sparse-checkout", "set"}, s.Paths...),
			{"fetch", "-q", "--depth=1", "--filter=blob:none", "origin", s.Commit},
			{"checkout", "-q", "--force", "--detach", s.Commit},
		} {
			if _, err := git(args...); err != nil {
				return "", fmt.Errorf("fetch %s: %w", s.Name, err)
			}
		}
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if head != s.Commit {
		return "", fmt.Errorf("%s is at %s, want %s; remove it and retry", dir, head, s.Commit)
	}
	changed, err := git("status", "--porcelain")
	if err != nil {
		return "", err
	}
	if changed != "" {
		return "", fmt.Errorf("%s has local changes; remove it and retry", dir)
	}
	return dir, os.WriteFile(marker, []byte(paths), 0o644)
}
