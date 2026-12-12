//go:build windows

package safefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func resolveReplace(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("unsafe symbolic link %q: %w", path, err)
	}
	info, err = os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("unsafe symbolic link target %q", target)
	}
	return target, nil
}

func appendFile(path string, data []byte) error {
	resolved, err := resolveAppend(path)
	if err != nil {
		return err
	}
	// Windows does not expose portable owner or link-count checks here. Lstat
	// rejects links and non-regular files; OpenFile uses append mode.
	f, err := os.OpenFile(resolved, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		f, err = os.OpenFile(resolved, os.O_WRONLY|os.O_APPEND, 0600)
	}
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return fmt.Errorf("unsafe append destination %q", resolved)
	}
	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func resolveAppend(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("unsafe append destination %q", path)
		}
		return path, nil
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("unsafe symbolic link %q: %w", path, err)
	}
	info, err = os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("unsafe symbolic link target %q", target)
	}
	return target, nil
}
