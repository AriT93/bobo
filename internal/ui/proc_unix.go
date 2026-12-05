//go:build unix

package ui

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts cmd in its own process group and makes
// cancellation kill the whole group, so children of sh stop too.
// cmd must come from exec.CommandContext.
func setProcessGroup(cmd *exec.Cmd) {
	newProcessGroup(cmd)
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// newProcessGroup puts cmd in its own process group, so terminal
// signals sent to bobo do not reach it.
func newProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
