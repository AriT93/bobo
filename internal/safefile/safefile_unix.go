//go:build unix

package safefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// errLinked marks an append destination with more than one hard link.
var errLinked = errors.New("multiply linked")

// A file created by linking a finished temp file into place (as
// export.EnsureInbox does) has two links until the temp name is removed.
// Appends retry for up to linkWait before refusing such a file.
const (
	linkWait  = 100 * time.Millisecond
	linkRetry = 5 * time.Millisecond
)

func resolveReplace(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return path, errIfUnexpectedLstat(err)
	}
	if !owned(info) {
		return "", fmt.Errorf("unsafe symbolic link %q: not owned by current user", path)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("unsafe symbolic link %q: %w", path, err)
	}
	targetInfo, err := os.Stat(target)
	if err != nil || !targetInfo.Mode().IsRegular() || !owned(targetInfo) {
		return "", fmt.Errorf("unsafe symbolic link target %q", target)
	}
	return target, nil
}

func appendFile(path string, data []byte) error {
	resolved, err := resolveAppend(path)
	if err != nil {
		return err
	}
	flags := syscall.O_WRONLY | syscall.O_APPEND | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	f, err := openAppend(resolved, flags|syscall.O_CREAT|syscall.O_EXCL)
	if errors.Is(err, syscall.EEXIST) {
		f, err = openAppend(resolved, flags)
		for deadline := time.Now().Add(linkWait); errors.Is(err, errLinked) && time.Now().Before(deadline); {
			time.Sleep(linkRetry)
			f, err = openAppend(resolved, flags)
		}
	}
	if err != nil {
		return err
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
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return path, nil
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	if !owned(info) {
		return "", fmt.Errorf("unsafe symbolic link %q: not owned by current user", path)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("unsafe symbolic link %q: %w", path, err)
	}
	info, err = os.Stat(target)
	if err != nil || !info.Mode().IsRegular() || !owned(info) {
		return "", fmt.Errorf("unsafe symbolic link target %q", target)
	}
	return target, nil
}

func openAppend(path string, flags int) (*os.File, error) {
	fd, err := syscall.Open(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || int(st.Uid) != os.Geteuid() {
		_ = f.Close()
		return nil, fmt.Errorf("unsafe append destination %q", path)
	}
	if st.Nlink != 1 {
		_ = f.Close()
		return nil, fmt.Errorf("unsafe append destination %q: %w", path, errLinked)
	}
	return f, nil
}

func owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

func errIfUnexpectedLstat(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
