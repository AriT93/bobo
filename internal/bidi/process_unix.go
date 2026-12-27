//go:build !windows

package bidi

import (
	"errors"
	"os/exec"
	"syscall"
)

func startProcess(cmd *exec.Cmd) (func(bool) error, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func(force bool) error {
		if !force {
			return cmd.Wait()
		}
		// Keep the group leader unreaped until the group has been signaled.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			err = nil
		}
		if err != nil {
			cmd.Process.Kill()
		}
		cmd.Wait()
		return err
	}, nil
}
