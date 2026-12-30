// Package localgit provides read-only access to the current Git repository.
package localgit

import (
	"context"
	"errors"
	"fmt"
	"github.com/AriT93/bobo/internal/procenv"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Ref describes a parsed git: URL. Kind is one of commit, range, triple,
// log, or range-diff.
type Ref struct {
	Kind  string
	A, B  string
	Path  string
	Repo  string
	Range string
	Rev   string
	Line  int
}

// ParseURL parses the supported git: URL forms.
func ParseURL(raw string) (Ref, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "git") || u.Opaque == "" {
		return Ref{}, false
	}
	ref := Ref{}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Ref{}, false
	}
	if values := query["repo"]; len(values) == 1 && filepath.IsAbs(values[0]) {
		ref.Repo = filepath.Clean(values[0])
	} else if len(query["repo"]) > 0 {
		return Ref{}, false
	}
	if values := query["path"]; len(values) == 1 {
		ref.Path = values[0]
	} else if len(query["path"]) > 0 {
		return Ref{}, false
	}
	if values := query["range"]; len(values) == 1 && strings.Count(values[0], "..") == 1 {
		ref.Range = values[0]
	} else if len(query["range"]) > 0 {
		return Ref{}, false
	}
	if values := query["rev"]; len(values) == 1 && values[0] != "" && !strings.HasPrefix(values[0], "-") {
		ref.Rev = values[0]
	} else if len(query["rev"]) > 0 {
		return Ref{}, false
	}
	if values := query["line"]; len(values) == 1 {
		ref.Line, _ = strconv.Atoi(values[0])
		if ref.Line < 1 {
			return Ref{}, false
		}
	} else if len(query["line"]) > 0 {
		return Ref{}, false
	}
	for key := range query {
		if key != "repo" && key != "path" && key != "range" && key != "line" && key != "rev" {
			return Ref{}, false
		}
	}
	opaque, err := url.PathUnescape(u.Opaque)
	if err != nil {
		return Ref{}, false
	}
	switch {
	case opaque == "diff":
		ref.Kind = "workdiff"
	case strings.HasPrefix(opaque, "diff/"):
		ref.Kind, ref.Path = "workdiff", strings.TrimPrefix(opaque, "diff/")
	case strings.HasPrefix(opaque, "log/"):
		ref.Kind, ref.Path = "log", strings.TrimPrefix(opaque, "log/")
		if ref.Path == "" {
			return Ref{}, false
		}
	case strings.HasPrefix(opaque, "range-diff/"):
		value := strings.TrimPrefix(opaque, "range-diff/")
		var parts []string
		if strings.Contains(value, "///") {
			parts = strings.Split(value, "///")
		} else {
			parts = strings.Split(value, "/") // legacy form for refs without slashes
		}
		if len(parts) != 2 || strings.Count(parts[0], "..") != 1 || strings.Count(parts[1], "..") != 1 {
			return Ref{}, false
		}
		ref.Kind, ref.A, ref.B = "range-diff", parts[0], parts[1]
	case strings.Contains(opaque, "..."):
		parts := strings.Split(opaque, "...")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return Ref{}, false
		}
		ref.Kind, ref.A, ref.B = "triple", parts[0], parts[1]
	case strings.Contains(opaque, ".."):
		parts := strings.Split(opaque, "..")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return Ref{}, false
		}
		ref.Kind, ref.A, ref.B = "range", parts[0], parts[1]
	case opaque != "":
		ref.Kind, ref.A = "commit", opaque
	default:
		return Ref{}, false
	}
	return ref, true
}

// CommandRunner executes a Git command in a directory.
type CommandRunner func(context.Context, string, ...string) ([]byte, error)

// ErrNotRepository means the directory is not in a Git worktree.
var ErrNotRepository = errors.New("not a git repository")

var allowed = map[string]bool{"log": true, "show": true, "diff": true, "blame": true, "rev-parse": true, "range-diff": true, "cat-file": true}

// fixedGitConfig keeps output stable even when a user's global Git config
// enables signatures, colors, path prefixes, decorations, external tools or
// an interactive pager.
var fixedGitConfig = []string{
	"log.showSignature=false",
	"color.ui=never",
	"diff.noprefix=false",
	"diff.mnemonicPrefix=false",
	"diff.external=",
	"core.quotePath=false",
	"log.decorate=false",
	"core.pager=cat",
	// The settings below keep a repository from running programs. Its own
	// config is untrusted: an archive can carry one, and a clone can carry a
	// repository in a subdirectory.
	"safe.bareRepository=explicit",
	"core.fsmonitor=false",
	"core.hooksPath=" + os.DevNull,
	"core.sshCommand=false",
	"diff.submodule=short",
	"diff.ignoreSubmodules=dirty", // looking into one runs git with its config
}

