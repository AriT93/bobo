package lsp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrUntrusted means the user has not allowed language servers in the
// repository of a file. A server runs what the build setup there names, such
// as the build scripts of a Rust crate.
var ErrUntrusted = errors.New("language servers are not allowed in this repository")

// Trust remembers in which repositories language servers may run.
type Trust struct {
	// Path is the file with one directory per line. With "" an answer holds
	// only until bobo exits.
	Path string

	mu     sync.Mutex
	loaded bool
	dirs   map[string]bool
}

func (t *Trust) load() {
	if t.loaded {
		return
	}
	t.loaded = true
	t.dirs = map[string]bool{}
	if t.Path == "" {
		return
	}
	data, _ := os.ReadFile(t.Path) // without the file bobo only asks again
	for line := range strings.SplitSeq(string(data), "\n") {
		if filepath.IsAbs(line) {
			t.dirs[line] = true
		}
	}
}

func (t *Trust) has(dir string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.load()
	return t.dirs[dir]
}

// allow trusts dir, and with keep also in later sessions.
func (t *Trust) allow(dir string, keep bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.load()
	if t.dirs[dir] && !keep {
		return nil
	}
	t.dirs[dir] = true
	if !keep || t.Path == "" || strings.ContainsAny(dir, "\r\n") {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(t.Path), 0o700); err != nil {
		return fmt.Errorf("remember the repository: %w", err)
	}
	f, err := os.OpenFile(t.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("remember the repository: %w", err)
	}
	_, err = f.WriteString(dir + "\n")
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("remember the repository: %w", err)
	}
	return nil
}

// repository returns the directory that an answer for path covers: that of
// the nearest repository, or else the workspace root. Links are resolved, so
// a repository cannot borrow the answer for another one.
func repository(path string, markers []string) (string, error) {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if path, err = filepath.Abs(path); err != nil {
		return "", err
	}
	// Some people keep their whole home directory in git. That is no reason to
	// trust what they download into it.
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	for d := filepath.Dir(path); d != home; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return Root(path, markers), nil
}

// Untrusted returns the repository that the user has to allow before a
// language server can read path, or "" if there is nothing to ask.
func (m *Manager) Untrusted(lang, path string) string {
	s, err := m.installed(lang)
	if err != nil {
		return "" // the request says what is missing
	}
	dir, err := repository(path, s.Markers)
	if err != nil || m.trust().has(dir) {
		return ""
	}
	return dir
}

// Allow lets language servers run in dir, a result of Untrusted. An error
// means that the answer is not kept for later sessions.
func (m *Manager) Allow(dir string) error { return m.trust().allow(dir, true) }

// follow trusts the places a server in a trusted repository answered with,
// such as the standard library, until bobo exits. The build of that
// repository uses them already.
func (m *Manager) follow(s Server, locs []Location) {
	seen := map[string]bool{}
	for _, loc := range locs {
		path := URIPath(loc.URI)
		if path == "" || seen[filepath.Dir(path)] {
			continue
		}
		seen[filepath.Dir(path)] = true
		if dir, err := repository(path, s.Markers); err == nil {
			_ = m.trust().allow(dir, false) // writes nothing
		}
	}
}

func (m *Manager) trust() *Trust {
	if m.Trust != nil {
		return m.Trust
	}
	return &m.session
}
