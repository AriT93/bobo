//go:build unix

package bidi

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/AriT93/bobo/internal/engine"
	"golang.org/x/sys/unix"
)

// Firefox holds a record lock on .parentlock. The file itself can remain
// after a clean exit.
func CheckProfileInUse(dir string) (*engine.ProfileInUseError, error) {
	f, err := os.Open(filepath.Join(dir, ".parentlock"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lock := unix.Flock_t{Type: unix.F_WRLCK}
	if err := unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lock); err != nil {
		return nil, err
	}
	if lock.Type == unix.F_UNLCK {
		return nil, nil
	}
	return &engine.ProfileInUseError{Dir: dir, PID: int(lock.Pid), Command: "Firefox"}, nil
}

func lockProfile(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, marker), os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, &engine.ProfileInUseError{Dir: dir, Command: "bobo"}
		}
		return nil, err
	}
	return f, nil
}
