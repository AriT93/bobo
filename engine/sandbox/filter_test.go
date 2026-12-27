package sandbox

import (
	"encoding/binary"
	"testing"

	"golang.org/x/net/bpf"
)

func TestFilter(t *testing.T) {
	for name, m := range machines {
		p := filter(m, 1234)
		vm, err := bpf.NewVM(p)
		if err != nil {
			t.Fatal(name, err)
		}
		if raw, err := bpf.Assemble(p); err != nil || len(raw) > 4096 {
			t.Fatal(name, len(raw), err)
		}
		run := func(arch, nr uint32, args ...uint32) uint32 {
			// The virtual machine loads big endian words, the kernel its own.
			data := make([]byte, 64)
			binary.BigEndian.PutUint32(data, nr)
			binary.BigEndian.PutUint32(data[4:], arch)
			for i, a := range args {
				binary.BigEndian.PutUint32(data[16+8*i:], a)
			}
			v, err := vm.Run(data)
			if err != nil {
				t.Fatal(name, err)
			}
			return uint32(v)
		}
		special := map[uint32]bool{m.clone: true, m.clone3: true, m.tgkill: true, m.kill: true, m.fcntl: true, m.prctl: true}
		allowed := map[uint32]bool{}
		for _, nr := range m.allow {
			if special[nr] || allowed[nr] {
				t.Errorf("%s: number %d is there twice", name, nr)
			}
			allowed[nr] = true
		}
		for nr := range uint32(1000) {
			for _, bit := range []uint32{0, 0x40000000} { // the x32 calls
				want := uint32(retPerm)
				if allowed[nr] && bit == 0 {
					want = retAllow
				}
				if got := run(m.arch, nr|bit); !special[nr] && got != want {
					t.Errorf("%s: call %d gives %#x", name, nr|bit, got)
				}
			}
			if got := run(0x40000003, nr); got != retPerm { // i386
				t.Errorf("%s: call %d of i386 gives %#x", name, nr, got)
			}
		}
		for _, c := range []struct {
			nr   uint32
			args []uint32
			want uint32
		}{
			{m.clone, []uint32{0x50f00}, retAllow},             // the Go runtime
			{m.clone, []uint32{0x3d0f00}, retAllow},            // glibc
			{m.clone, []uint32{17}, retPerm},                   // fork
			{m.clone, []uint32{0x4111}, retPerm},               // vfork
			{m.clone, []uint32{0x50f00 | 0x10000000}, retPerm}, // user namespace
			{m.clone3, nil, retNoSys},
			{m.tgkill, []uint32{1234, 1, 9}, retAllow},
			{m.tgkill, []uint32{1235, 1, 9}, retPerm},
			{m.kill, []uint32{1234, 9}, retAllow},
			{m.kill, []uint32{0, 9}, retPerm},
			{m.kill, []uint32{0xffffffff, 9}, retPerm},
			{m.fcntl, []uint32{0, 3}, retAllow},
			{m.fcntl, []uint32{0, 8}, retPerm}, // SETOWN
			{m.prctl, []uint32{prSetVMA}, retAllow},
			{m.prctl, []uint32{1}, retPerm}, // SET_PDEATHSIG
		} {
			if got := run(m.arch, c.nr, c.args...); got != c.want {
				t.Errorf("%s: call %d%v gives %#x", name, c.nr, c.args, got)
			}
		}
	}
}
