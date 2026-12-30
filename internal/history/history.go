// Package history keeps the pages visited in the TUI across runs, with the
// reading position on each, in an append-only TSV file.
//
// Each line is "unix_ts\turl\ttitle\tline\tanchor". Backslash, tab, newline
// and carriage return in a field are escaped as \\, \t, \n and \r. Other
// control characters are dropped. An optional sixth field records the
// number of visits represented by a position update or compacted entry.
package history

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/AriT93/bobo/internal/filelock"
	"github.com/AriT93/bobo/internal/safefile"
	"github.com/AriT93/bobo/internal/urlpersist"
)

// CompactAt is the line count above which Compact rewrites the file.
const CompactAt = 5000

// Entry is one visit, or the position saved on leaving a page.
type Entry struct {
	Time   time.Time
	URL    string
	Title  string
	Line   int    // top visible document line
	Anchor string // first 40 characters of that line

	visitDelta int // visits minus one; legacy records represent one visit
}

// Store reads and writes one history file. A nil or private Store does
// nothing: reads return no entries and writes are dropped.
type Store struct {
	path    string
	private bool
	mu      sync.Mutex
}

// New returns a store for the file at path. With private set, it never
// touches the file.
func New(path string, private bool) *Store {
	return &Store{path: path, private: private}
}

// StateDir is bobo's state directory: $XDG_STATE_HOME/bobo, or
// ~/.local/state/bobo. Files in it are 0600 in a 0700 directory.
func StateDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("state dir: %w", err)
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "bobo"), nil
}

// DefaultPath is history.tsv in StateDir.
func DefaultPath() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", fmt.Errorf("history: %w", err)
	}
	return filepath.Join(dir, "history.tsv"), nil
}

func (s *Store) off() bool { return s == nil || s.private || s.path == "" }

// Path returns the file the store uses.
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Recordable reports whether u may be stored: it must parse and carry no
// user name or password.
func Recordable(u string) bool {
	p, err := url.Parse(u)
	return u != "" && err == nil && p.User == nil && !urlpersist.Callback(u)
}

