package cli

import (
	"context"
	"fmt"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"git.turetzky.org/bobo/bobo/internal/safefile"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"git.turetzky.org/bobo/bobo/man"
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
	path := filepath.Join(dir, "bobo.1")
	if err := replaceManual(path, man.Page, 0o644); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(context.Background(), "manpath")
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	if out, e := cmd.Output(); e == nil && !manPathHas(out, manRoot) {
		fmt.Fprintf(os.Stderr, "bobo: %s may not be on manpath; add %s to MANPATH\n", manRoot, manRoot)
	}
	return path, nil
}

func installInfoPage(infoDir string, getenv func(string) string) (string, error) {
	if infoDir == "" {
		home := getenv("HOME")
		if home == "" {
			return "", fmt.Errorf("HOME is not set")
		}
		infoDir = filepath.Join(home, ".local", "share", "info")
	}
	path := filepath.Join(infoDir, "bobo.info")
	if err := replaceManual(path, man.Info, 0o644); err != nil {
		return "", err
	}
	if tool, err := exec.LookPath("install-info"); err == nil {
		cmd := exec.CommandContext(context.Background(), tool, "--info-dir="+infoDir, path)
		cmd.Env = procenv.WithoutNotionToken(os.Environ())
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("install-info: %w: %s", err, strings.TrimSpace(string(out)))
		}
	}
	if infoDir != "/usr/share/info" && infoDir != "/usr/local/share/info" && !infoPathHas(getenv("INFOPATH"), infoDir) {
		fmt.Fprintf(os.Stderr, "bobo: add %s to INFOPATH to find this manual\n", infoDir)
	}
	return path, nil
}

func replaceManual(path string, data []byte, mode os.FileMode) error {
	if err := safefile.Replace(path, func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func infoPathHas(value, dir string) bool {
	for _, p := range strings.Split(value, string(os.PathListSeparator)) {
		if filepath.Clean(p) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func manPathHas(output []byte, root string) bool {
	for _, p := range strings.Split(strings.TrimSpace(string(output)), string(os.PathListSeparator)) {
		if filepath.Clean(p) == filepath.Clean(root) {
			return true
		}
	}
	return false
}
