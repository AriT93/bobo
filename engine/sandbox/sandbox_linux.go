package sandbox

import (
	"bufio"
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

const fdDir = "/proc/self/fd"

type extra struct{}

func (extra) release() {}

// offMain runs f on a thread that is not the main thread of the process. Landlock
// takes the main thread for the whole process: if that thread were in the domain
// of a child, the child could send us signals.
func offMain(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if unix.Gettid() != unix.Getpid() {
		f()
		return
	}
	// The main thread is taken until the other goroutine has a thread.
	locked := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		close(locked)
		f()
	}()
	<-locked
}

// start confines the calling thread and lets it start the program, which
// inherits no_new_privs, the empty capabilities and the Landlock domain. The
// goroutine never gives the thread back, so it ends with the goroutine and no
// other code runs on it. It cannot end earlier, as that would send the signal
// that enter asks for.
func (p *Process) start(c Config) error {
	runtime.LockOSThread()
	path := c.Path
	// Starting ourselves this way works after an update replaced the file.
	if self, err := os.Executable(); err == nil && self == path {
		if _, err := os.Stat("/proc/self/exe"); err == nil {
			path = "/proc/self/exe"
		}
	}
	flags := []uintptr{0}
	if !c.Off {
		// Nothing here is fatal. The child finds out what is in force.
		if unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) == nil {
			run, read := needs(path)
			restrictFiles(run, append(read, c.Read...))
		}
		dropCapabilities()
		flags = []uintptr{unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNET | unix.CLONE_NEWIPC | unix.CLONE_NEWUTS, 0}
	}
	var err error
	for _, f := range flags {
		p.cmd = command(c, path, c.Args...)
		p.cmd.Args[0] = c.Path
		p.cmd.Dir = "/"
		// No user is mapped into the new namespace. The child stays the same
		// user for file permissions and has no capabilities.
		p.cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: f}
		if err = p.cmd.Start(); err == nil {
			break
		}
	}
	return err
}

func dropCapabilities() error {
	var none [2]unix.CapUserData
	return unix.Capset(&unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}, &none[0])
}

// needs lists what the program executes and reads before it calls Enter.
func needs(path string) (run, read []string) {
	run, read = []string{path}, []string{"/etc/localtime", "/usr/share/zoneinfo"}
	if raceEnabled {
		read = append(read, "/proc")
	}
	f, err := elf.Open(path)
	if err != nil {
		return run, read
	}
	defer f.Close()
	for _, s := range f.Progs {
		if s.Type != elf.PT_INTERP {
			continue
		}
		// Built with cgo. The kernel executes the loader, and that reads the
		// libraries. Some systems keep programs below /usr/lib.
		if loader, err := io.ReadAll(io.LimitReader(s.Open(), 4096)); err == nil {
			run = append(run, string(bytes.TrimRight(loader, "\x00")))
		}
		read = append(read, "/lib", "/lib64", "/usr/lib", "/usr/lib64", "/etc/ld.so.cache")
	}
	return run, read
}

func landlockABI() int {
	n, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(n)
}

// restrictFiles puts the thread into a Landlock domain in which it can only
// execute and read the given paths. It asks for all that the kernel's version
// knows. Its rules for TCP do not cover multipath TCP, which Go listens with.
func restrictFiles(run, read []string) error {
	abi := landlockABI()
	if abi < 1 {
		return unix.ENOSYS
	}
	// Up to LANDLOCK_ACCESS_FS_MAKE_SYM. Older kernels want a shorter struct.
	attr := unix.LandlockRulesetAttr{Handled_access_fs: 1<<13 - 1}
	size := unsafe.Offsetof(attr.Handled_access_net)
	if abi >= 2 {
		attr.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		attr.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if abi >= 4 {
		attr.Handled_access_net = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
		size = unsafe.Offsetof(attr.Scoped)
	}
	if abi >= 5 {
		attr.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	if abi >= 6 {
		attr.Scoped = unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL
		size = unsafe.Offsetof(attr.Quiet_access_fs)
	}
	set, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), size, 0)
	if errno != 0 {
		return errno
	}
	defer unix.Close(int(set))
	for i, path := range append(slices.Clone(run), read...) {
		fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			continue
		}
		rule := unix.LandlockPathBeneathAttr{Allowed_access: unix.LANDLOCK_ACCESS_FS_READ_FILE, Parent_fd: int32(fd)}
		if i < len(run) {
			rule.Allowed_access |= unix.LANDLOCK_ACCESS_FS_EXECUTE
		}
		var st unix.Stat_t
		if unix.Fstat(fd, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR {
			rule.Allowed_access |= unix.LANDLOCK_ACCESS_FS_READ_DIR
		}
		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, set, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		unix.Close(fd)
		if errno != 0 {
			return errno
		}
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, set, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// skipFilter lets a test see what the other layers do.
var skipFilter bool

func enter(s *Status) {
	// The kernel ends us when the thread that started us does. A later call
	// cannot undo it, as the filter does not allow prctl.
	s.add("parent death signal", unix.Prctl(unix.PR_SET_PDEATHSIG, uintptr(unix.SIGKILL), 0, 0, 0))
	if v, err := unix.PrctlRetInt(unix.PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0); err != nil || v != 1 {
		s.add("no_new_privs", fmt.Errorf("refused"))
	} else {
		s.add("no_new_privs", nil)
	}
	if os.Getpid() == 1 {
		s.add("namespaces", nil)
	} else {
		s.add("namespaces", fmt.Errorf("refused"))
	}
	abi := landlockABI()
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	switch {
	case abi == 0:
		s.add("landlock", fmt.Errorf("not in this kernel"))
	case err == nil:
		unix.Close(fd)
		s.add("landlock", fmt.Errorf("refused"))
	default:
		s.add(fmt.Sprintf("landlock %d", abi), nil)
	}
	if !skipFilter {
		s.add("seccomp", installFilter())
	}
}

// installFilter applies the filter to all threads.
func installFilter() error {
	m, ok := machines[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("no filter for %s", runtime.GOARCH)
	}
	raw, err := bpf.Assemble(filter(m, os.Getpid()))
	if err != nil {
		return err
	}
	p := make([]unix.SockFilter, len(raw))
	for i, r := range raw {
		p[i] = unix.SockFilter{Code: r.Op, Jt: r.Jt, Jf: r.Jf, K: r.K}
	}
	prog := unix.SockFprog{Len: uint16(len(p)), Filter: &p[0]}
	tid, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(p)
	if errno != 0 {
		return errno
	}
	if tid != 0 {
		return fmt.Errorf("thread %d kept another filter", tid)
	}
	return nil
}

// limitMemory bounds private writable memory. The race detector maps terabytes
// of it that it never uses.
func limitMemory(n uint64) error {
	if raceEnabled {
		return nil
	}
	return limit(unix.RLIMIT_DATA, n)
}

// memory is the resident and swapped memory.
func memory(p *Process) (int64, error) {
	n, err := statusKiB("/proc/"+strconv.Itoa(p.Pid())+"/status", "VmRSS:", "VmSwap:")
	return n << 10, err
}

func statusKiB(file string, names ...string) (sum int64, err error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	found := false
	for s := bufio.NewScanner(f); s.Scan(); {
		for _, name := range names {
			if rest, ok := strings.CutPrefix(s.Text(), name); ok {
				n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(rest, "kB")), 10, 64)
				if err != nil {
					return 0, err
				}
				sum, found = sum+n, true
			}
		}
	}
	if !found { // it has ended
		return 0, exec.ErrNotFound
	}
	return sum, nil
}
