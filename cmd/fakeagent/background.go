package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// backgroundName is the name the fake starts itself under for an action's
// Background process.
const backgroundName = "fakeagent-background"

// backgroundBeat is how often the background process writes its file, and
// backgroundLimit is how long it lives when nothing stops it, so a test that
// fails to stop it leaves nothing behind for long.
const (
	backgroundBeat  = 20 * time.Millisecond
	backgroundLimit = 2 * time.Minute
)

// startBackground starts a process that outlives the fake agent, as a tool an
// agent leaves running would: it stands in the agent's working directory and
// writes a growing count to the file the environment variable env names. On
// Unix it leaves the agent's process group, so only a sweep by working
// directory can find it once the agent has exited.
func startBackground(env string) error {
	path := os.Getenv(env)
	if path == "" {
		return fmt.Errorf("background: %s names no file", env)
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("background: %w", err)
	}
	cmd := exec.Command(self, path)
	cmd.Args[0] = backgroundName
	detach(cmd)
	_ = os.Remove(path)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("background: %w", err)
	}
	// The agent goes on once the process has written, so a test never
	// mistakes one that was stopped before its first write for one that
	// never started.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(backgroundBeat) {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return fmt.Errorf("background: the process did not write %s", path)
		}
	}
	return cmd.Process.Release()
}

// runBackground writes a growing count to the file it is given until it is
// stopped or backgroundLimit passes.
func runBackground(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "fakeagent: background: want the file to write")
		return 2
	}
	deadline := time.Now().Add(backgroundLimit)
	for beat := 0; time.Now().Before(deadline); beat++ {
		_ = os.WriteFile(args[0], []byte(strconv.Itoa(beat)), 0o600)
		time.Sleep(backgroundBeat)
	}
	return 0
}
