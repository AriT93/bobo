//go:build unix

package html

import (
	"syscall"
	"time"
)

// cpuTime is the processor time of this process. Other programs on a busy
// machine hardly change it, unlike the time on the clock.
func cpuTime() time.Duration {
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) != nil {
		return 0
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}