var filterKey = regexp.MustCompile(`(?s)^(local|worktree)\x00((?:filter\..*\.(?:clean|smudge|process|required)|diff\..*\.textconv))$`)

// commandEnv is the environment of every git command. Filters and text
// converters that dir's own config defines are turned off; those of the user,
// such as git-lfs, stay. (range-diff has no option against converters.)
func commandEnv(ctx context.Context, dir, name string) ([]string, error) {
	env := append(procenv.WithoutNotionToken(os.Environ()), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none", "GIT_TERMINAL_PROMPT=0")
	if name == "rev-parse" || name == "cat-file" {
		return env, nil // they never read files of the working tree
	}
	cmd := exec.CommandContext(ctx, "git", "-c", "safe.bareRepository=explicit", "-C", dir,
		"config", "--null", "--show-scope", "--name-only", "--get-regexp", `^(filter|diff)\.`)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return env, nil // none
		}
		return nil, fmt.Errorf("read git config: %w", err)
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	for i := 0; i+1 < len(fields); i += 2 {
		m := filterKey.FindStringSubmatch(fields[i] + "\x00" + fields[i+1])
		if m == nil {
			continue
		}
		value := ""
		switch {
		case strings.HasSuffix(m[2], ".required"):
			value = "false"
		case strings.HasSuffix(m[2], ".textconv"):
			value = "cat"
		}
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, m[2]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, value))
		n++
	}
	return append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n)), nil
}

// ReadOnlyCommand runs only commands permitted by this package's read-only policy.
func ReadOnlyCommand(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if len(args) == 0 || !allowed[args[0]] {
		return nil, fmt.Errorf("git command %q is not allowed", first(args))
	}
	for _, arg := range args[1:] {
		if arg == "--output" || strings.HasPrefix(arg, "--output=") || arg == "--ext-diff" || arg == "--textconv" {
			return nil, fmt.Errorf("git option %q is not allowed", arg)
		}
	}
	gitArgs := make([]string, 0, 2*len(fixedGitConfig)+len(args)+2)
	for _, setting := range fixedGitConfig {
		gitArgs = append(gitArgs, "-c", setting)
	}
	gitArgs = append(gitArgs, "-C", dir)
	gitArgs = append(gitArgs, args...)
	cmd := exec.CommandContext(ctx, "git", gitArgs...)
	env, err := commandEnv(ctx, dir, args[0])
	if err != nil {
		return nil, err
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return out, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
	}
	return out, err
}
func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// Repo identifies a repository and its injectable command runner.
type Repo struct {
	Root string
	Run  CommandRunner
}

// Open finds the worktree containing dir.
func Open(ctx context.Context, dir string) (*Repo, error) {
	out, err := ReadOnlyCommand(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, ErrNotRepository
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return nil, ErrNotRepository
	}
	return &Repo{Root: root, Run: ReadOnlyCommand}, nil
}

func (r *Repo) run(ctx context.Context, args ...string) ([]byte, error) {
	runner := r.Run
	if runner == nil {
		runner = ReadOnlyCommand
	}
	if len(args) == 0 || !allowed[args[0]] {
		return nil, fmt.Errorf("git command %q is not allowed", first(args))
	}
	return runner(ctx, r.Root, args...)
}

// RootStatus returns the repository name and current branch.
func (r *Repo) RootStatus(ctx context.Context) (string, string, error) {
	name, err := r.run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", err
	}
	branch, err := r.run(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	return filepath.Base(strings.TrimSpace(string(name))), strings.TrimSpace(string(branch)), err
}

// HasCommit reports whether rev names a commit object in this checkout.
func (r *Repo) HasCommit(ctx context.Context, rev string) bool {
	if checkRevision(rev) != nil {
		return false
	}
	_, err := r.run(ctx, "cat-file", "-e", rev+"^{commit}")
	return err == nil
}

// WorkDiff returns changes against HEAD, optionally limited to a path.
func (r *Repo) WorkDiff(ctx context.Context, path string) ([]byte, error) {
	if strings.HasPrefix(path, "-") {
		return nil, fmt.Errorf("invalid path %q", path)
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "HEAD"}
	if path != "" {
		args = append(args, "--", path)
	}
	return r.run(ctx, args...)
}

