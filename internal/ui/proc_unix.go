//go:build unix

package ui

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts cmd in its own process group and makes
// cancellation kill the whole group, so children of sh stop too.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
