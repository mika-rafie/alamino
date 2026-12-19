// Package setup makes a working tree of a project ready by its recipe: it
// copies the files the recipe names from the person's checkout into the tree,
// and runs the recipe's commands there with a shell.
//
// It is the one place a shell string runs. Its caller runs it only for a
// recipe a person confirmed as it is, and only in a working tree the program
// made under its own home.
package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"time"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/shellenv"
)

// Outcome is what came of one command of a recipe.
type Outcome string

const (
	// Passed is a command that exited with 0.
	Passed Outcome = "passed"
	// Failed is a command that exited with another code, or that could not
	// be run.
	Failed Outcome = "failed"
	// TimedOut is a command that ran longer than it may, and was stopped.
	TimedOut Outcome = "timed out"
	// Stopped is a command that was running when the run was stopped: a check
	// of a recipe or a measurement.
	Stopped Outcome = "stopped"
	// Skipped is a command that was not run: an install of its folder failed,
	// or the run was stopped before it.
	Skipped Outcome = "skipped"
	// Running is a command that has started and not ended. A command is told
	// so while a check runs, and is never kept so.
	Running Outcome = "running"
)

// Command is one command of a recipe as it ran. What it printed is in the
// log only.
type Command struct {
	// Folder is the folder of the recipe the command is of.
	Folder  string    `json:"folder"`
	Step    lang.Step `json:"step"`
	Command string    `json:"command"`
	Outcome Outcome   `json:"outcome"`
	// ExitCode is the code the shell exited with, for a command that ran to
	// its end, and 0 otherwise.
	ExitCode int `json:"exitCode"`
	// Millis is how long the command ran.
	Millis int64 `json:"millis"`
	// Note says, in the program's own words, why a command was not run or
	// did not run to its end.
	Note string `json:"note"`
}

// DefaultTimeout is how long one command may run: an install of a large
// project on a slow network, or its whole test suite.
const DefaultTimeout = 30 * time.Minute

// Options is how the commands of a recipe are run.
type Options struct {
	// Timeout is how long one command may run, and DefaultTimeout when zero.
	Timeout time.Duration
	// Log receives what the commands print, each after a line that names
	// it. It is where their output goes, and nowhere else.
	Log io.Writer
	// Running, when it is set, is told each command just before it starts,
	// with the outcome Running. A command that is not run is not told.
	Running func(Command)
	// Ran, when it is set, is told each command once it has run, or once it
	// is known that it will not, in the order they are returned.
	Ran func(Command)
}

// Copy copies the files a recipe names from the person's checkout into a
// working tree.
//
// Each is read through a link to the file it points to, and written as a new
// file readable by its owner only. A path the tree holds already is refused,
// because it is a file git tracks and not one to copy, and so is a path that
// leads out of the tree.
func Copy(checkout, tree string, files []string) error {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return fmt.Errorf("open the working tree: %w", err)
	}
	defer root.Close()
	for _, file := range files {
		if err := copyFile(checkout, root, file); err != nil {
			return fmt.Errorf("copy %s: %w", file, err)
		}
	}
	return nil
}

