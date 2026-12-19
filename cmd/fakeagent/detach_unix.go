//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// detach puts the process in a session of its own, out of the agent's
// process group, as a tool that daemonises itself does.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
