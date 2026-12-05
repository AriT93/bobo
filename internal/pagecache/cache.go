// Package pagecache stores captured HTML for rendering without a browser.
package pagecache

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"git.turetzky.org/ari/bobo/internal/browser"
)

var ErrMiss = errors.New("not in cache")

// Policy is shared by interactive, private dump, and warm dump loads.
// A zero policy leaves the cache disabled. Offline lookups ignore MaxAge.
type Policy struct {
	Dir      string
	MaxAge   time.Duration
	MaxBytes int64
	Offline  bool
}

type metadata struct {
	RequestedURL string        `json:"requested_url"`
	FinalURL     string        `json:"final_url"`
	FetchedAt    time.Time     `json:"fetched_at"`
	HTTPStatus   int           `json:"http_status"`
	Title        string        `json:"title"`
	Settled      bool          `json:"settled"`
	Elapsed      time.Duration `json:"elapsed_ns"`
	WaitFor      string        `json:"wait_for,omitempty"`
	HTMLHash     string        `json:"html_sha256"`
}

type redirect struct {
	FinalURL  string    `json:"final_url"`
	FetchedAt time.Time `json:"fetched_at"`
}

func key(s string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
}

func pagePath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	// Encode IPv6 literals and any characters unsuitable for a directory.
	host = url.PathEscape(host)
	host = strings.ReplaceAll(host, ":", "%3A")
	if !filepath.IsLocal(host) || host == "." {
		return ""
	}
	return filepath.Join("pages", host, key(raw))
}

func aliasPath(raw string) string {
	return filepath.Join("redirects", key(raw))
}

// Lookup returns a snapshot matching the requested URL, following a saved
// redirect if present. Cache I/O failures are treated as misses.
func (p Policy) Lookup(requested, waitFor string, reload bool) (*browser.Page, error) {
	path := pagePath(requested)
	if p.Dir != "" && path != "" && (p.Offline || (!reload && p.MaxAge > 0)) {
		var hit *browser.Page
		_ = p.withCache(false, func(root *os.Root) error {
			m, ok := readMeta(root, path)
			if alias, found := readRedirect(root, aliasPath(requested)); found && (!ok || alias.FetchedAt.After(m.FetchedAt)) {
				path = pagePath(alias.FinalURL)
				m, ok = readMeta(root, path)
			}
			if !ok || (waitFor != "" && m.WaitFor != waitFor) ||
				(!p.Offline && time.Since(m.FetchedAt) > p.MaxAge) {
				return nil
			}
			html, err := readFile(root, filepath.Join(path, "page.html"))
			if err == nil && key(string(html)) == m.HTMLHash {
				hit = &browser.Page{URL: m.FinalURL, HTML: string(html), Title: m.Title, FetchedAt: m.FetchedAt,
					Elapsed: m.Elapsed, HTTPStatus: m.HTTPStatus, Settled: m.Settled, Cached: true}
			}
			return nil
		})
		if hit != nil {
			return hit, nil
		}
	}
	if p.Offline {
		return nil, ErrMiss
	}
	return nil, nil
}

// Save records an eligible live capture. Cache writes are best effort.
func (p Policy) Save(requested, waitFor string, page *browser.Page) {
	if p.Dir == "" || p.Offline || p.MaxBytes <= 0 || page.CacheExcluded || page.Cached ||
		page.HTTPStatus != 200 || page.FetchedAt.IsZero() || pagePath(requested) == "" {
		return
	}
	path := pagePath(page.URL)
	if path == "" || int64(len(page.HTML)) >= p.MaxBytes {
		return
	}
	m := metadata{RequestedURL: requested, FinalURL: page.URL, FetchedAt: page.FetchedAt,
		HTTPStatus: page.HTTPStatus, Title: page.Title, Settled: page.Settled, Elapsed: page.Elapsed, WaitFor: waitFor,
		HTMLHash: key(page.HTML)}
	meta, err := json.Marshal(m)
	if err != nil {
		return
	}
	var aliasData []byte
	if requested != page.URL {
		aliasData, err = json.Marshal(redirect{FinalURL: page.URL, FetchedAt: page.FetchedAt})
		if err != nil {
			return
		}
	}
	if int64(len(meta)+len(page.HTML)+len(aliasData)) > p.MaxBytes {
		return
	}
	_ = p.withCache(true, func(root *os.Root) error {
		if old, ok := readMeta(root, path); !ok || !old.FetchedAt.After(m.FetchedAt) {
			for _, dir := range []string{"pages", filepath.Dir(path), path} {
				if err := mkdir(root, dir); err != nil {
					return err
				}
			}
			if err := writeFile(root, filepath.Join(path, "page.html"), []byte(page.HTML)); err != nil {
				return err
			}
			if err := writeFile(root, filepath.Join(path, "meta.json"), meta); err != nil {
				return err
			}
		}
		alias := aliasPath(requested)
		oldAlias, _ := readRedirect(root, alias)
		direct, _ := readMeta(root, pagePath(requested))
		if !oldAlias.FetchedAt.After(m.FetchedAt) && !direct.FetchedAt.After(m.FetchedAt) {
			if len(aliasData) == 0 {
				_ = root.Remove(alias)
			} else {
				if err := mkdir(root, "redirects"); err != nil {
					return err
				}
				if err := writeFile(root, alias, aliasData); err != nil {
					return err
				}
			}
		}
		return p.evict(root)
	})
}

