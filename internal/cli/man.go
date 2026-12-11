package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"git.turetzky.org/ari/bobo/man"
)

func installManPage(manRoot string, getenv func(string) string) (string, error) {
	if manRoot == "" {
		base := getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(getenv("HOME"), ".local", "share")
		}
		manRoot = filepath.Join(base, "man")
	}
	dir := filepath.Join(manRoot, "man1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(manRoot, 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "bobo.1")
	f, err := os.CreateTemp(dir, ".bobo.1-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0o644); err == nil {
		_, err = f.Write(man.Page)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err = os.Rename(tmp, path); err != nil {
		return "", err
	}
	if out, e := exec.CommandContext(context.Background(), "manpath").Output(); e == nil && !manPathHas(out, manRoot) {
		fmt.Fprintf(os.Stderr, "bobo: %s may not be on manpath; add %s to MANPATH\n", manRoot, manRoot)
	}
	return path, nil
}

func manPathHas(output []byte, root string) bool {
	for _, p := range strings.Split(strings.TrimSpace(string(output)), string(os.PathListSeparator)) {
		if filepath.Clean(p) == filepath.Clean(root) {
			return true
		}
	}
	return false
}
