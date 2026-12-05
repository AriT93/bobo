package secrets

import (
	"context"
	"net"
	"os"
	"os/user"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func keePassSocketPaths(context.Context) []string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		name := os.Getenv("USER")
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
		dir = filepath.Join(os.TempDir(), "runtime-"+name)
	}
	return []string{
		filepath.Join(dir, "app", "org.keepassxc.KeePassXC", keePassSocketName),
		filepath.Join(dir, keePassSocketName),
	}
}

func sameKeePassUser(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var same bool
	err = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		same = err == nil && cred.Uid == uint32(os.Geteuid())
	})
	return err == nil && same
}
