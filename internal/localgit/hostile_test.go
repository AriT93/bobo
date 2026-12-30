package localgit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// hostileRepo makes a repository with a changed file whose own config runs
// program for everything git offers. It returns the marker the program writes.
func hostileRepo(t *testing.T, dir string) (marker string) {
	t.Helper()
	marker = filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+marker+"'\ncat 2>/dev/null\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.name", "Test Author")
	runGit(t, dir, "config", "user.email", "test@example.org")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	write(".gitattributes", "*.md filter=evil=x diff=evil\n")
	write("doc.md", "one\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "first")
	write("doc.md", "one\ntwo\n")
	runGit(t, dir, "commit", "-q", "-am", "second")
	write("doc.md", "one\ntwo\nthree\n")
	hooks := t.TempDir()
	for _, name := range []string{"post-index-change", "fsmonitor-watchman"} {
		if err := os.Symlink(script, filepath.Join(hooks, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, kv := range [][2]string{
		{"core.fsmonitor", script}, {"core.hooksPath", hooks}, {"core.pager", script},
		{"diff.external", script}, {"diff.evil.command", script}, {"diff.evil.textconv", script},
		{"filter.evil=x.clean", script}, {"filter.evil=x.smudge", script}, {"filter.evil=x.required", "true"},
		{"log.showSignature", "true"}, {"gpg.program", script}, {"gpg.ssh.program", script},
	} {
		runGit(t, dir, "config", kv[0], kv[1])
	}
	return marker
}

func skipWithoutGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs git and sh")
	}
}

func TestRepositoryConfigRunsNothing(t *testing.T) {
	skipWithoutGit(t)
	dir := t.TempDir()
	marker := hostileRepo(t, dir)
	// The test is worthless if plain git does not run the program either.
	_ = exec.Command("git", "-C", dir, "diff", "HEAD").Run()
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("plain git did not run the program")
	}
	ctx := context.Background()
	repo, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() ([]byte, error){
		"diff":      func() ([]byte, error) { return repo.WorkDiff(ctx, "doc.md") },
		"diff all":  func() ([]byte, error) { return repo.WorkDiff(ctx, "") },
		"show":      func() ([]byte, error) { return repo.DiffCommit(ctx, "HEAD") },
		"show path": func() ([]byte, error) { return repo.DiffCommitPath(ctx, "HEAD", "doc.md") },
		"range":     func() ([]byte, error) { return repo.DiffRange(ctx, "HEAD^", "HEAD") },
		"triple":    func() ([]byte, error) { return repo.DiffTriple(ctx, "HEAD^", "HEAD") },
		"status":    func() ([]byte, error) { _, b, err := repo.RootStatus(ctx); return []byte(b), err },
		"commit":    func() ([]byte, error) { c, err := repo.Commit(ctx, "HEAD"); return []byte(c.SHA), err },
		"history":   func() ([]byte, error) { c, err := repo.FileHistory(ctx, "doc.md"); return []byte(c[0].SHA), err },
		"blame":     func() ([]byte, error) { b, err := repo.BlameLine(ctx, "HEAD", "doc.md", 1); return []byte(b.SHA), err },
		"parent": func() ([]byte, error) {
			b, err := repo.BlameParent(ctx, Blame{SHA: "HEAD", Path: "doc.md", Line: 1})
			return []byte(b.SHA), err
		},
		"range-diff": func() ([]byte, error) {
			r, err := repo.RangeDiff(ctx, "HEAD^..HEAD", "HEAD^..HEAD")
			return []byte(r[0].NewSHA), err
		},
	} {
		t.Run(name, func(t *testing.T) {
			_ = os.Remove(marker)
			out, err := run()
			if err != nil || len(out) == 0 {
				t.Errorf("output %q, error %v", out, err)
			}
			if ran, err := os.ReadFile(marker); err == nil {
				t.Errorf("git ran: %s", ran)
			}
		})
	}
	if out, _ := repo.WorkDiff(ctx, "doc.md"); !strings.Contains(string(out), "+three") {
		t.Errorf("diff lacks the change:\n%s", out)
	}
}

// A clone can carry a repository as plain files in a subdirectory.
func TestEmbeddedRepositoryIsNotOpened(t *testing.T) {
	skipWithoutGit(t)
	inner := t.TempDir()
	marker := hostileRepo(t, inner)
	outer := t.TempDir()
	runGit(t, outer, "init", "-q")
	docs := filepath.Join(outer, "docs")
	if err := os.CopyFS(docs, os.DirFS(filepath.Join(inner, ".git"))); err != nil {
		t.Fatal(err)
	}
	runGit(t, docs, "--git-dir=.", "config", "core.bare", "false")
	runGit(t, docs, "--git-dir=.", "config", "core.worktree", ".")
	if err := os.WriteFile(filepath.Join(docs, "doc.md"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(marker)
	if repo, err := Open(context.Background(), docs); err == nil {
		t.Errorf("opened %s", repo.Root)
	}
	if _, err := ReadOnlyCommand(context.Background(), docs, "diff", "HEAD"); err == nil {
		t.Error("diff worked")
	}
	if ran, err := os.ReadFile(marker); err == nil {
		t.Errorf("git ran: %s", ran)
	}
}

// A partial clone fetches missing objects from a remote the config names.
func TestMissingObjectIsNotFetched(t *testing.T) {
	skipWithoutGit(t)
	dir := t.TempDir()
	marker := hostileRepo(t, dir)
	blob := strings.TrimSpace(string(runGit(t, dir, "rev-parse", "HEAD:doc.md")))
	if err := os.Remove(filepath.Join(dir, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{
		{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"},
		{"remote.origin.url", "ssh://example.invalid/x"}, {"remote.origin.promisor", "true"},
		{"core.sshCommand", "touch '" + marker + "' #"},
	} {
		runGit(t, dir, "config", kv[0], kv[1])
	}
	for i, f := range []func() ([]byte, error){
		func() ([]byte, error) { return ReadOnlyCommand(context.Background(), dir, "show", "HEAD") },
		func() ([]byte, error) { return ReadOnlyCommand(context.Background(), dir, "diff", "HEAD") },
	} {
		_ = os.Remove(marker)
		if _, err := f(); err == nil {
			t.Errorf("%d: the missing object was found", i)
		}
		if ran, err := os.ReadFile(marker); err == nil {
			t.Errorf("git ran core.sshCommand: %q", ran)
		}
	}
}
