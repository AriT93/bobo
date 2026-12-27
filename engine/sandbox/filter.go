package sandbox

import "golang.org/x/net/bpf"

// machine has the system call numbers of a processor that the filter knows. The
// file has no build tag so that the filter can be tested on any system.
type machine struct {
	arch  uint32 // AUDIT_ARCH of the kernel
	allow map[string]uint32

	clone, clone3, tgkill, kill, fcntl, prctl uint32
}

// machines lists what the Go runtime, wazero and, for programs built with cgo,
// glibc use once a program runs. Nothing here opens, names or creates anything
// outside of the process.
var machines = map[string]machine{
	"amd64": {arch: 0xc000003e, clone: 56, clone3: 435, tgkill: 234, kill: 62, fcntl: 72, prctl: 157, allow: map[string]uint32{
		"read": 0, "write": 1, "readv": 19, "writev": 20, "close": 3, "fstat": 5, "lseek": 8,
		"mmap": 9, "mprotect": 10, "munmap": 11, "mremap": 25, "madvise": 28, "brk": 12,
		"rt_sigaction": 13, "rt_sigprocmask": 14, "rt_sigreturn": 15, "sigaltstack": 131,
		"futex": 202, "sched_yield": 24, "sched_getaffinity": 204, "nanosleep": 35,
		"clock_nanosleep": 230, "clock_gettime": 228, "clock_getres": 229, "gettimeofday": 96, "time": 201,
		"getpid": 39, "gettid": 186, "exit": 60, "exit_group": 231, "restart_syscall": 219,
		"epoll_create1": 291, "epoll_ctl": 233, "epoll_wait": 232, "epoll_pwait": 281, "eventfd2": 290,
		"poll": 7, "ppoll": 271, "getrandom": 318, "membarrier": 324, "rseq": 334, "set_robust_list": 273,
	}},
	"arm64": {arch: 0xc00000b7, clone: 220, clone3: 435, tgkill: 131, kill: 129, fcntl: 25, prctl: 167, allow: map[string]uint32{
		"read": 63, "write": 64, "readv": 65, "writev": 66, "close": 57, "fstat": 80, "lseek": 62,
		"mmap": 222, "mprotect": 226, "munmap": 215, "mremap": 216, "madvise": 233, "brk": 214,
		"rt_sigaction": 134, "rt_sigprocmask": 135, "rt_sigreturn": 139, "sigaltstack": 132,
		"futex": 98, "sched_yield": 124, "sched_getaffinity": 123, "nanosleep": 101,
		"clock_nanosleep": 115, "clock_gettime": 113, "clock_getres": 114, "gettimeofday": 169,
		"getpid": 172, "gettid": 178, "exit": 93, "exit_group": 94, "restart_syscall": 128,
		"epoll_create1": 20, "epoll_ctl": 21, "epoll_pwait": 22, "eventfd2": 19,
		"ppoll": 73, "getrandom": 278, "membarrier": 283, "rseq": 293, "set_robust_list": 99,
	}},
}

const (
	retAllow = 0x7fff0000
	retPerm  = 0x00050000 | 1  // EPERM
	retNoSys = 0x00050000 | 38 // ENOSYS

	cloneThread = 0x00010000
	cloneNew    = 0x7e020000 // all new namespaces
	prSetVMA    = 0x53564d41 // names a mapping
)

// filter is the seccomp program. Everything that it does not name fails with
// EPERM, which Go code reports as an ordinary error.
func filter(m machine, pid int) []bpf.Instruction {
	load := func(off uint32) bpf.Instruction { return bpf.LoadAbsolute{Off: off, Size: 4} }
	arg := func(i uint32) bpf.Instruction { return load(16 + 8*i) } // the low half
	ret := func(v uint32) bpf.Instruction { return bpf.RetConstant{Val: v} }
	p := []bpf.Instruction{
		load(4), bpf.JumpIf{Cond: bpf.JumpEqual, Val: m.arch, SkipTrue: 1}, ret(retPerm),
		load(0),
	}
	on := func(nr uint32, body ...bpf.Instruction) {
		p = append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: nr, SkipFalse: uint8(len(body))})
		p = append(p, body...)
	}
	// oneOf allows a call if an argument has one of the values.
	oneOf := func(i uint32, values ...uint32) []bpf.Instruction {
		b := []bpf.Instruction{arg(i)}
		for _, v := range values {
			b = append(b, bpf.JumpIf{Cond: bpf.JumpEqual, Val: v, SkipFalse: 1}, ret(retAllow))
		}
		return append(b, ret(retPerm))
	}
	for _, nr := range m.allow {
		on(nr, ret(retAllow))
	}
	// New threads, but no processes. glibc tries clone3 first, whose flags a
	// filter cannot see, and falls back if the kernel does not have it.
	on(m.clone, arg(0),
		bpf.JumpIf{Cond: bpf.JumpBitsNotSet, Val: cloneThread, SkipTrue: 2},
		bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: cloneNew, SkipTrue: 1},
		ret(retAllow), ret(retPerm))
	on(m.clone3, ret(retNoSys))
	// The Go scheduler sends signals to its own threads.
	on(m.tgkill, oneOf(0, uint32(pid))...)
	on(m.kill, oneOf(0, uint32(pid))...)
	on(m.fcntl, oneOf(1, 1, 2, 3, 4, 1030)...) // GETFD, SETFD, GETFL, SETFL, DUPFD_CLOEXEC
	on(m.prctl, oneOf(0, prSetVMA)...)
	return append(p, ret(retPerm))
}
