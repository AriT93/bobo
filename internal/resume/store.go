// Package resume stores the last safe URL for a Rex resume ID.
package resume

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

type Store struct{ dir string }

func New(dir string) *Store { return &Store{dir: dir} }

func NewID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func ValidID(id string) bool { return idPattern.MatchString(id) }

func (s *Store) path(id string) (string, error) {
	if !ValidID(id) {
		return "", errors.New("resume ID must be 16 lowercase hex characters")
	}
	return filepath.Join(s.dir, id), nil
}

func (s *Store) Save(id, rawURL string) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err = os.Chmod(s.dir, 0o700); err != nil {
		return err
	}
	if err = os.WriteFile(p, []byte(rawURL), 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

func (s *Store) Load(id string) (string, error) {
	p, err := s.path(id)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 64<<10 {
		return "", errors.New("invalid resume file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	u := strings.TrimSpace(string(b))
	if u == "" || strings.ContainsAny(u, "\x00\r\n") {
		return "", errors.New("invalid resume URL")
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme == "" {
		return "", errors.New("invalid resume URL")
	}
	return u, nil
}

func (s *Store) Delete(id string) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Store) Prune(now time.Time) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !ValidID(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > 30*24*time.Hour {
			if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil {
				return fmt.Errorf("remove expired resume file: %w", err)
			}
		}
	}
	return nil
}
