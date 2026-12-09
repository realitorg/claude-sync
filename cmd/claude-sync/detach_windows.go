//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

const (
	detachedProcess        = 0x00000008
	createNewProcessGroup  = 0x00000200
	createBreakawayFromJob = 0x01000000
)

// detach makes cmd outlive the hook that starts it. breakaway also takes it out
// of the job of Claude Code, which may kill its children when it exits; a job
// that forbids it makes the start fail, and the caller retries without.
func detach(cmd *exec.Cmd, breakaway bool) {
	flags := uint32(detachedProcess | createNewProcessGroup)
	if breakaway {
		flags |= createBreakawayFromJob
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
}
