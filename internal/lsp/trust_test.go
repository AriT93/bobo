package lsp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func trust(t *testing.T, m *Manager, lang, path string) {
	t.Helper()
	dir := m.Untrusted(lang, path)
	if dir == "" {
		t.Fatal("nothing to allow for", path)
	}
	if err := m.Allow(dir); err != nil {
		t.Fatal(err)
	}
}

func file(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func tempDir(t *testing.T) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func fakeManager(state string) *Manager {
	return &Manager{Trust: &Trust{Path: state}, Servers: map[string]Server{"go": {Command: []string{os.Args[0]}, LanguageID: "go", Markers: []string{"go.mod"}, Shared: true}}}
}

func TestNoServerWithoutTrust(t *testing.T) {
	t.Setenv("BOBO_FAKE_LSP", "1")
	dir := tempDir(t)
	good, evil := file(t, filepath.Join(dir, "good", "a.go")), file(t, filepath.Join(dir, "evil", "a.go"))
	m := fakeManager("")
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	refused := func(path string) {
		t.Helper()
		if _, err := m.Definition(ctx, "go", path, "", Position{}); !errors.Is(err, ErrUntrusted) {
			t.Errorf("definition: %v", err)
		}
		if _, err := m.References(ctx, "go", path, "", Position{}); !errors.Is(err, ErrUntrusted) {
			t.Errorf("references: %v", err)
		}
		if _, err := m.DocumentLinks(ctx, "go", path, ""); !errors.Is(err, ErrUntrusted) {
			t.Errorf("links: %v", err)
		}
	}
	refused(evil)
	if len(m.clients) != 0 {
		t.Fatal("a server was started")
	}
	trust(t, m, "go", good)
	if _, err := m.Definition(ctx, "go", good, "", Position{}); err != nil {
		t.Fatal(err)
	}
	refused(evil) // the server of the other repository is running now
}

func TestTrustCoversOneRepository(t *testing.T) {
	dir := tempDir(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	repo := filepath.Join(dir, "home", "repo")
	file(t, filepath.Join(dir, "home", ".git", "HEAD"))
	file(t, filepath.Join(repo, ".git", "HEAD"))
	file(t, filepath.Join(repo, "sub", ".git")) // a submodule has a file
	file(t, filepath.Join(repo, "tool", "go.mod"))
	a := file(t, filepath.Join(repo, "tool", "a.go"))
	sub := file(t, filepath.Join(repo, "sub", "a.go"))
	loose := file(t, filepath.Join(dir, "home", "Downloads", "x", "a.go"))
	link := filepath.Join(repo, "link")
	if err := os.Symlink(filepath.Dir(loose), link); err != nil {
		t.Skip(err)
	}
	state := filepath.Join(dir, "state", "bobo", "trusted-repositories")
	m := fakeManager(state)
	for path, want := range map[string]string{
		a: repo, sub: filepath.Dir(sub), loose: filepath.Dir(loose), filepath.Join(link, "a.go"): filepath.Dir(loose),
	} {
		if got := m.Untrusted("go", path); got != want {
			t.Errorf("%s asks for %q, want %q", path, got, want)
		}
	}
	if m.Untrusted("cobol", a) != "" {
		t.Error("asks although there is no server")
	}
	if err := m.Allow(repo); err != nil {
		t.Fatal(err)
	}
	m.follow(m.Servers["go"], []Location{{URI: FileURI(loose)}})
	if m.Untrusted("go", a) != "" || m.Untrusted("go", loose) != "" || m.Untrusted("go", sub) == "" {
		t.Error("wrong answers in this session")
	}
	m = fakeManager(state)
	if m.Untrusted("go", a) != "" || m.Untrusted("go", loose) == "" || m.Untrusted("go", sub) == "" {
		t.Error("wrong answers in the next session")
	}
	if info, err := os.Stat(state); err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
	if fakeManager("").Untrusted("go", a) == "" {
		t.Error("a private session uses the saved answers")
	}
}
