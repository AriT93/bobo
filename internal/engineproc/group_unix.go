//go:build unix

package engineproc

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// ownGroup keeps the keys ^C and ^Z of the terminal away from the engine. The
// content processes are in the same group.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup ends content processes that outlived a killed engine. On macOS
// nothing else would stop one that ignores its closed pipe.
func killGroup(cmd *exec.Cmd) { unix.Kill(-cmd.Process.Pid, unix.SIGKILL) }
