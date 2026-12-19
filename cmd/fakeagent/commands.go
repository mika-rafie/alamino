package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// commandLimit is how long one command of an action may run.
const commandLimit = 2 * time.Minute

// commandRun is one command an action ran, as it is appended to the file
// FAKEAGENT_RUNS names.
type commandRun struct {
	Command []string `json:"command"`
	// Exit is the code the command ended with, and -1 for one that could
	// not be run.
	Exit   int    `json:"exit"`
	Output string `json:"output"`
	CWD    string `json:"cwd"`
}

// runCommandsInDir runs each command of an action in wd, found on PATH as
// an agent's shell finds it. A command that fails is recorded and the next
// one still runs. The error is for a command the scenario names wrongly:
// one that is empty, or that is not on PATH at all.
func runCommandsInDir(wd string, commands [][]string) error {
	for _, argv := range commands {
		if len(argv) == 0 || argv[0] == "" {
			return errors.New("fakeagent: run: a command names no program")
		}
		program, err := onPath(argv[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "fakeagent: run: %v\n", err)
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), commandLimit)
		cmd, err := commandFor(ctx, program, argv[1:])
		if err != nil {
			cancel()
			fmt.Fprintf(os.Stderr, "fakeagent: run: %v\n", err)
			return err
		}
		cmd.Dir = wd
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		run := commandRun{Command: argv, Output: "", CWD: wd}
		err = cmd.Run()
		cancel()
		var exit *exec.ExitError
		switch {
		case err == nil:
		case errors.As(err, &exit):
			run.Exit = exit.ExitCode()
		default:
			run.Exit = -1
			fmt.Fprintf(&out, "fakeagent: %v\n", err)
		}
		run.Output = out.String()
		recordRun(run)
	}
	return nil
}

// onPath finds a program by its exact name in the folders of PATH, in their
// order. A helper command of a role is a shell script with a .sh name,
// which the search of Windows for programs would pass over.
func onPath(name string) (string, error) {
	if filepath.Base(name) != name {
		return "", fmt.Errorf("%q is not the name of a program on PATH", name)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		file := filepath.Join(dir, name)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			return file, nil
		}
	}
	return "", fmt.Errorf("%s is not on PATH", name)
}

// commandFor starts a program as an agent's shell would: a script that
// names its interpreter with #!/bin/sh is run by a POSIX shell, which on
// Windows is the one of Git for Windows, and anything else is run as it is.
func commandFor(ctx context.Context, program string, args []string) (*exec.Cmd, error) {
	head := make([]byte, 2)
	if f, err := os.Open(program); err == nil {
		_, _ = f.Read(head)
		f.Close()
	}
	if string(head) != "#!" {
		return exec.CommandContext(ctx, program, args...), nil
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		return nil, fmt.Errorf("no POSIX shell to run %s with: %w", filepath.Base(program), err)
	}
	return exec.CommandContext(ctx, sh, append([]string{program}, args...)...), nil
}

func recordRun(run commandRun) {
	path := os.Getenv("FAKEAGENT_RUNS")
	if path == "" {
		return
	}
	data, err := json.Marshal(run)
	if err != nil {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(data, '\n'))
}
