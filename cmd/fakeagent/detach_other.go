//go:build !unix

package main

import "os/exec"

// detach does nothing off Unix: the process stays in the job object the
// agent was started in, which is how Windows contains a whole tree.
func detach(*exec.Cmd) {}