// WorkDiff is exposed for current-tree changes; DiffWorktreePath is the
// URL-facing counterpart with a path restriction.
func (r *Repo) DiffWorktreePath(ctx context.Context, path string) ([]byte, error) {
	return r.WorkDiff(ctx, path)
}

// DiffCommitPath returns a commit patch limited to path.
func (r *Repo) DiffCommitPath(ctx context.Context, rev, path string) ([]byte, error) {
	if err := checkRevision(rev); err != nil {
		return nil, err
	}
	if strings.HasPrefix(path, "-") {
		return nil, fmt.Errorf("invalid path %q", path)
	}
	return r.run(ctx, "show", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--format=fuller", "--patch", rev, "--", path)
}

func checkRevision(rev string) error {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return fmt.Errorf("invalid revision %q", rev)
	}
	return nil
}

// DiffCommit returns a commit's patch.
func (r *Repo) DiffCommit(ctx context.Context, rev string) ([]byte, error) {
	if err := checkRevision(rev); err != nil {
		return nil, err
	}
	return r.run(ctx, "show", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--format=fuller", "--patch", rev, "--")
}

// DiffRange returns changes introduced by B after A.
func (r *Repo) DiffRange(ctx context.Context, a, b string) ([]byte, error) {
	if err := checkRevision(a); err != nil {
		return nil, err
	}
	if err := checkRevision(b); err != nil {
		return nil, err
	}
	return r.run(ctx, "diff", "--no-ext-diff", "--no-textconv", a+".."+b)
}

// DiffTriple returns the merge-base diff between A and B.
func (r *Repo) DiffTriple(ctx context.Context, a, b string) ([]byte, error) {
	if err := checkRevision(a); err != nil {
		return nil, err
	}
	if err := checkRevision(b); err != nil {
		return nil, err
	}
	return r.run(ctx, "diff", "--no-ext-diff", "--no-textconv", a+"..."+b)
}

// Commit is a commit in a range or file history.
type Commit struct {
	SHA, Subject, Message, Author string
	Date                          time.Time
}

const commitFormat = "%H%x00%s%x00%B%x00%an%x00%aI%x00"

func parseCommits(data []byte) []Commit {
	fields := strings.Split(string(data), "\x00")
	out := make([]Commit, 0)
	for i := 0; i+4 < len(fields); i += 5 {
		d, _ := time.Parse(time.RFC3339, strings.TrimSpace(fields[i+4]))
		out = append(out, Commit{SHA: strings.TrimSpace(fields[i]), Subject: strings.TrimSpace(fields[i+1]), Message: strings.TrimSpace(fields[i+2]), Author: strings.TrimSpace(fields[i+3]), Date: d})
	}
	return out
}

// Commit returns metadata for one revision.
func (r *Repo) Commit(ctx context.Context, rev string) (Commit, error) {
	if err := checkRevision(rev); err != nil {
		return Commit{}, err
	}
	out, err := r.run(ctx, "log", "-1", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--format="+commitFormat, rev)
	if err != nil {
		return Commit{}, err
	}
	commits := parseCommits(out)
	if len(commits) == 0 {
		return Commit{}, fmt.Errorf("no commit found for %q", rev)
	}
	return commits[0], nil
}

// Rel returns path relative to the repository root, resolving symlinks on
// both sides first: git reports the root with symlinks resolved, so a file
// opened through a symlinked directory would otherwise come out as
// ../../other/path. Paths outside the repository are an error.
func (r *Repo) Rel(path string) (string, error) {
	root := r.Root
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if dir, e := filepath.EvalSymlinks(filepath.Dir(path)); e == nil {
		path = filepath.Join(dir, filepath.Base(path)) // a deleted file
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the repository", path)
	}
	return rel, nil
}

// Commits returns B's ancestry after A, oldest first.
func (r *Repo) Commits(ctx context.Context, a, b string) ([]Commit, error) {
	if err := checkRevision(a); err != nil {
		return nil, err
	}
	if err := checkRevision(b); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, "log", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--reverse", "--format="+commitFormat, a+".."+b)
	return parseCommits(out), err
}

// FileHistory returns commits that touched path, following renames.
func (r *Repo) FileHistory(ctx context.Context, path string) ([]Commit, error) {
	if strings.HasPrefix(path, "-") {
		return nil, fmt.Errorf("invalid path %q", path)
	}
	out, err := r.run(ctx, "log", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--follow", "--format="+commitFormat, "--", path)
	return parseCommits(out), err
}

// FileHistoryAt returns a file's history as of rev, following renames.
func (r *Repo) FileHistoryAt(ctx context.Context, rev, path string) ([]Commit, error) {
	if err := checkRevision(rev); err != nil {
		return nil, err
	}
	if strings.HasPrefix(path, "-") {
		return nil, fmt.Errorf("invalid path %q", path)
	}
	out, err := r.run(ctx, "log", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--follow", "--format="+commitFormat, rev, "--", path)
	return parseCommits(out), err
}

// Blame identifies the commit and original line for a line in path at rev.
type Blame struct {
	SHA, Path string
	Line      int
}

var blameHeader = regexp.MustCompile(`^([0-9a-f]{40,64}) \d+ (\d+)`)

func (r *Repo) BlameLine(ctx context.Context, rev, path string, line int) (Blame, error) {
	if err := checkRevision(rev); err != nil {
		return Blame{}, err
	}
	if line < 1 {
		return Blame{}, fmt.Errorf("line must be positive")
	}
	out, err := r.run(ctx, "blame", "--no-textconv", "-L", fmt.Sprintf("%d,%d", line, line), "--porcelain", rev, "--", path)
	if err != nil {
		return Blame{}, err
	}
	var b Blame
	for _, s := range strings.Split(string(out), "\n") {
		if m := blameHeader.FindStringSubmatch(s); m != nil {
			b.SHA = m[1]
			b.Line, _ = strconv.Atoi(m[2])
		}
		if strings.HasPrefix(s, "filename ") {
			b.Path = strings.TrimPrefix(s, "filename ")
		}
	}
	if b.SHA == "" {
		return Blame{}, fmt.Errorf("could not parse git blame output")
	}
	if b.Path == "" {
		b.Path = path
	}
	return b, nil
}

// BlameParent resolves the same line one commit earlier.
func (r *Repo) BlameParent(ctx context.Context, b Blame) (Blame, error) {
	// Resolve a rename in the blamed commit: its parent has the old pathname.
	out, err := r.run(ctx, "show", "--no-show-signature", "--no-ext-diff", "--no-textconv", "--format=", "--name-status", "-M", b.SHA)
	if err != nil {
		return Blame{}, err
	}
	path := b.Path
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) == 3 && strings.HasPrefix(fields[0], "R") && fields[2] == path {
			path = fields[1]
			break
		}
	}
	return r.BlameLine(ctx, b.SHA+"^", path, b.Line)
}

// RangeDiffEntry is one parsed git range-diff mapping.
type RangeDiffEntry struct {
	OldIndex, NewIndex                         int
	OldSHA, NewSHA, Status, Subject, Interdiff string
}

var rangeLine = regexp.MustCompile(`^\s*(?:(\d+):\s*([0-9a-f]+)|-:\s*[-]+) ([=!<>])\s*(?:(\d+):\s*([0-9a-f]+)|-:\s*[-]+)\s*(.*)$`)

// RangeDiff runs git range-diff and parses its commit mapping and patch sections.
func (r *Repo) RangeDiff(ctx context.Context, oldRange, newRange string) ([]RangeDiffEntry, error) {
	if err := checkRevision(oldRange); err != nil {
		return nil, err
	}
	if err := checkRevision(newRange); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, "range-diff", "--no-color", "--no-ext-diff", "--no-textconv", oldRange, newRange)
	if err != nil {
		return nil, err
	}
	return ParseRangeDiff(string(out)), nil
}

// ParseRangeDiff parses the standard --no-color output of git range-diff.
func ParseRangeDiff(s string) []RangeDiffEntry {
	var entries []RangeDiffEntry
	for _, line := range strings.Split(s, "\n") {
		m := rangeLine.FindStringSubmatch(line)
		if m == nil {
			if len(entries) > 0 {
				entries[len(entries)-1].Interdiff += line + "\n"
			}
			continue
		}
		e := RangeDiffEntry{OldIndex: atoi(m[1]), OldSHA: m[2], NewIndex: atoi(m[4]), NewSHA: m[5], Subject: strings.TrimSpace(m[6])}
		switch m[3] {
		case "=":
			e.Status = "unchanged"
		case "!":
			e.Status = "changed"
		case "<":
			e.Status = "removed"
		case ">":
			e.Status = "new"
		}
		entries = append(entries, e)
	}
	return entries
}
func atoi(s string) int { n, _ := strconv.Atoi(s); return n }
