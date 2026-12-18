package qualitytools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/shellenv"
)

// Run is one run of a tool in a working tree.
type Run struct {
	// Tool is Crapper, Dryer or Mutator.
	Tool string
	// Dir is where it runs: the top of the working tree.
	Dir string
	// Args are given to the tool first, and then the files of FilesFrom.
	Args []string
	// FilesFrom, when it is set, is a file of paths, one per line, that the
	// tool is given after Args. It is kept outside the working tree.
	FilesFrom string
	// Log is where what the tool, and what it runs, prints goes.
	Log io.Writer
	// Timeout bounds the run.
	Timeout time.Duration
}

// unreachableManifest is the grammar list a tool is given while it
// measures, so that a grammar that is not there is an error and never a
// download.
const unreachableManifest = "http://127.0.0.1:9/alamino-measures-offline"

// Offline is what every run of a tool has in its environment besides the
// person's: the grammars under the home and no address to fetch more from,
// and the variables that keep the tools of each ecosystem from fetching
// what the tests need.
func (e Environment) Offline() []string {
	return append(e.grammarEnv(unreachableManifest), lang.Offline()...)
}

// Run runs a tool to its end, and returns its exit code. The error is the
// context's when the run was stopped, says so when it ran past its time,
// and says why when it could not start.
func (e Environment) Run(ctx context.Context, r Run) (int, error) {
	if r.Log == nil {
		r.Log = io.Discard
	}
	limited, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()

	args := []string{"-I", filepath.Join(e.home.ToolsSource(), "run.py"), r.Tool}
	if r.FilesFrom != "" {
		args = append(args, "--files-from", r.FilesFrom)
	}
	args = append(args, r.Args...)
	cmd := exec.CommandContext(limited, e.python(), args...)
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), e.Offline()...)
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = r.Log, r.Log
	shellenv.ConfigureShellCommand(cmd)

	_, _ = fmt.Fprintf(r.Log, "\n== %s %s\n", r.Tool, strings.Join(r.Args, " "))
	err := shellenv.RunShellCommand(cmd)
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return -1, ctx.Err()
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		return -1, fmt.Errorf("it ran longer than %s and was stopped", r.Timeout)
	case err == nil:
		return 0, nil
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode(), nil
	}
	return -1, fmt.Errorf("it could not be run: %w", err)
}
