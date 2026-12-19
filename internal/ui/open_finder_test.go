package ui

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/bookmarks"
)

func TestOpenFinderInput(t *testing.T) {
	for _, private := range []bool{false, true} {
		root := t.TempDir()
		path := filepath.Join(root, "note.md")
		bp := filepath.Join(root, "bookmarks.json")
		if _, err := bookmarks.New(bp, false).Add(bookmarks.Item{URL: "https://bookmark.test/"}); err != nil {
			t.Fatal(err)
		}
		m := openTestModel(t, Config{WorkingDir: root, History: seeded(t), BookmarkPath: bp,
			Private: private, OpenFinder: []string{"fzf", "--reverse"}})
		m, _ = press(m, "o")
		m.compl.files.rows = []openCandidate{{name: "note.md"}}
		cmd, _ := m.finderProcess()
		data, err := io.ReadAll(cmd.Stdin)
		want := []string{"https://bookmark.test/", path}
		if !private {
			want = append([]string{"https://go.dev/blog/go1.22", "https://example.com/", "https://go.dev/doc/"}, want...)
		}
		if err != nil || !slices.Equal(strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), want) {
			t.Fatalf("private %v: got stdin %q, want %q", private, data, want)
		}
	}
}

type testFinderProgram struct {
	Model
	result string
}

func (m testFinderProgram) Init() tea.Cmd {
	return func() tea.Msg { return tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl} }
}

func (m testFinderProgram) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.Model.Update(msg)
	m.Model = next.(Model)
	if done, ok := msg.(openFinderMsg); ok {
		m.result = done.target
		return m, tea.Quit
	}
	return m, cmd
}

func TestOpenExternalFinderExec(t *testing.T) {
	head, err := exec.LookPath("head")
	if err != nil {
		t.Skip("head unavailable")
	}
	root := t.TempDir()
	path := filepath.Join(root, "file with spaces.md")
	makeOpenFile(t, path)
	m := openTestModel(t, Config{WorkingDir: root, Private: true, History: seeded(t),
		BookmarkPath: filepath.Join(root, "missing.json"), OpenFinder: []string{head, "-n", "1"}})
	m, _ = press(m, "o")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p := tea.NewProgram(testFinderProgram{Model: m}, tea.WithContext(ctx),
		tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	model, err := p.Run()
	if err != nil {
		t.Fatal(err)
	}
	got := model.(testFinderProgram)
	if got.inputKind != inputNone || got.result != localFileURL(path) || got.loadingTo != got.result {
		t.Fatalf("finder output = %q, navigation = %q, prompt = %v", got.result, got.loadingTo, got.inputKind)
	}
}

func TestFinderCancel(t *testing.T) {
	if finderTarget("https://example.test/\n", errors.New("cancelled")) != "" ||
		finderTarget("\n", nil) != "" || finderTarget("one\ntwo\n", nil) != "" {
		t.Fatal("finder accepted cancelled, empty or multiline output")
	}
}
