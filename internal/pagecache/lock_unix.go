//go:build unix

package pagecache

import (
	"os"
	"syscall"
)

func lockCache(f *os.File) error {
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != syscall.EINTR {
			return err
		}
	}
}
