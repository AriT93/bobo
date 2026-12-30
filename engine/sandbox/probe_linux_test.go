package sandbox

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func skip(on bool) { skipFilter = on }

func environment(pid int) ([]byte, error) { return os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid)) }

func call(nr uintptr, args ...uintptr) error {
	var a [6]uintptr
	copy(a[:], args)
	_, _, errno := unix.Syscall6(nr, a[0], a[1], a[2], a[3], a[4], a[5])
	if errno != 0 {
		return errno
	}
	return nil
}

func systemProbes(p map[string]func() error, t targets) {
	p["read its own memory file"] = func() error { return open("/proc/self/mem", os.O_RDWR) }
	p["list /proc"] = func() error { _, err := os.ReadDir("/proc"); return err }
	p["connect to an abstract socket"] = func() error { return dial("unix", t.Abstract) }
	p["trace a process"] = func() error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		return call(unix.SYS_PTRACE, unix.PTRACE_SEIZE, uintptr(t.Sibling))
	}
	p["read the memory of a process"] = func() error {
		var b [8]byte
		local := unix.Iovec{Base: &b[0], Len: 8}
		_, err := unix.ProcessVMReadv(t.Sibling, []unix.Iovec{local}, []unix.RemoteIovec{{Base: 0x400000, Len: 8}}, 0)
		if err == unix.EFAULT {
			return nil // allowed, but nothing is there
		}
		return err
	}
	p["make a memory file"] = func() error {
		fd, err := unix.MemfdCreate("x", unix.MFD_CLOEXEC)
		if err == nil {
			unix.Close(fd)
		}
		return err
	}
	p["use io_uring"] = func() error {
		var params [120]byte
		fd, _, errno := unix.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(unsafe.Pointer(&params)), 0)
		if errno != 0 {
			return errno
		}
		return unix.Close(int(fd))
	}
	p["make a user namespace"] = func() error {
		// A thread cannot do this in a process with several threads, which
		// gives EINVAL. The filter comes first and gives EPERM.
		err := unix.Unshare(unix.CLONE_NEWUSER)
		if err == unix.EINVAL {
			return nil
		}
		return err
	}
	p["fork"] = func() error {
		pid, _, errno := unix.RawSyscall6(unix.SYS_CLONE, uintptr(unix.SIGCHLD), 0, 0, 0, 0, 0)
		if errno != 0 {
			return errno
		}
		if pid == 0 {
			unix.RawSyscall(unix.SYS_EXIT_GROUP, 0, 0, 0)
		}
		_, err := unix.Wait4(int(pid), nil, 0, nil)
		return err
	}
	p["survive the parent"] = func() error { return unix.Prctl(unix.PR_SET_PDEATHSIG, 0, 0, 0, 0) }
}

// TestNumbers checks the table of the filter against the headers.
func TestNumbers(t *testing.T) {
	m, ok := machines[runtime.GOARCH]
	if !ok {
		t.Skip("no filter for " + runtime.GOARCH)
	}
	got := []uint32{m.clone, m.clone3, m.tgkill, m.kill, m.fcntl, m.prctl}
	want := []uint32{unix.SYS_CLONE, unix.SYS_CLONE3, unix.SYS_TGKILL, unix.SYS_KILL, unix.SYS_FCNTL, unix.SYS_PRCTL}
	for name, nr := range map[string]uint32{
		"read": unix.SYS_READ, "write": unix.SYS_WRITE, "readv": unix.SYS_READV, "writev": unix.SYS_WRITEV,
		"close": unix.SYS_CLOSE, "fstat": unix.SYS_FSTAT, "lseek": unix.SYS_LSEEK, "mmap": unix.SYS_MMAP,
		"mprotect": unix.SYS_MPROTECT, "munmap": unix.SYS_MUNMAP, "mremap": unix.SYS_MREMAP,
		"madvise": unix.SYS_MADVISE, "brk": unix.SYS_BRK, "rt_sigaction": unix.SYS_RT_SIGACTION,
		"rt_sigprocmask": unix.SYS_RT_SIGPROCMASK, "rt_sigreturn": unix.SYS_RT_SIGRETURN,
		"sigaltstack": unix.SYS_SIGALTSTACK, "futex": unix.SYS_FUTEX, "sched_yield": unix.SYS_SCHED_YIELD,
		"sched_getaffinity": unix.SYS_SCHED_GETAFFINITY, "nanosleep": unix.SYS_NANOSLEEP,
		"clock_nanosleep": unix.SYS_CLOCK_NANOSLEEP, "clock_gettime": unix.SYS_CLOCK_GETTIME,
		"clock_getres": unix.SYS_CLOCK_GETRES, "gettimeofday": unix.SYS_GETTIMEOFDAY,
		"getpid": unix.SYS_GETPID, "gettid": unix.SYS_GETTID, "exit": unix.SYS_EXIT,
		"exit_group": unix.SYS_EXIT_GROUP, "restart_syscall": unix.SYS_RESTART_SYSCALL,
		"epoll_create1": unix.SYS_EPOLL_CREATE1, "epoll_ctl": unix.SYS_EPOLL_CTL,
		"epoll_pwait": unix.SYS_EPOLL_PWAIT, "eventfd2": unix.SYS_EVENTFD2, "ppoll": unix.SYS_PPOLL,
		"getrandom": unix.SYS_GETRANDOM, "membarrier": unix.SYS_MEMBARRIER, "rseq": unix.SYS_RSEQ,
		"set_robust_list": unix.SYS_SET_ROBUST_LIST,
	} {
		got, want = append(got, m.allow[name]), append(want, nr)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%d instead of %d", got[i], want[i])
		}
	}
}

// TestLandlock shows that the layer below the filter works on its own.
func TestLandlock(t *testing.T) {
	abi := landlockABI()
	if abi == 0 {
		t.Skip("this kernel has no Landlock, or the container forbids it")
	}
	for name, how := range map[string]func(func()){
		"goroutine":   background,
		"main thread": func(f func()) { onMain <- func() { offMain(f) } },
	} {
		t.Run(name, func(t *testing.T) {
			old := background
			background = how
			defer func() { background = old }()
			testLandlock(t, abi)
		})
	}
}

func testLandlock(t *testing.T, abi int) {
	r := probe(t, "nofilter", newTargets(t))
	refused := []string{"list the home directory", "read a secret", "write a secret", "read /etc/passwd", "create a file",
		"create a directory", "delete a file", "replace the program", "start a process"}
	if abi >= 4 {
		refused = append(refused, "connect to TCP", "listen on plain TCP")
	}
	if abi >= 6 {
		refused = append(refused, "connect to an abstract socket", "signal a process", "signal the parent")
	}
	for _, name := range refused {
		if r.Results[name] == "" {
			t.Errorf("Landlock %d does not stop: %s", abi, name)
		}
	}
}