func copyFile(checkout string, root *os.Root, file string) error {
	source := filepath.Join(checkout, filepath.FromSlash(file))
	info, err := os.Stat(source)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("the checkout has no such file")
	}
	if err != nil {
		return err
	}
	// A folder, a device or a pipe is not a file to copy, and a pipe would
	// hold the copy open until something writes to it.
	if !info.Mode().IsRegular() {
		return errors.New("it is not a file in the checkout")
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if opened, err := in.Stat(); err != nil || !os.SameFile(info, opened) {
		return errors.New("it changed while it was being copied")
	}

	mode := os.FileMode(0o600)
	if info.Mode()&0o100 != 0 {
		mode = 0o700
	}
	if dir := path.Dir(file); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o700); err != nil {
			return fmt.Errorf("make its folder in the working tree: %w", err)
		}
	}
	out, err := root.OpenFile(filepath.FromSlash(file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return errors.New("the working tree has it already, so git tracks it and it is not a file to copy")
	}
	if err != nil {
		return fmt.Errorf("write it in the working tree: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("write it in the working tree: %w", err)
	}
	return out.Close()
}

// Run runs the commands of a recipe in a working tree: the installs of every
// folder first, then the tests and the lints of each folder whose installs
// passed. A command that fails does not stop the others, so one run tells
// all that is wrong.
//
// It returns every command of the recipe with what came of it, and the error
// of the context when the run was stopped.
func Run(ctx context.Context, tree string, r recipe.Recipe, opts Options) ([]Command, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.Log == nil {
		opts.Log = io.Discard
	}

	// place is a folder of the recipe in the working tree.
	type place struct {
		dir string
		// missing says why the folder cannot be used, and is empty when it
		// can.
		missing string
		// installFailed says an install of the folder did not pass, so that
		// nothing more of it is run.
		installFailed bool
	}
	places := make([]place, len(r.Folders))
	for i, folder := range r.Folders {
		places[i].dir, places[i].missing = folderIn(tree, folder.Path)
	}

	next := func(i int, step lang.Step, command string) Command {
		at := &places[i]
		done := Command{Folder: r.Folders[i].Path, Step: step, Command: command, Outcome: Skipped}
		switch {
		case ctx.Err() != nil:
			done.Note = "the run was stopped before it"
		case at.missing != "":
			done.Outcome, done.Note = Failed, at.missing
		case at.installFailed:
			done.Note = "an install of this folder did not pass"
		default:
			if opts.Running != nil {
				starting := done
				starting.Outcome = Running
				opts.Running(starting)
			}
			done = run(ctx, at.dir, done, opts)
			if step == lang.StepInstall && done.Outcome != Passed {
				at.installFailed = true
			}
		}
		return done
	}

	ran := []Command{}
	keep := func(done Command) {
		ran = append(ran, done)
		if opts.Ran != nil {
			opts.Ran(done)
		}
	}
	for i, folder := range r.Folders {
		for _, command := range folder.Install {
			keep(next(i, lang.StepInstall, command))
		}
	}
	for i, folder := range r.Folders {
		for _, step := range []lang.Step{lang.StepTest, lang.StepLint} {
			for _, command := range folder.Commands(step) {
				keep(next(i, step, command))
			}
		}
	}
	return ran, ctx.Err()
}

// folderIn returns the folder of a working tree a recipe's folder is, or why
// it cannot be used: it is missing at this commit, it is not a folder, or a
// link takes it out of the tree.
func folderIn(tree, folder string) (dir, broken string) {
	dir = filepath.Join(tree, filepath.FromSlash(folder))
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Sprintf("the working tree has no folder %s", folder)
	}
	if !paths.Contains(tree, resolved) {
		return "", fmt.Sprintf("the folder %s leads out of the working tree", folder)
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return "", fmt.Sprintf("%s is not a folder of the working tree", folder)
	}
	return resolved, ""
}

// run runs one command with a shell in a folder, and says what came of it.
func run(ctx context.Context, dir string, done Command, opts Options) Command {
	limited, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	cmd := shell(limited, done.Command)
	cmd.Dir = dir
	// A command reads nothing: no person is there to answer it.
	cmd.Stdin = nil
	cmd.Stdout = opts.Log
	cmd.Stderr = opts.Log
	shellenv.ConfigureShellCommand(cmd)

	_, _ = fmt.Fprintf(opts.Log, "\n== %s: %s: %s\n", done.Folder, done.Step, done.Command)
	start := time.Now()
	err := shellenv.RunShellCommand(cmd)
	done.Millis = time.Since(start).Milliseconds()

	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		done.Outcome, done.Note = Stopped, "it was running when the run was stopped"
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		done.Outcome = TimedOut
		done.Note = fmt.Sprintf("it ran longer than %s and was stopped", opts.Timeout)
	case err == nil:
		done.Outcome = Passed
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		done.Outcome, done.ExitCode = Failed, exit.ExitCode()
	default:
		done.Outcome = Failed
		done.Note = fmt.Sprintf("it could not be run: %v", err)
	}
	_, _ = fmt.Fprintf(opts.Log, "== %s\n", done.Outcome)
	return done
}
