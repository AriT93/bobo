// Package tour keeps a read-later queue: links queued now and read one by
// one later, oldest first.
//
// The queue lives in an append-only TSV log so that several bobo processes
// can change it at once. Each change is one line written with a single
// O_APPEND write, with four tab-separated fields: op, unix_ts, url, title.
// Op "+" queues url at the tail unless it is already queued. Op "-"
// removes url from the queue; its title is empty.
//
// Replaying the log in order gives the queue. A process never rewrites
// lines it did not read, so an append from `bobo -later` while the TUI pops
// an item is not lost. Compact shortens the log when it grows.
package tour

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"git.turetzky.org/bobo/bobo/internal/history"
)

// CompactAt is the line count above which Compact rewrites the log.
const CompactAt = 1000

// Item is one queued page.
type Item struct {
	Time  time.Time
	URL   string
	Title string // link text when queued from a page; may be empty
}

// Store is one tour file. A nil Store is an empty queue that drops writes.
type Store struct {
	path string
	mu   sync.Mutex
}

// New returns a store for the file at path.
func New(path string) *Store { return &Store{path: path} }

// DefaultPath is tour.tsv in bobo's state directory.
func DefaultPath() (string, error) {
	dir, err := history.StateDir()
	if err != nil {
		return "", fmt.Errorf("tour: %w", err)
	}
	return filepath.Join(dir, "tour.tsv"), nil
}

// Path returns the file the store uses.
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) off() bool { return s == nil || s.path == "" }

// Queueable reports whether u may be queued: a URL without user name or
// password, and without characters that would break the file format.
func Queueable(u string) bool {
	return history.Recordable(u) && !strings.ContainsFunc(u, unicode.IsControl)
}

// Add queues items at the tail in order. URLs already queued, repeated in
// items, or not Queueable are skipped. It returns how many were added and
// the queue length afterwards.
func (s *Store) Add(items []Item) (added, total int, err error) {
	if s.off() {
		return 0, 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q, err := s.load()
	if err != nil {
		return 0, 0, err
	}
	seen := make(map[string]bool, len(q)+len(items))
	for _, it := range q {
		seen[it.URL] = true
	}
	var sb strings.Builder
	for _, it := range items {
		if !Queueable(it.URL) || seen[it.URL] {
			continue
		}
		seen[it.URL] = true
		sb.WriteString(addLine(it))
		added++
	}
	if added > 0 {
		if err := s.appendRaw(sb.String()); err != nil {
			return 0, len(q), err
		}
	}
	return added, len(q) + added, nil
}

// Pop removes the head of the queue and returns it. ok is false when the
// queue is empty. left is the queue length afterwards.
func (s *Store) Pop() (it Item, left int, ok bool, err error) {
	if s.off() {
		return Item{}, 0, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q, err := s.load()
	if err != nil || len(q) == 0 {
		return Item{}, 0, false, err
	}
	line := "-\t" + strconv.FormatInt(time.Now().Unix(), 10) + "\t" + q[0].URL + "\t\n"
	if err := s.appendRaw(line); err != nil {
		return Item{}, len(q), false, err
	}
	return q[0], len(q) - 1, true, nil
}

// List returns the queue, head first. A missing file is an empty queue.
func (s *Store) List() ([]Item, error) {
	if s.off() {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q, err := s.load()
	return q, err
}

// Len returns the queue length, or 0 when the file cannot be read.
func (s *Store) Len() int {
	q, _ := s.List()
	return len(q)
}

// Clear deletes the file. A missing file is not an error.
func (s *Store) Clear() error {
	if s.off() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("tour: %w", err)
	}
	return nil
}

// Compact rewrites the log as one "+" line per queued item when it has
// more than CompactAt lines. The new file replaces the old one atomically.
// Lines another process appended to the old file while it was rewritten
// are copied over afterwards.
func (s *Store) Compact() error {
	if s.off() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	if bytes.Count(data, []byte("\n")) <= CompactAt {
		return nil
	}
	var sb strings.Builder
	for _, it := range replay(data) {
		sb.WriteString(addLine(it))
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".tour-*.tsv")
	if err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("tour: %w", err)
	}
	if _, err := tmp.WriteString(sb.String()); err != nil {
		tmp.Close()
		return fmt.Errorf("tour: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	// f still reads the old file; anything past what was read was appended
	// during the rewrite.
	late, err := io.ReadAll(f)
	if err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	if len(late) > 0 {
		return s.appendRaw(string(late))
	}
	return nil
}

// load replays the file into the queue.
func (s *Store) load() ([]Item, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("tour: %w", err)
	}
	return replay(data), nil
}

// appendRaw writes text to the file in one O_APPEND write, creating the
// file (0600, in a 0700 directory) when needed.
func (s *Store) appendRaw(text string) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("tour: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return fmt.Errorf("tour: %w", err)
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return fmt.Errorf("tour: %w", err)
	}
	return f.Close()
}

func replay(data []byte) []Item {
	var q []Item
	pos := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 4 || f[2] == "" {
			continue
		}
		ts, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch u := f[2]; f[0] {
		case "+":
			if !pos[u] {
				pos[u] = true
				q = append(q, Item{Time: time.Unix(ts, 0), URL: u, Title: f[3]})
			}
		case "-":
			if pos[u] {
				delete(pos, u)
				for i := range q {
					if q[i].URL == u {
						q = append(q[:i], q[i+1:]...)
						break
					}
				}
			}
		}
	}
	return q
}

func addLine(it Item) string {
	t := it.Time
	if t.IsZero() {
		t = time.Now()
	}
	return "+\t" + strconv.FormatInt(t.Unix(), 10) + "\t" + it.URL + "\t" + cleanTitle(it.Title) + "\n"
}

// cleanTitle keeps a title on one line with no tabs or control characters.
func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
