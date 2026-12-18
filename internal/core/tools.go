package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/qualitytools"
	"github.com/mika-rafie/alamino/internal/status"
)

// Tools is where the quality tools stand, as the command prints it and the
// window draws it.
type Tools struct {
	// Python is the interpreter the tools run on, or the one found on the
	// machine before a setup, and nil when there is none.
	Python *qualitytools.Python `json:"python"`
	// SetUpAt is when the last setup ended well, and nil when none did.
	SetUpAt *time.Time `json:"setUpAt"`
	// Grammars are the grammars that are there.
	Grammars []string `json:"grammars"`
	// Folder is where the tools and their environment are kept.
	Folder string `json:"folder"`
	// Log is the file that holds what the last setup printed, and empty
	// before the first setup.
	Log    string             `json:"log"`
	Status status.ToolsStatus `json:"status"`
}

// ToolsNotice is what a person is told about a setup of the tools. Both
// programs show it, word for word, where a setup is offered.
var ToolsNotice = []string{
	"Setting up the tools makes a Python environment under alamino's own folder, from the Python on this machine.",
	"It installs two packages into it from PyPI, tree-sitter 0.27.0 and tree-sitter-language-pack 1.29.0, each checked against the hashes alamino carries.",
	"It fetches the grammars the tools parse with from the releases of tree-sitter-language-pack on GitHub, and keeps them in alamino's folder.",
	"It is the only time alamino reaches PyPI or that host, and the tools fetch nothing when they measure.",
}

// Tools says where the quality tools stand.
func (c *Core) Tools(ctx context.Context) (Tools, error) {
	facts, err := c.tools().Inspect(ctx)
	if err != nil {
		return Tools{}, err
	}
	return c.toolsView(facts), nil
}

// SetUpTools makes what the quality tools need and is not there: their
// Python environment, their pinned packages, their grammars and their
// sources. It is the one action that fetches anything for them.
//
// It is refused when the status of the tools disables it, and while a setup
// or a measurement runs, from this program or the other one. ran, when it is
// set, is told each step once it ended.
func (c *Core) SetUpTools(ctx context.Context, ran func(qualitytools.Step)) (tools Tools, err error) {
	current, err := c.Tools(ctx)
	if err != nil {
		return Tools{}, err
	}
	if control, _ := current.Status.Control(status.SetUpTools); !control.Enabled {
		return Tools{}, &Refusal{Subject: "the quality tools", Control: control}
	}
	release, err := c.lockTools(ctx)
	if err != nil {
		return Tools{}, err
	}
	defer func() { err = errors.Join(err, release()) }()

	log, err := c.openLog(c.home.ToolsLog())
	if err != nil {
		return Tools{}, err
	}
	defer log.Close()
	if err := c.tools().Setup(ctx, log, ran); err != nil {
		return Tools{}, fmt.Errorf("the tools were not set up: %w. What it printed is in %s", err, c.home.ToolsLog())
	}
	return c.Tools(ctx)
}

// tools is the environment of the quality tools under the home.
func (c *Core) tools() qualitytools.Environment {
	return qualitytools.From(c.home, c.toolSources)
}

// lockTools takes the locks a setup of the tools and a measurement hold, or
// says that one of them is running. The first lock is taken by setups and
// measurements only, so finding it held means one runs. The second is the
// one a look at the status sees: only looks share it, for a moment each, so
// it is waited for, and a look never turns a setup or a measurement away.
// release gives both back.
func (c *Core) lockTools(ctx context.Context) (release func() error, err error) {
	if err := os.MkdirAll(c.home.ToolsDir(), 0o700); err != nil {
		return nil, err
	}
	lock, held, err := filelock.TryLock(c.home.ToolsLock())
	if err != nil {
		return nil, err
	}
	if !held {
		return nil, errors.New("a setup of the quality tools or a measurement is running already")
	}
	running, err := filelock.Wait(ctx, c.home.ToolsRunning())
	if err != nil {
		return nil, errors.Join(err, lock.Unlock())
	}
	return func() error { return errors.Join(running.Unlock(), lock.Unlock()) }, nil
}

// toolsBusy says a setup of the tools or a measurement runs now, in this
// program or the other one. Asking makes no file and takes no lock, and a
// lock that cannot be looked at counts as free: the setup or measurement
// itself is still refused while one runs.
func (c *Core) toolsBusy() bool {
	held, err := filelock.Held(c.home.ToolsRunning())
	return err == nil && held
}

// openLog opens a log written anew, readable by its owner only: what a
// program prints can quote a file it read.
func (c *Core) openLog(name string) (*os.File, error) {
	if err := os.MkdirAll(c.home.LogsDir(), 0o700); err != nil {
		return nil, err
	}
	log, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the log: %w", err)
	}
	if err := log.Chmod(0o600); err != nil {
		log.Close()
		return nil, fmt.Errorf("open the log: %w", err)
	}
	return log, nil
}

func (c *Core) toolsView(facts qualitytools.Facts) Tools {
	view := Tools{
		SetUpAt: facts.SetUpAt, Grammars: facts.Grammars,
		Folder: c.home.ToolsDir(),
		Status: status.OfTools(status.ToolsFacts{
			PythonFound: facts.Python.Path != "", PythonProblem: facts.PythonProblem,
			Environment: facts.Environment, Tools: facts.Tools,
			MissingGrammars: facts.MissingGrammars, Busy: c.toolsBusy(),
		}),
	}
	if _, err := os.Stat(c.home.ToolsLog()); err == nil {
		view.Log = c.home.ToolsLog()
	}
	if facts.Python.Path != "" {
		py := facts.Python
		view.Python = &py
	}
	return view
}
