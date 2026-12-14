package secrets

import (
	"context"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func keePassSocketPaths(ctx context.Context) []string {
	// Current KeePassXC uses the OS user temp directory. Older releases
	// can use TMPDIR, so try it too when it differs.
	path := filepath.Join(os.TempDir(), keePassSocketName)
	cmd := exec.CommandContext(ctx, "/usr/bin/getconf", "DARWIN_USER_TEMP_DIR")
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	out, err := cmd.Output()
	if dir := strings.TrimSpace(string(out)); err == nil && filepath.IsAbs(dir) {
		if preferred := filepath.Join(dir, keePassSocketName); preferred != path {
			return []string{preferred, path}
		}
	}
	return []string{path}
}

func sameKeePassUser(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var same bool
	err = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		same = err == nil && cred.Uid == uint32(os.Geteuid())
	})
	return err == nil && same
}
