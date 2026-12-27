//go:build unix

package sandbox

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// leaks tries what the sandbox must stop, whatever its parts have reported.
func leaks() (open []string) {
	if fd, err := unix.Open("/etc/hosts", unix.O_RDONLY|unix.O_CLOEXEC, 0); err == nil || err == unix.ENOENT {
		open = append(open, "reading files")
		if err == nil {
			unix.Close(fd)
		}
	}
	// Connecting a UDP socket sends nothing.
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err == nil {
		err = unix.Connect(fd, &unix.SockaddrInet4{Port: 9, Addr: [4]byte{127, 0, 0, 1}})
		unix.Close(fd)
	}
	if err != unix.EPERM && err != unix.EACCES {
		open = append(open, "using the network")
	}
	return open
}

// closeInherited closes what the parent, or its parent, left open. The Go
// runtime's own files have the close-on-exec flag, and inherited files cannot
// have it.
func closeInherited() {
	var fds []int
	if dir, err := os.Open(fdDir); err == nil {
		names, _ := dir.Readdirnames(-1)
		dir.Close()
		for _, name := range names {
			if fd, err := strconv.Atoi(name); err == nil {
				fds = append(fds, fd)
			}
		}
	} else { // Landlock does not let us look
		for fd := range 4096 {
			fds = append(fds, fd)
		}
	}
	for _, fd := range fds {
		if fd <= 2 {
			continue
		}
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil && flags&unix.FD_CLOEXEC == 0 {
			unix.Close(fd)
		}
	}
}

func limit(what int, n uint64) error {
	return unix.Setrlimit(what, &unix.Rlimit{Cur: n, Max: n})
}

func limitResources(s *Status, memory int64) {
	err := limit(unix.RLIMIT_CORE, 0)
	if err == nil {
		err = limit(unix.RLIMIT_FSIZE, 0)
	}
	if err == nil {
		err = limit(unix.RLIMIT_NOFILE, 64)
	}
	if err == nil && memory > 0 {
		err = limitMemory(uint64(memory))
	}
	s.add("rlimits", err)
}
