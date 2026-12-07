package localgit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseURL(t *testing.T) {
	tests := []struct{ raw, kind, a, b, path, repo string }{
		{"git:HEAD", "commit", "HEAD", "", "", ""},
		{"git:abc123?repo=/tmp/repo", "commit", "abc123", "", "", "/tmp/repo"},
		{"git:main..HEAD", "range", "main", "HEAD", "", ""},
		{"git:A...B", "triple", "A", "B", "", ""},
		{"git:log/src/a.go", "log", "", "", "src/a.go", ""},
		{"git:log/src/a.go@main", "log", "main", "", "src/a.go", ""},
		{"git:abc?path=src/a.go", "commit", "abc", "", "src/a.go", ""},
		{"git:range-diff/main..old/main..new", "range-diff", "main..old", "main..new", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, ok := ParseURL(tt.raw)
			if !ok {
				t.Fatal("not parsed")
			}
			if got.Kind != tt.kind || got.A != tt.a || got.B != tt.b || got.Path != tt.path || got.Repo != tt.repo {
				t.Fatalf("got %+v", got)
			}
		})
	}
	for _, raw := range []string{"git:", "http:HEAD", "git:main..", "git:HEAD?bogus=x", "git:HEAD?repo=relative"} {
		if _, ok := ParseURL(raw); ok {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestRepoReadOperations(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is missing")
	}
	_ = git
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.name", "Test Author")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	writeCommit := func(name, body, date, msg string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", "-A")
		cmd := exec.Command("git", "-C", dir, "commit", "-q", "-m", msg)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git commit: %v: %s", err, out)
		}
		return strings.TrimSpace(string(runGit(t, dir, "rev-parse", "HEAD")))
	}
	base := writeCommit("file.txt", "one\ntwo\nthree\nfour\nfive\n", "2020-01-01T00:00:00Z", "base")
	old := writeCommit("file.txt", "ONE\ntwo\nthree\nfour\nfive\n", "2020-01-02T00:00:00Z", "change old")
	// Rename tracking is part of file history.
	if err := os.Rename(filepath.Join(dir, "file.txt"), filepath.Join(dir, "renamed.txt")); err != nil {
		t.Fatal(err)
	}
	new := writeCommit("renamed.txt", "ONE\nTWO\nthree\nfour\nfive\n", "2020-01-03T00:00:00Z", "change new")
	r, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	commits, err := r.Commits(context.Background(), base, new)
	if err != nil || len(commits) != 2 {
		t.Fatalf("commits=%+v err=%v", commits, err)
	}
	if commits[0].SHA != old || commits[1].SHA != new {
		t.Fatalf("not oldest first: %+v", commits)
	}
	history, err := r.FileHistory(context.Background(), "renamed.txt")
	if err != nil || len(history) != 3 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	if _, err = r.DiffCommit(context.Background(), new); err != nil {
		t.Fatal(err)
	}
	if _, err = r.DiffRange(context.Background(), base, new); err != nil {
		t.Fatal(err)
	}
	if _, err = r.DiffTriple(context.Background(), base, new); err != nil {
		t.Fatal(err)
	}
	if _, err = r.RangeDiff(context.Background(), base+".."+old, base+".."+new); err != nil {
		t.Fatal(err)
	}
	blame, err := r.BlameLine(context.Background(), "HEAD", "renamed.txt", 2)
	if err != nil || blame.SHA != new || blame.Path != "renamed.txt" || blame.Line != 2 {
		t.Fatalf("blame=%+v err=%v", blame, err)
	}
	parent, err := r.BlameParent(context.Background(), blame)
	if err != nil || parent.SHA != base {
		t.Fatalf("parent blame=%+v err=%v", parent, err)
	}
	// Build a parallel series from base, then rebase it onto the old series.
	runGit(t, dir, "branch", "old-series", old)
	runGit(t, dir, "checkout", "--detach", base)
	writeCommit("file.txt", "one\ntwo\nthree\nfour\nfive rebased\n", "2020-01-04T00:00:00Z", "rebased change")
	runGit(t, dir, "checkout", "-b", "new-series")
	runGit(t, dir, "rebase", "old-series")
	entries, err := r.RangeDiff(context.Background(), base+"..old-series", base+"..new-series")
	if err != nil || len(entries) != 2 || entries[0].Status != "unchanged" || entries[1].Status != "new" {
		t.Fatalf("rebased range diff=%+v err=%v", entries, err)
	}
	if _, err = Open(context.Background(), t.TempDir()); err == nil {
		t.Fatal("expected outside-repository error")
	}
}

func TestParseRangeDiff(t *testing.T) {
	got := ParseRangeDiff("1: aaaaaaa = 1: aaaaaaa keep\n2: bbbbbbb ! 2: ccccccc edited\n3: ddddddd < -: ------- removed\n-: ------- > 3: eeeeeee added\n    -before\n    +after\n")
	if len(got) != 4 {
		t.Fatalf("got %+v", got)
	}
	want := []string{"unchanged", "changed", "removed", "new"}
	for i := range want {
		if got[i].Status != want[i] {
			t.Errorf("entry %d status %q", i, got[i].Status)
		}
	}
	if !strings.Contains(got[3].Interdiff, "+after") {
		t.Fatalf("missing interdiff: %+v", got[3])
	}
}

func TestCommandGuard(t *testing.T) {
	called := false
	r := &Repo{Root: "/repo", Run: func(context.Context, string, ...string) ([]byte, error) { called = true; return nil, nil }}
	if _, err := r.run(context.Background(), "checkout", "main"); err == nil {
		t.Fatal("write command was allowed")
	}
	if called {
		t.Fatal("runner called for a disallowed command")
	}
	if _, err := ReadOnlyCommand(context.Background(), t.TempDir(), "show", "--output=/tmp/should-not-be-created"); err == nil {
		t.Fatal("output option was allowed")
	}
}

func runGit(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test Author", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test Author", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return out
}
