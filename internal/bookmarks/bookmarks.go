// Package bookmarks stores the pages a reader wants to keep close.
package bookmarks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/AriT93/bobo/internal/filelock"
	"github.com/AriT93/bobo/internal/history"
)

type Item struct {
	URL   string    `json:"url"`
	Title string    `json:"title"`
	Added time.Time `json:"added"`
}
type Store struct {
	path    string
	private bool
	mu      sync.Mutex
}

func New(path string, private bool) *Store { return &Store{path: path, private: private} }
func DefaultPath() (string, error) {
	d, e := history.StateDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(d, "bookmarks.json"), nil
}
func (s *Store) List() ([]Item, error) {
	if s == nil || s.path == "" || s.private {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, e := s.lock()
	if e != nil {
		return nil, e
	}
	defer lock.Close()
	b, e := os.ReadFile(s.path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var a []Item
	if e = json.Unmarshal(b, &a); e != nil {
		return nil, fmt.Errorf("bookmarks: %w", e)
	}
	a = unique(a)
	sort.SliceStable(a, func(i, j int) bool { return a[i].Added.After(a[j].Added) })
	return a, nil
}

// Add inserts a bookmark once, preserving the original added time on duplicates.
func (s *Store) Add(item Item) (bool, error) {
	if s == nil || s.path == "" || s.private {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := s.lock()
	if err != nil {
		return false, err
	}
	defer lock.Close()
	a, err := s.readLocked()
	if err != nil {
		return false, err
	}
	a = unique(a)
	for _, old := range a {
		if old.URL == item.URL {
			return false, nil
		}
	}
	if !history.Recordable(item.URL) {
		return false, errors.New("bookmarks: URL is empty, invalid, or contains user information")
	}
	if item.Added.IsZero() {
		item.Added = time.Now()
	}
	a = append(a, item)
	return true, s.save(a)
}
func (s *Store) Toggle(url, title string, now time.Time) (bool, error) {
	if s == nil || s.path == "" || s.private {
		return false, nil
	}
	if !history.Recordable(url) {
		return false, errors.New("bookmarks: URL is empty, invalid, or contains user information")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, e := s.lock()
	if e != nil {
		return false, e
	}
	defer lock.Close()
	b, e := os.ReadFile(s.path)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return false, e
	}
	var a []Item
	if len(b) > 0 {
		if e = json.Unmarshal(b, &a); e != nil {
			return false, e
		}
	}
	found := false
	out := a[:0]
	for _, x := range a {
		if x.URL == url {
			found = true
			continue
		}
		out = append(out, x)
	}
	if found {
		return false, s.save(out)
	}
	a = append(a, Item{URL: url, Title: title, Added: now})
	return true, s.save(a)
}
func (s *Store) Remove(url string) error {
	if s == nil || s.path == "" || s.private {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, e := s.lock()
	if e != nil {
		return e
	}
	defer lock.Close()
	b, e := os.ReadFile(s.path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	var a []Item
	if e = json.Unmarshal(b, &a); e != nil {
		return e
	}
	a = unique(a)
	out := a[:0]
	for _, x := range a {
		if x.URL != url {
			out = append(out, x)
		}
	}
	return s.save(out)
}
func (s *Store) save(a []Item) error {
	if e := os.MkdirAll(filepath.Dir(s.path), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(a, "", "  ")
	if e != nil {
		return e
	}
	b = append(b, '\n')
	f, e := os.CreateTemp(filepath.Dir(s.path), ".bookmarks-*.json")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e != nil {
		f.Close()
		return e
	}
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), s.path)
}

func (s *Store) readLocked() ([]Item, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var a []Item
	if len(b) > 0 {
		if err = json.Unmarshal(b, &a); err != nil {
			return nil, fmt.Errorf("bookmarks: %w", err)
		}
	}
	return unique(a), nil
}

func (s *Store) lock() (*os.File, error) {
	return filelock.Lock(s.path, 2*time.Second)
}

func unique(a []Item) []Item {
	seen := make(map[string]bool, len(a))
	out := make([]Item, 0, len(a))
	for _, x := range a {
		if x.URL == "" || seen[x.URL] {
			continue
		}
		seen[x.URL] = true
		out = append(out, x)
	}
	return out
}
