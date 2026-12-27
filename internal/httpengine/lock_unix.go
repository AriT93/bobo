//go:build linux || darwin || freebsd || netbsd || openbsd

package httpengine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/AriT93/bobo/internal/engine"
)

// lockProfile takes an advisory lock, which the kernel drops when the
// process ends, so no stale lock can remain.
func lockProfile(dir string) (func(), *engine.ProfileInUseError, error) {
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("lock profile: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		defer f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, inUse(dir, f), nil
		}
		return nil, nil, fmt.Errorf("lock profile: %w", err)
	}
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteString(strconv.Itoa(os.Getpid()))
	}
	return func() { f.Close() }, nil, nil
}

func inUse(dir string, f *os.File) *engine.ProfileInUseError {
	data, _ := io.ReadAll(io.LimitReader(f, 20))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return &engine.ProfileInUseError{Dir: dir, PID: pid, Command: "bobo"}
}

// profileOwner tests the lock without changing the directory.
func profileOwner(dir string) (*engine.ProfileInUseError, error) {
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return inUse(dir, f), nil
	}
	return nil, nil
}
