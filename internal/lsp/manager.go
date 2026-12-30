package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const shutdownWait = 2 * time.Second

var timeAfter = time.After

// Server describes how to run a language server for one language.
type Server struct {
	Command    []string // argv; the first word must be on PATH
	LanguageID string   // LSP languageId for didOpen
	// Markers are files whose directory is the workspace root, nearest
	// first. With none found the file's own directory is the root.
	Markers []string
	// Shared runs one process for every root. gopls makes a view for each
	// module it is shown, so one process serves the project, the standard
	// library and the module cache.
	Shared bool
}

// Defaults maps chroma language aliases, as docs.Meta.Lang names them, to
// the usual server for that language.
var Defaults = map[string]Server{
	"go":     {Command: []string{"gopls"}, LanguageID: "go", Markers: []string{"go.work", "go.mod"}, Shared: true},
	"c":      {Command: []string{"clangd"}, LanguageID: "c", Markers: []string{"compile_commands.json", "compile_flags.txt", ".clangd", ".git"}},
	"cpp":    {Command: []string{"clangd"}, LanguageID: "cpp", Markers: []string{"compile_commands.json", "compile_flags.txt", ".clangd", ".git"}},
	"rust":   {Command: []string{"rust-analyzer"}, LanguageID: "rust", Markers: []string{"Cargo.toml"}},
	"python": {Command: []string{"pyright-langserver", "--stdio"}, LanguageID: "python", Markers: []string{"pyproject.toml", "setup.py", "setup.cfg", ".git"}},
	"ts":     {Command: []string{"typescript-language-server", "--stdio"}, LanguageID: "typescript", Markers: []string{"tsconfig.json", "package.json", ".git"}},
	"js":     {Command: []string{"typescript-language-server", "--stdio"}, LanguageID: "javascript", Markers: []string{"jsconfig.json", "package.json", ".git"}},
	"jsx":    {Command: []string{"typescript-language-server", "--stdio"}, LanguageID: "javascriptreact", Markers: []string{"jsconfig.json", "package.json", ".git"}},
	"rb":     {Command: []string{"solargraph", "stdio"}, LanguageID: "ruby", Markers: []string{"Gemfile", ".solargraph.yml", ".git"}},
	"zig":    {Command: []string{"zls"}, LanguageID: "zig", Markers: []string{"build.zig"}},
	"lua":    {Command: []string{"lua-language-server"}, LanguageID: "lua", Markers: []string{".luarc.json", ".git"}},
}

// ErrNoServer means no language server is configured or installed for a
// language.
var ErrNoServer = errors.New("no language server")

// Manager starts language servers on demand and keeps them for reuse.
type Manager struct {
	// Servers overrides or extends Defaults, by chroma alias.
	Servers map[string]Server
	// Log receives server stderr; nil discards it.
	Log io.Writer
	// Trust keeps the repositories where servers may run. Without it an
	// answer holds until bobo exits.
	Trust *Trust

	session Trust
	mu      sync.Mutex
	clients map[string]*Client
	closed  bool
}

func (m *Manager) server(lang string) (Server, bool) {
	if s, ok := m.Servers[lang]; ok {
		return s, len(s.Command) > 0
	}
	s, ok := Defaults[lang]
	return s, ok
}

// WorkspaceRoot returns the workspace root configured for lang and path.
func (m *Manager) WorkspaceRoot(lang, path string) string {
	s, ok := m.server(lang)
	if !ok {
		return filepath.Dir(path)
	}
	return Root(path, s.Markers)
}

// installed returns the server for lang if its program is there.
func (m *Manager) installed(lang string) (Server, error) {
	s, ok := m.server(lang)
	if !ok {
		return s, fmt.Errorf("%w for %s", ErrNoServer, lang)
	}
	if _, err := exec.LookPath(s.Command[0]); err != nil {
		return s, fmt.Errorf("%w for %s: %s is not installed", ErrNoServer, lang, s.Command[0])
	}
	return s, nil
}

// client returns the running server for path, starting it if needed. A
// running server loads the project of each file it is shown, so the
// repository must be trusted in both cases.
func (m *Manager) client(ctx context.Context, lang, path string) (*Client, Server, error) {
	s, err := m.installed(lang)
	if err != nil {
		return nil, s, err
	}
	dir, err := repository(path, s.Markers)
	if err != nil {
		return nil, s, err
	}
	if !m.trust().has(dir) {
		return nil, s, ErrUntrusted
	}
	root := Root(path, s.Markers)
	key := strings.Join(s.Command, "\x00")
	if !s.Shared {
		key += "\x00" + root
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, s, ErrClosed
	}
	if c := m.clients[key]; c != nil && !c.isDone() {
		return c, s, nil
	}
	stderr := m.Log
	if stderr == nil {
		stderr = io.Discard
	}
	c, err := Start(ctx, s.Command, root, stderr)
	if err != nil {
		return nil, s, err
	}
	if m.clients == nil {
		m.clients = map[string]*Client{}
	}
	m.clients[key] = c
	return c, s, nil
}

// Definition asks the server for lang where the symbol at a zero-based
// line and UTF-16 column of the file at path is defined. text is the file
// content bobo shows.
func (m *Manager) Definition(ctx context.Context, lang, path, text string, pos Position) ([]Location, error) {
	c, s, err := m.client(ctx, lang, path)
	if err != nil {
		return nil, err
	}
	uri := FileURI(path)
	if err := c.Open(uri, s.LanguageID, text); err != nil {
		return nil, err
	}
	locs, err := c.Definition(ctx, uri, pos)
	m.follow(s, locs)
	return locs, err
}

// References asks the server for references to a symbol in path.
func (m *Manager) References(ctx context.Context, lang, path, text string, pos Position) ([]Location, error) {
	c, s, err := m.client(ctx, lang, path)
	if err != nil {
		return nil, err
	}
	uri := FileURI(path)
	if err := c.Open(uri, s.LanguageID, text); err != nil {
		return nil, err
	}
	locs, err := c.References(ctx, uri, pos)
	m.follow(s, locs)
	return locs, err
}

// DocumentLinks asks the server for links in path.
func (m *Manager) DocumentLinks(ctx context.Context, lang, path, text string) ([]DocumentLink, error) {
	c, s, err := m.client(ctx, lang, path)
	if err != nil {
		return nil, err
	}
	uri := FileURI(path)
	if err := c.Open(uri, s.LanguageID, text); err != nil {
		return nil, err
	}
	links, err := c.DocumentLinks(ctx, uri)
	locs := make([]Location, len(links))
	for i, link := range links {
		locs[i].URI = link.Target
	}
	m.follow(s, locs)
	return links, err
}

// Close shuts down every server.
func (m *Manager) Close() {
	m.mu.Lock()
	clients := m.clients
	m.clients, m.closed = nil, true
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Close()
		}()
	}
	wg.Wait()
}

// Root walks up from path's directory to the nearest directory holding
// one of markers, trying each marker in order across all ancestors.
func Root(path string, markers []string) string {
	dir := filepath.Dir(path)
	for _, marker := range markers {
		for d := dir; ; {
			if _, err := os.Stat(filepath.Join(d, marker)); err == nil {
				return d
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	return dir
}

// FileURI returns the file:// URI of an absolute path.
func FileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// URIPath returns the local path of a file:// URI, or "".
func URIPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return filepath.FromSlash(u.Path)
}

// UTF16Col converts a rune offset in line to a UTF-16 offset.
func UTF16Col(line string, runes int) int {
	n := 0
	for i, r := range []rune(line) {
		if i >= runes {
			break
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
