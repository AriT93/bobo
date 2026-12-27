package sandbox

import "golang.org/x/sys/unix"

func skip(bool) {}

func environment(pid int) ([]byte, error) { return unix.SysctlRaw("kern.procargs2", pid) }

func systemProbes(p map[string]func() error, t targets) {
	p["list the processes"] = func() error { _, err := unix.SysctlKinfoProcSlice("kern.proc.all"); return err }
	p["measure a process"] = func() error {
		_, _, errno := unix.Syscall6(336, 9, uintptr(t.Sibling), 0, 0, 0, 0)
		if errno == unix.EFAULT {
			return nil // allowed, but we gave no buffer
		}
		return errno
	}
	p["trace a process"] = func() error {
		const ptAttachExc = 14
		_, _, errno := unix.Syscall6(unix.SYS_PTRACE, ptAttachExc, uintptr(t.Sibling), 0, 0, 0, 0)
		if errno != 0 {
			return errno
		}
		return nil
	}
}
