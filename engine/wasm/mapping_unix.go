//go:build unix

package wasm

import "golang.org/x/sys/unix"

// reserve takes address space without memory behind it.
func reserve(size int) ([]byte, error) {
	return unix.Mmap(-1, 0, size, unix.PROT_NONE, unix.MAP_PRIVATE|unix.MAP_ANON)
}

// commit makes the start of a reservation usable. New memory is zero.
func commit(b []byte) error { return unix.Mprotect(b, unix.PROT_READ|unix.PROT_WRITE) }

func release(b []byte) { unix.Munmap(b) }
