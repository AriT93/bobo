// Package filefinder enumerates local files for the open prompt.
package filefinder

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/procenv"
)

type Result struct {
	Paths   []string // relative to the root, with slash separators
	Partial bool
}

type limits struct {
	files, depth int
}

var defaultLimits = limits{files: 50_000, depth: 12}

const walkTimeout = 2 * time.Second

// Scan uses the first available file finder, falling back to a Go walk.
func Scan(ctx context.Context, root string) Result {
	ctx, cancel := context.WithTimeout(ctx, walkTimeout)
	defer cancel()
	// The user can explicitly choose a symlink as the root. Descendant
	// symlinks are still excluded.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return scan(ctx, root, defaultLimits, exec.LookPath)
}

func scan(ctx context.Context, root string, limit limits, lookup func(string) (string, error)) Result {
	for _, name := range []string{"fd", "rg"} {
		if bin, err := lookup(name); err == nil {
			result, err := scanCommand(ctx, root, limit, name, bin)
			if err == nil || result.Partial || len(result.Paths) > 0 {
				return result
			}
		}
	}
	return scanGo(ctx, root, limit)
}

func scanCommand(ctx context.Context, root string, limit limits, name, bin string) (Result, error) {
	var args []string
	if name == "fd" {
		// Include directory markers to tell if traversal stopped at the
		// depth boundary. Only files become candidates.
		args = []string{"--type", "f", "--type", "d", "--max-depth", strconv.Itoa(limit.depth),
			"--print0", "--path-separator", "/", "--no-require-git", "--exclude", "node_modules", "--exclude", "vendor"}
	} else {
		// rg only emits files. Read one level of lookahead to detect files
		// beyond the depth boundary, without ever including those files.
		args = []string{"--files", "--null", "--no-config", "--no-require-git", "--maxdepth", strconv.Itoa(limit.depth + 1),
			"--glob", "!node_modules", "--glob", "!vendor"}
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = root
	cmd.Env = procenv.WithoutNotionToken(cmd.Environ())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	var result Result
	scanner := bufio.NewScanner(stdout)
	scanner.Split(splitNull)
	// File paths can be long, but a malformed subprocess stream is bounded.
	scanner.Buffer(make([]byte, 4096), 64*1024)
	for scanner.Scan() {
		raw := scanner.Text()
		rel := filepath.ToSlash(filepath.Clean(raw))
		depth := strings.Count(rel, "/") + 1
		isDir := name == "fd" && strings.HasSuffix(raw, "/")
		if depth > limit.depth || isDir && depth == limit.depth {
			result.Partial = true
		}
		if depth > limit.depth || isDir || !filepath.IsLocal(filepath.FromSlash(rel)) || rel == "." {
			continue
		}
		result.Paths = append(result.Paths, rel)
		if len(result.Paths) >= limit.files {
			result.Partial = true
			stop()
			break
		}
	}
	if scanner.Err() != nil {
		stop()
	}
	err = cmd.Wait()
	if ctx.Err() != nil || scanner.Err() != nil {
		result.Partial = true
	}
	var exit *exec.ExitError
	if name == "rg" && errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = nil // rg found no files
	}
	return result, err
}

func splitNull(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, 0); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return 0, nil, errors.New("unterminated file name")
	}
	return 0, nil, nil
}

var errFileLimit = errors.New("file limit reached")

func scanGo(ctx context.Context, root string, limit limits) Result {
	if ctx.Err() != nil {
		return Result{Partial: true}
	}
	root = filepath.Clean(root)
	prefix := rootWithSeparator(root)
	rules := readIgnore(ctx, root)
	var result Result
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || full == root {
			return nil
		}
		relative := filepath.ToSlash(strings.TrimPrefix(full, prefix))
		name := entry.Name()
		isDir := entry.IsDir()
		ignored := strings.HasPrefix(name, ".") || isDir && (name == "vendor" || name == "node_modules")
		if ignored || rules.ignored(relative, isDir) {
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}
		if isDir {
			if strings.Count(relative, "/")+1 >= limit.depth {
				result.Partial = true
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			result.Paths = append(result.Paths, relative)
			if len(result.Paths) >= limit.files {
				return errFileLimit
			}
		}
		return nil
	})
	result.Partial = result.Partial || err != nil || ctx.Err() != nil
	return result
}

func rootWithSeparator(root string) string {
	if strings.HasSuffix(root, string(filepath.Separator)) {
		return root
	}
	return root + string(filepath.Separator)
}

type ignoreRule struct {
	pattern    []string
	directory  bool
	rooted     bool
	reincluded bool
}

type ignoreRules []ignoreRule

func readIgnore(ctx context.Context, root string) ignoreRules {
	name := filepath.Join(root, ".gitignore")
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	var rules ignoreRules
	scanner := bufio.NewScanner(f)
	for ctx.Err() == nil && scanner.Scan() {
		pattern := strings.TrimRight(scanner.Text(), " ")
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		reincluded := strings.HasPrefix(pattern, "!")
		pattern = strings.TrimPrefix(pattern, "!")
		directory := strings.HasSuffix(pattern, "/")
		pattern = strings.TrimSuffix(pattern, "/")
		rules = append(rules, ignoreRule{
			pattern: strings.Split(strings.TrimPrefix(pattern, "/"), "/"), rooted: strings.Contains(pattern, "/"),
			directory: directory, reincluded: reincluded,
		})
	}
	return rules
}

func (rules ignoreRules) ignored(relative string, directory bool) bool {
	ignored := false
	parts := strings.Split(relative, "/")
	for _, rule := range rules {
		if rule.directory && !directory {
			continue
		}
		target := parts
		if !rule.rooted {
			target = parts[len(parts)-1:]
		}
		if matchIgnore(rule.pattern, target) {
			ignored = !rule.reincluded
		}
	}
	return ignored
}

func matchIgnore(pattern, target []string) bool {
	// If a later component fails, let the last ** consume one more segment.
	// Other components match exactly one segment.
	globstar, consumed := -1, 0
	i, j := 0, 0
	for j < len(target) {
		if i < len(pattern) && pattern[i] == "**" {
			if i == len(pattern)-1 {
				return true
			}
			globstar, consumed = i, j
			i++
			continue
		}
		if i < len(pattern) {
			if ok, _ := path.Match(pattern[i], target[j]); ok {
				i, j = i+1, j+1
				continue
			}
		}
		if globstar < 0 {
			return false
		}
		consumed++
		i, j = globstar+1, consumed
	}
	return i == len(pattern)
}
