//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detach makes cmd outlive the hook that starts it.
func detach(cmd *exec.Cmd, _ bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
