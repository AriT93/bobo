//go:build !unix

package ui

import "os/exec"

// setProcessGroup is a no-op where process groups are not available;
// cancellation kills only the shell.
func setProcessGroup(*exec.Cmd) {}

// newProcessGroup is a no-op where process groups are not available.
func newProcessGroup(*exec.Cmd) {}
