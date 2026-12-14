// Package resume stores the last safe URL for a Rex resume ID.
package resume

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/safefile"
	"git.turetzky.org/bobo/bobo/internal/urlpersist"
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
	if urlpersist.Callback(rawURL) {
		return s.Delete(id)
	}
	return s.write(id, []byte(urlpersist.Safe(rawURL)))
}

// SaveTabs stores every open tab URL. A plain URL remains readable for
// compatibility with earlier single-page resume files.
func (s *Store) SaveTabs(id string, urls []string) error {
	if len(urls) == 0 || len(urls) > 64 {
		return errors.New("resume needs between one and 64 tabs")
	}
	safeURLs := make([]string, 0, len(urls))
	for _, u := range urls {
		if urlpersist.Callback(u) {
			continue
		}
		u = urlpersist.Safe(u)
		if err := validURL(u); err != nil {
			return err
		}
		safeURLs = append(safeURLs, u)
	}
	if len(safeURLs) == 0 {
		return s.Delete(id)
	}
	b, err := json.Marshal(struct {
		Version int      `json:"version"`
		URLs    []string `json:"urls"`
	}{1, safeURLs})
	if err != nil {
		return err
	}
	return s.write(id, b)
}

func (s *Store) write(id string, body []byte) error {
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
	return safefile.Replace(p, func(w io.Writer) error {
		_, err := w.Write(body)
		return err
	})
}

// LoadTabs returns all saved URLs, or one URL for a legacy resume file.
func (s *Store) LoadTabs(id string) ([]string, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 64<<10 {
		return nil, errors.New("invalid resume file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var session struct {
		Version int      `json:"version"`
		URLs    []string `json:"urls"`
	}
	if json.Unmarshal(b, &session) == nil && session.Version == 1 {
		if len(session.URLs) == 0 || len(session.URLs) > 64 {
			return nil, errors.New("invalid resume tabs")
		}
		for _, u := range session.URLs {
			if err := validURL(u); err != nil {
				return nil, err
			}
		}
		return session.URLs, nil
	}
	u := strings.TrimSpace(string(b))
	if err := validURL(u); err != nil {
		return nil, err
	}
	return []string{u}, nil
}

func validURL(raw string) error {
	if raw == "" || strings.ContainsAny(raw, "\x00\r\n") {
		return errors.New("invalid resume URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" {
		return errors.New("invalid resume URL")
	}
	return nil
}

func (s *Store) Load(id string) (string, error) {
	urls, err := s.LoadTabs(id)
	if err != nil {
		return "", err
	}
	return urls[0], nil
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