// Append adds e to the file, creating it (0600, in a 0700 directory) when
// needed. URLs with userinfo are skipped.
func (s *Store) Append(e Entry) error {
	if s.off() || !Recordable(e.URL) {
		return nil
	}
	e.URL = urlpersist.Safe(e.URL)
	if len(e.URL) > 64<<10 {
		return nil
	}
	e.Title = truncateRunes(e.Title, 4<<10)
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := filelock.Lock(s.path, 2*time.Second)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	defer lock.Close()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := safefile.Append(s.path, []byte(format(e))); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

// SavePosition records a reading position without counting another visit.
func (s *Store) SavePosition(e Entry) error {
	e.visitDelta = -1
	return s.Append(e)
}

// Stats is a URL's latest history entry and the visits represented in the file.
type Stats struct {
	Entry
	Visits int
}

// Stats returns one row per URL, newest first.
func (s *Store) Stats() ([]Stats, error) {
	all, err := s.Load()
	if err != nil {
		return nil, err
	}
	return statsPerURL(all), nil
}

func statsPerURL(all []Entry) []Stats {
	visits := make(map[string]int)
	for _, e := range all {
		visits[e.URL] += e.visitDelta + 1
	}
	latest := latestPerURL(all)
	out := make([]Stats, 0, len(latest))
	for i := len(latest) - 1; i >= 0; i-- {
		e := latest[i]
		out = append(out, Stats{Entry: e, Visits: visits[e.URL]})
	}
	return out
}

// Load returns every entry in file order. A missing file is no entries.
// Malformed lines are skipped.
func (s *Store) Load() ([]Entry, error) {
	if s.off() {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := filelock.Lock(s.path, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	defer lock.Close()
	return s.load()
}

func (s *Store) load() ([]Entry, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	var out []Entry
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if e, ok := parse(string(line)); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func truncateRunes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	end := 0
	for _, r := range s {
		n := len(string(r))
		if end+n > limit {
			break
		}
		end += n
	}
	return s[:end]
}

// Latest returns the newest entry for each URL, newest first.
func (s *Store) Latest() ([]Entry, error) {
	all, err := s.Load()
	if err != nil {
		return nil, err
	}
	return newestFirst(latestPerURL(all)), nil
}

// Last returns the newest entry for u.
func (s *Store) Last(u string) (Entry, bool) {
	all, err := s.Load()
	if err != nil {
		return Entry{}, false
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].URL == u {
			return all[i], true
		}
	}
	return Entry{}, false
}

// Compact rewrites the file with only the newest entry per URL when it has
// more than CompactAt lines. The rewrite replaces the file atomically.
func (s *Store) Compact() error {
	if s.off() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := filelock.Lock(s.path, 2*time.Second)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	defer lock.Close()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if bytes.Count(data, []byte("\n")) <= CompactAt {
		return nil
	}
	all, err := s.load()
	if err != nil {
		return err
	}
	var sb strings.Builder
	stats := statsPerURL(all)
	for i := len(stats) - 1; i >= 0; i-- {
		e := stats[i].Entry
		e.visitDelta = stats[i].Visits - 1
		sb.WriteString(format(e))
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".history-*.tsv")
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("history: %w", err)
	}
	if _, err := tmp.WriteString(sb.String()); err != nil {
		tmp.Close()
		return fmt.Errorf("history: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

// Clear deletes the file. A missing file is not an error.
func (s *Store) Clear() error {
	if s.off() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := filelock.Lock(s.path, 2*time.Second)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	defer lock.Close()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

// latestPerURL keeps the last entry for each URL, in file order of those
// last entries.
func latestPerURL(all []Entry) []Entry {
	last := map[string]int{}
	for i, e := range all {
		last[e.URL] = i
	}
	out := make([]Entry, 0, len(last))
	for i, e := range all {
		if last[e.URL] == i {
			out = append(out, e)
		}
	}
	return out
}

func newestFirst(es []Entry) []Entry {
	out := make([]Entry, len(es))
	for i, e := range es {
		out[len(es)-1-i] = e
	}
	return out
}

// Match returns up to n entries whose title or URL contains every
// whitespace-separated word of query, ignoring case. entries should be
// newest first; the order is kept. An empty query matches nothing.
func Match(entries []Entry, query string, n int) []Entry {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 || n <= 0 {
		return nil
	}
	var out []Entry
	for _, e := range entries {
		hay := strings.ToLower(e.Title + " " + e.URL)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, e)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

func format(e Entry) string {
	fields := []string{
		strconv.FormatInt(e.Time.Unix(), 10),
		escape(e.URL), escape(e.Title),
		strconv.Itoa(max(e.Line, 0)), escape(e.Anchor),
	}
	if e.visitDelta != 0 {
		fields = append(fields, strconv.Itoa(e.visitDelta+1))
	}
	return strings.Join(fields, "\t") + "\n"
}

func parse(line string) (Entry, bool) {
	f := strings.Split(line, "\t")
	if len(f) != 5 && len(f) != 6 {
		return Entry{}, false
	}
	ts, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil {
		return Entry{}, false
	}
	n, err := strconv.Atoi(f[3])
	if err != nil || n < 0 {
		return Entry{}, false
	}
	u := unescape(f[1])
	if u == "" {
		return Entry{}, false
	}
	e := Entry{Time: time.Unix(ts, 0), URL: u, Title: unescape(f[2]), Line: n, Anchor: unescape(f[4])}
	if len(f) == 6 {
		visits, err := strconv.Atoi(f[5])
		if err != nil || visits < 0 {
			return Entry{}, false
		}
		e.visitDelta = visits - 1
	}
	return e, true
}

// escape encodes the field separators and drops other control characters,
// which page titles can carry and a terminal would interpret.
func escape(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			sb.WriteString(`\\`)
		case '\t':
			sb.WriteString(`\t`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		default:
			if !unicode.IsControl(r) {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			sb.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 't':
			sb.WriteByte('\t')
		case 'n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		default:
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}
