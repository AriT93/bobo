//go:build !windows

package cli

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// readReadyStdin waits briefly for input, then drains only bytes already
// available. An idle pipe must not keep an interactive bobo invocation
// from starting while its writer remains open.
func readReadyStdin(f *os.File, limit int64) ([]byte, error) {
	fd := int(f.Fd())
	var p []unix.PollFd = []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	_, err := unix.Poll(p, int((100*time.Millisecond)/time.Millisecond))
	if err != nil && !errors.Is(err, unix.EINTR) {
		return nil, err
	}
	if p[0].Revents == 0 {
		return nil, nil
	}
	old, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return nil, err
	}
	if err = unix.SetNonblock(fd, true); err != nil {
		return nil, err
	}
	defer unix.SetNonblock(fd, old&unix.O_NONBLOCK != 0)
	out := make([]byte, 0, 32<<10)
	buf := make([]byte, 32<<10)
	for int64(len(out)) < limit {
		n, readErr := unix.Read(fd, buf)
		if n > 0 {
			out = append(out, buf[:n]...)
		}
		if errors.Is(readErr, unix.EINTR) {
			continue
		}
		if errors.Is(readErr, unix.EAGAIN) || errors.Is(readErr, unix.EWOULDBLOCK) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
		if n == 0 {
			break
		}
	}
	return out, nil
}
