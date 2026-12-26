package bidi

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/AriT93/bobo/internal/engine"
	"golang.org/x/sys/windows"
)

func CheckProfileInUse(dir string) (*engine.ProfileInUseError, error) {
	f, err := os.Open(filepath.Join(dir, "parent.lock"))
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return &engine.ProfileInUseError{Dir: dir, Command: "Firefox"}, nil
	}
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, f.Close()
}

func lockProfile(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, marker), os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err != nil {
		f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, &engine.ProfileInUseError{Dir: dir, Command: "bobo"}
		}
		return nil, err
	}
	return f, nil
}
