//go:build !windows

package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"git.turetzky.org/bobo/bobo/internal/procenv"
)

func checkProfileInUse(dir string) (*ProfileInUseError, error) {
	path := filepath.Join(dir, "SingletonLock")
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return nil, err
	}
	target, err := os.Readlink(path)
	if err != nil {
		return nil, nil
	}
	i := strings.LastIndexByte(target, '-')
	if i < 1 || i == len(target)-1 {
		return nil, nil
	}
	host, pidText := target[:i], target[i+1:]
	local, err := os.Hostname()
	if err != nil || host != local {
		return nil, nil
	}
	pid, err := strconv.Atoi(pidText)
	if err != nil || pid <= 0 {
		return nil, nil
	}
	err = syscall.Kill(pid, 0)
	if err != nil && err != syscall.EPERM {
		return nil, nil
	}
	command := ""
	cmd := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid))
	cmd.Env = procenv.WithoutNotionToken(cmd.Environ())
	if out, e := cmd.Output(); e == nil {
		command = filepath.Base(strings.TrimSpace(string(out)))
	}
	return &ProfileInUseError{Dir: dir, PID: pid, Command: command}, nil
}
