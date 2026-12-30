package sandbox

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

const fdDir = "/dev/fd"

type extra struct{}

func (extra) release() {}

// profile denies everything that is not named. The program may start itself
// again, which gives it nothing new, but it cannot fork. process-info needs its
// own rule: without it kern.procargs2 gives the environment of every process
// of the user, whatever the default is.
const profile = `(version 1)
(deny default)
(allow process-exec (literal (param "PROGRAM")))
(deny process-info*)
(allow file-read* (literal (param "PROGRAM")))
(allow file-read-data (literal "/"))
(allow file-read* (literal "/dev/fd"))
(allow file-read-metadata (literal "/etc") (literal "/var") (literal "/usr/share/zoneinfo"))
(allow file-read* (literal "/private/etc/localtime") (subpath "/private/var/db/timezone"))
(allow sysctl-read (sysctl-name-prefix "hw.optional.")
	(sysctl-name "hw.ncpu" "hw.pagesize" "hw.pagesize_compat" "kern.maxfilesperproc"
		"kern.osrelease" "kern.osproductversion" "kern.osversion")) ; for the race detector
(allow signal (target self))
`

// offMain matters on Linux only.
func offMain(f func()) { f() }

func (p *Process) start(c Config) error {
	path, err := filepath.EvalSymlinks(c.Path)
	if err != nil {
		return err
	}
	if c.Off {
		p.cmd = command(c, path, c.Args...)
	} else {
		args := []string{"-D", "PROGRAM=" + path, "-p", profile, path}
		p.cmd = command(c, "/usr/bin/sandbox-exec", append(args, c.Args...)...)
	}
	p.cmd.Dir = "/"
	return p.cmd.Start()
}

// enter has nothing to do: sandbox-exec applied the profile before the program
// started, or nobody did.
func enter(s *Status) {
	var err error
	if len(leaks()) > 0 {
		err = errors.New("not applied")
	}
	s.add("sandbox-exec", err)
}

// limitMemory does nothing, since macOS ignores such limits.
func limitMemory(uint64) error { return nil }

// memory returns the footprint, which includes compressed and swapped pages.
func memory(p *Process) (int64, error) {
	// proc_pid_rusage(pid, RUSAGE_INFO_V0, buf) of libproc
	const sysProcInfo, callPidRusage, footprintAt = 336, 9, 72
	var buf [96]byte
	_, _, errno := unix.Syscall6(sysProcInfo, callPidRusage, uintptr(p.Pid()), 0, 0, uintptr(unsafe.Pointer(&buf)), 0)
	if errno != 0 {
		return 0, os.NewSyscallError("proc_info", errno)
	}
	return int64(binary.NativeEndian.Uint64(buf[footprintAt:])), nil
}
