package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("BOBO_FAKE_LSP") == "1" {
		fakeServer(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeServer answers initialize, asks the client for configuration once,
// and returns a LocationLink ten lines below each definition request.
func fakeServer(in io.Reader, out io.Writer) {
	r := bufio.NewReader(in)
	tp := textproto.NewReader(r)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	for {
		h, err := tp.ReadMIMEHeader()
		if err != nil {
			return
		}
		n, _ := strconv.Atoi(h.Get("Content-Length"))
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				TextDocument struct{ URI string } `json:"textDocument"`
				Position     Position             `json:"position"`
			} `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		_ = json.Unmarshal(body, &msg)
		switch msg.Method {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"capabilities": map[string]any{}}})
			send(map[string]any{"jsonrpc": "2.0", "id": "cfg", "method": "workspace/configuration", "params": map[string]any{"items": []any{map[string]any{}, map[string]any{}}}})
		case "textDocument/definition":
			p := msg.Params
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": []any{map[string]any{
				"targetUri":            p.TextDocument.URI,
				"targetRange":          Range{},
				"targetSelectionRange": Range{Start: Position{Line: p.Position.Line + 10, Character: p.Position.Character}},
			}}})
		case "textDocument/references":
			dir := filepath.Dir(URIPath(msg.Params.TextDocument.URI))
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": []any{
				map[string]any{"uri": FileURI(filepath.Join(dir, "a.go")), "range": Range{Start: Position{Line: 1}}},
				map[string]any{"uri": FileURI(filepath.Join(dir, "b.go")), "range": Range{Start: Position{Line: 0}}},
			}})
		case "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
		case "exit":
			return
		case "":
			// The reply to workspace/configuration must hold one entry per item.
			var items []any
			if json.Unmarshal(msg.Result, &items) != nil || len(items) != 2 {
				os.Exit(3)
			}
		}
	}
}

func TestManagerWithFakeServer(t *testing.T) {
	t.Setenv("BOBO_FAKE_LSP", "1")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	m := &Manager{Servers: map[string]Server{"go": {Command: []string{os.Args[0]}, LanguageID: "go"}}}
	defer m.Close()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	trust(t, m, "go", path)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	locs, err := m.Definition(ctx, "go", path, "package a\n", Position{Line: 2, Character: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != FileURI(path) || locs[0].Range.Start != (Position{Line: 12, Character: 5}) {
		t.Fatalf("locs = %+v", locs)
	}
	// A second request reuses the running server.
	c1, _, _ := m.client(ctx, "go", path)
	if _, err := m.Definition(ctx, "go", path, "package a\n", Position{}); err != nil {
		t.Fatal(err)
	}
	if c2, _, _ := m.client(ctx, "go", path); c1 != c2 {
		t.Error("server was started twice")
	}
}

func TestNoServer(t *testing.T) {
	m := &Manager{Servers: map[string]Server{"go": {Command: []string{"bobo-no-such-server"}}, "c": {}}}
	for _, lang := range []string{"go", "c", "cobol"} {
		if _, err := m.Definition(context.Background(), lang, "/x/a", "", Position{}); err == nil {
			t.Errorf("%s: want ErrNoServer", lang)
		}
	}
}

func TestParseLocations(t *testing.T) {
	for in, want := range map[string]int{
		`null`: 0,
		`{"uri":"file:///a","range":{"start":{"line":1,"character":0},"end":{"line":1,"character":0}}}`: 1,
		`[{"uri":"file:///a","range":{}},{"uri":"file:///b","range":{}}]`:                               2,
		`[{"targetUri":"file:///a","targetSelectionRange":{"start":{"line":4,"character":0}}}]`:         1,
	} {
		locs, err := parseLocations(json.RawMessage(in))
		if err != nil || len(locs) != want {
			t.Errorf("%s: %v %v", in, locs, err)
		}
	}
}

func TestRootAndCols(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg", "x")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Root(filepath.Join(sub, "a.go"), []string{"go.work", "go.mod"}); got != dir {
		t.Errorf("Root = %q, want %q", got, dir)
	}
	if got := Root(filepath.Join(sub, "a.go"), []string{"Cargo.toml"}); got != sub {
		t.Errorf("Root without marker = %q", got)
	}
	if got := UTF16Col("a😀b", 2); got != 3 {
		t.Errorf("UTF16Col = %d, want 3 (the emoji takes two units)", got)
	}
	if p := URIPath(FileURI("/tmp/a b.go")); p != "/tmp/a b.go" {
		t.Errorf("URIPath round trip = %q", p)
	}
}

// TestGopls runs the real server when it is installed.
func TestGopls(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("go.mod", "module m\n\ngo 1.22\n")
	write("b.go", "package m\n\n// Helper is defined here.\nfunc Helper() int { return 1 }\n")
	text := "package m\n\nvar x = Helper()\n"
	a := write("a.go", text)
	m := &Manager{}
	defer m.Close()
	trust(t, m, "go", a)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	locs, err := m.Definition(ctx, "go", a, text, Position{Line: 2, Character: 9})
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 || filepath.Base(URIPath(locs[0].URI)) != "b.go" || locs[0].Range.Start.Line != 3 {
		t.Fatalf("locs = %+v", locs)
	}
}

// TestInstalledServers runs Ruby and TypeScript servers when installed.
func TestInstalledServers(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	cases := []struct {
		lang, server, file, text string
		pos                      Position
		target                   string
		line                     int
	}{
		{"rb", "solargraph", "a.rb", "def helper\n  1\nend\n\nhelper\n", Position{Line: 4, Character: 2}, "a.rb", 0},
		{"ts", "typescript-language-server", "a.ts", "export function helper(): number { return 1 }\n\nhelper()\n", Position{Line: 2, Character: 2}, "a.ts", 0},
	}
	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			if _, err := exec.LookPath(c.server); err != nil {
				t.Skip(c.server + " not installed")
			}
			dir := t.TempDir()
			path := filepath.Join(dir, c.file)
			if err := os.WriteFile(path, []byte(c.text), 0o644); err != nil {
				t.Fatal(err)
			}
			m := &Manager{}
			defer m.Close()
			trust(t, m, c.lang, path)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			locs, err := m.Definition(ctx, c.lang, path, c.text, c.pos)
			if err != nil {
				t.Fatal(err)
			}
			if len(locs) == 0 || filepath.Base(URIPath(locs[0].URI)) != c.target || locs[0].Range.Start.Line != c.line {
				t.Fatalf("locs = %+v", locs)
			}
		})
	}
}
