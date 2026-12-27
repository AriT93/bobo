package engineproc

import "os/exec"

func ownGroup(*exec.Cmd) {}

// killGroup has only the engine to end. Its jobs end the content processes.
func killGroup(cmd *exec.Cmd) { cmd.Process.Kill() }