type entry struct {
	path string
	at   time.Time
	size int64
	refs []string
}

// Evict by capture time, counting both the captured data and redirect
// records. Keep redirect records only while the target is on disk.
func (p Policy) evict(root *os.Root) error {
	entries := map[string]*entry{}
	var size int64
	for _, host := range list(root, "pages") {
		if !host.IsDir() {
			continue
		}
		parent := filepath.Join("pages", host.Name())
		for _, dir := range list(root, parent) {
			if !dir.IsDir() || !isKey(dir.Name()) {
				continue
			}
			path := filepath.Join(parent, dir.Name())
			removeTemps(root, path)
			m, ok := readMeta(root, path)
			html := fileSize(root, filepath.Join(path, "page.html"))
			if !ok || html < 0 {
				if err := root.RemoveAll(path); err != nil {
					return err
				}
				continue
			}
			n := html + fileSize(root, filepath.Join(path, "meta.json"))
			entries[path] = &entry{path: path, at: m.FetchedAt, size: n}
			size += n
		}
	}
	for _, file := range list(root, "redirects") {
		path := filepath.Join("redirects", file.Name())
		if strings.HasPrefix(file.Name(), ".tmp-") {
			_ = root.Remove(path)
		}
		if !isKey(file.Name()) {
			continue
		}
		alias, ok := readRedirect(root, path)
		e := entries[pagePath(alias.FinalURL)]
		if !ok || e == nil {
			if err := root.Remove(path); err != nil {
				return err
			}
			continue
		}
		e.refs = append(e.refs, path)
		n := fileSize(root, path)
		e.size += n
		size += n
	}
	if size <= p.MaxBytes {
		return nil
	}
	oldest := make([]*entry, 0, len(entries))
	for _, e := range entries {
		oldest = append(oldest, e)
	}
	sort.Slice(oldest, func(i, j int) bool {
		if oldest[i].at.Equal(oldest[j].at) {
			return oldest[i].path < oldest[j].path
		}
		return oldest[i].at.Before(oldest[j].at)
	})
	for _, e := range oldest {
		for _, ref := range e.refs {
			if err := root.Remove(ref); err != nil {
				return err
			}
		}
		if err := root.RemoveAll(e.path); err != nil {
			return err
		}
		_ = root.Remove(filepath.Dir(e.path)) // remove the host directory if empty
		size -= e.size
		if size <= p.MaxBytes {
			break
		}
	}
	return nil
}

func isKey(name string) bool {
	return len(name) == sha256.Size*2 && strings.Trim(name, "0123456789abcdef") == ""
}

func readMeta(root *os.Root, path string) (m metadata, ok bool) {
	if path == "" {
		return m, false
	}
	data, err := readFile(root, filepath.Join(path, "meta.json"))
	if err != nil || json.Unmarshal(data, &m) != nil {
		return m, false
	}
	return m, m.HTTPStatus == 200 && !m.FetchedAt.IsZero() && pagePath(m.FinalURL) == path
}

func readRedirect(root *os.Root, path string) (r redirect, ok bool) {
	data, err := readFile(root, path)
	if err != nil || json.Unmarshal(data, &r) != nil {
		return r, false
	}
	return r, !r.FetchedAt.IsZero() && pagePath(r.FinalURL) != ""
}

// A killed writer can leave a temporary file beside its destination.
func removeTemps(root *os.Root, dir string) {
	for _, file := range list(root, dir) {
		if strings.HasPrefix(file.Name(), ".tmp-") {
			_ = root.Remove(filepath.Join(dir, file.Name()))
		}
	}
}

func (p Policy) withCache(write bool, fn func(*os.Root) error) error {
	if write {
		if err := os.MkdirAll(p.Dir, 0o700); err != nil {
			return err
		}
	}
	info, err := os.Lstat(p.Dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return fmt.Errorf("cache directory is not private: %s", p.Dir)
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	// Closing the file releases the advisory lock across processes.
	flags := os.O_RDONLY
	if write {
		flags = os.O_CREATE | os.O_RDWR
	}
	lock, err := root.OpenFile(".lock", flags, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := lockCache(lock); err != nil {
		return err
	}
	return fn(root)
}

func mkdir(root *os.Root, dir string) error {
	if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := root.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return fmt.Errorf("cache directory is not private: %s", dir)
	}
	return nil
}

func list(root *os.Root, path string) []fs.DirEntry {
	entries, _ := fs.ReadDir(root.FS(), filepath.ToSlash(path))
	return entries
}

func fileSize(root *os.Root, path string) int64 {
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return -1
	}
	return info.Size()
}

func readFile(root *os.Root, path string) ([]byte, error) {
	if fileSize(root, path) < 0 {
		return nil, fs.ErrNotExist
	}
	return root.ReadFile(path)
}

func writeFile(root *os.Root, path string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(path), ".tmp-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, path)
}
