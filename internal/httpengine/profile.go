package httpengine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/AriT93/bobo/engine/fetch"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/privatedir"
	"github.com/AriT93/bobo/internal/safefile"
)

const (
	// marker names a directory as this engine's profile.
	marker     = privatedir.HTTPMarker
	cookieFile = "cookies.json"
	lockFile   = "lock"
	// maxCookieFile bounds what is read back from a profile.
	maxCookieFile = 32 << 20
)

// DefaultProfileDir is where "-profile default" keeps the profile. It is not
// Chrome's directory.
func DefaultProfileDir() (string, error) {
	base, err := privatedir.StateBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "http-profile"), nil
}

// ResolveProfile turns a -profile value into a private directory. A
// directory with other files in it, such as a Chrome profile, is refused.
func ResolveProfile(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	dir := v
	if v == "default" {
		var err error
		if dir, err = DefaultProfileDir(); err != nil {
			return "", err
		}
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		if _, err := os.Lstat(filepath.Join(dir, marker)); errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("profile dir: %s is not an http engine profile; use an empty or new directory", dir)
		}
	}
	if err := privatedir.Ensure(dir, "profile dir"); err != nil {
		return "", err
	}
	path := filepath.Join(dir, marker)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		if err := safefile.Replace(path, func(io.Writer) error { return nil }); err != nil {
			return "", fmt.Errorf("profile dir: %w", err)
		}
	}
	return dir, nil
}

// cookieStore keeps the persistent cookies of a profile.
type cookieStore struct{ path string }

func (s cookieStore) Load() ([]fetch.StoredCookie, error) {
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read profile cookies: %w", err)
	}
	defer f.Close()
	var cookies []fetch.StoredCookie
	if err := json.NewDecoder(io.LimitReader(f, maxCookieFile)).Decode(&cookies); err != nil {
		// A damaged file must not stop every load. Start over.
		return nil, nil
	}
	return cookies, nil
}

func (s cookieStore) Save(cookies []fetch.StoredCookie) error {
	return safefile.Replace(s.path, func(w io.Writer) error { return json.NewEncoder(w).Encode(cookies) })
}

// openProfile locks dir and returns its cookie jar.
func openProfile(dir string) (*fetch.Jar, func(), error) {
	dir, err := ResolveProfile(dir)
	if err != nil {
		return nil, nil, err
	}
	unlock, owner, err := lockProfile(dir)
	if err != nil {
		return nil, nil, err
	}
	if owner != nil {
		return nil, nil, owner
	}
	jar, err := fetch.NewJar(cookieStore{filepath.Join(dir, cookieFile)}, false)
	if err != nil {
		unlock()
		return nil, nil, err
	}
	return jar, unlock, nil
}

// CheckProfileInUse names the process holding the profile in dir, if any.
func CheckProfileInUse(dir string) (*engine.ProfileInUseError, error) {
	return profileOwner(dir)
}
