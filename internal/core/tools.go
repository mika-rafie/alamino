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

// SetupProgress is told how a setup of the tools goes while it runs. Any of
// its parts can be nil.
type SetupProgress struct {
	// Started is told the file the setup prints to, once no other setup or
	// measurement runs and before the first step.
	Started func(log string)
	// Running is told each step that has something to do, just before it
	// starts, and Ran each step once it ended.
	Running func(qualitytools.Step)
	Ran     func(qualitytools.Step)
}

// stopped is the error of a setup or a measurement that was stopped. It says
// so in words, and it is the stop for errors.Is.
type stopped struct {
	what string
	stop error
}

func (s *stopped) Error() string { return s.what }

func (s *stopped) Unwrap() error { return s.stop }

// runningTools is a setup of the tools or a measurement that this program
// runs.
type runningTools struct {
	use status.ToolsUse
	// projectID and project are the project measured, and zero for a setup.
	projectID int64
	project   string
	// stop cancels the context it runs in.
	stop context.CancelFunc
	// ended is closed once it has ended and its working tree is gone.
	ended chan struct{}
}

// errToolsTaken is the error of lockTools when another setup or measurement
// holds the tools. The caller refuses with the reason the status gives then.
var errToolsTaken = errors.New("a setup of the quality tools or a measurement is running already")

// Tools says where the quality tools stand.
func (c *Core) Tools(ctx context.Context) (Tools, error) {
	facts, err := c.tools().Inspect(ctx)
	if err != nil {
		return Tools{}, err
	}
	use, _ := c.toolsUse()
	return c.toolsView(facts, use), nil
}

// SetUpTools makes what the quality tools need and is not there: their
// Python environment, their pinned packages, their grammars and their
// sources. It is the one action that fetches anything for them.
//
// It is refused when the status of the tools disables it, and while a setup
// or a measurement runs, from this program or the other one. progress is
// told how it goes. StopSetup stops it, and so does closing the core; what
// it finished is kept, and the next setup does the rest.
func (c *Core) SetUpTools(ctx context.Context, progress SetupProgress) (Tools, error) {
	facts, err := c.tools().Inspect(ctx)
	if err != nil {
		return Tools{}, err
	}
	use, _ := c.toolsUse()
	if err := toolsAllow(c.toolsView(facts, use), status.SetUpTools); err != nil {
		return Tools{}, err
	}
	if err := c.setUp(ctx, facts, progress); err != nil {
		return Tools{}, err
	}
	// The setup has ended, so the tools are read with none running.
	return c.Tools(ctx)
}

// setUp runs a setup the status allows.
func (c *Core) setUp(ctx context.Context, facts qualitytools.Facts, progress SetupProgress) (err error) {
	ctx, release, err := c.lockTools(ctx, &runningTools{use: status.SettingUpHere})
	if errors.Is(err, errToolsTaken) {
		// One started between the look of the status and the lock, so the
		// refusal is the one the status gives now.
		use, _ := c.usedNow()
		return toolsAllow(c.toolsView(facts, use), status.SetUpTools)
	}
	if err != nil {
		return err
	}
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = &stopped{what: "the setup of the tools was stopped: what it finished is kept, and the next setup does the rest", stop: ctx.Err()}
		}
		err = errors.Join(err, release())
	}()

	log, err := c.openLog(c.home.ToolsLog())
	if err != nil {
		return err
	}
	defer log.Close()
	if progress.Started != nil {
		progress.Started(c.home.ToolsLog())
	}
	if err := c.tools().Setup(ctx, log, qualitytools.Progress{Running: progress.Running, Ran: progress.Ran}); err != nil {
		return fmt.Errorf("the tools were not set up: %w. What it printed is in %s", err, c.home.ToolsLog())
	}
	return nil
}

// StopSetup stops the setup of the tools that this program runs, and
// returns once it has ended. What it finished is kept. It is refused when
// this program runs no setup, as the status says: a setup is stopped by the
// program that runs it.
func (c *Core) StopSetup(ctx context.Context) (Tools, error) {
	current, err := c.Tools(ctx)
	if err != nil {
		return Tools{}, err
	}
	if err := toolsAllow(current, status.StopSetup); err != nil {
		return Tools{}, err
	}
	if err := c.stopTools(ctx, func(r *runningTools) bool { return r.use == status.SettingUpHere }); err != nil {
		return Tools{}, err
	}
	return c.Tools(ctx)
}

// toolsAllow refuses an action on the tools whose control is disabled.
func toolsAllow(tools Tools, action status.Action) error {
	if control, _ := tools.Status.Control(action); !control.Enabled {
		return &Refusal{Subject: "the quality tools", Control: control}
	}
	return nil
}

// tools is the environment of the quality tools under the home.
func (c *Core) tools() qualitytools.Environment {
	return qualitytools.From(c.home, c.toolSources)
}

// lockTools takes the locks a setup of the tools and a measurement hold, and
// notes that this program runs one, or returns errToolsTaken when one runs.
// The first lock is taken by setups and measurements only, so finding it
// held means one runs. The second is the one a look at the status sees:
// only looks share it, for a moment each, so it is waited for, and a look
// never turns a setup or a measurement away.
//
// It returns the context to run in, which stopTools and Close cancel, and
// release, which gives both locks back and tells that the run ended: call
// it last, once everything the run made is gone.
func (c *Core) lockTools(ctx context.Context, run *runningTools) (_ context.Context, release func() error, err error) {
	if err := os.MkdirAll(c.home.ToolsDir(), 0o700); err != nil {
		return nil, nil, err
	}
	lock, held, err := filelock.TryLock(c.home.ToolsLock())
	if err != nil {
		return nil, nil, err
	}
	if !held {
		return nil, nil, errToolsTaken
	}
	// This program notes the run before it takes the lock a look sees, so
	// it never sees its own run as another program's.
	c.runs.Lock()
	if c.closing {
		c.runs.Unlock()
		return nil, nil, errors.Join(errors.New("alamino is closing, so nothing starts"), lock.Unlock())
	}
	ctx, run.stop = context.WithCancel(ctx)
	run.ended = make(chan struct{})
	c.tooling = run
	c.running.Add(1)
	c.runs.Unlock()
	ended := func() {
		c.runs.Lock()
		c.tooling = nil
		c.runs.Unlock()
		run.stop()
		close(run.ended)
		c.running.Done()
	}

	running, err := filelock.Wait(ctx, c.home.ToolsRunning())
	if err != nil {
		err = errors.Join(err, lock.Unlock())
		ended()
		return nil, nil, err
	}
	return ctx, func() error {
		err := errors.Join(running.Unlock(), lock.Unlock())
		ended()
		return err
	}, nil
}

// stopTools stops the setup or measurement this program runs, when which
// says it is the one to stop, and returns once it has ended. One that ended
// since the status was read has nothing left to stop.
func (c *Core) stopTools(ctx context.Context, which func(*runningTools) bool) error {
	c.runs.Lock()
	run := c.tooling
	c.runs.Unlock()
	if run == nil || !which(run) {
		return nil
	}
	run.stop()
	select {
	case <-run.ended:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// toolsUse says whether a setup of the tools or a measurement runs now, in
// which program, and the project this program measures. Another program's
// run is seen from the lock it holds, which ends with that program however
// it ends, so nothing is stored that could outlive it. Asking makes no file,
// and a lock that cannot be looked at counts as free: the setup or the
// measurement itself is still refused while one runs.
func (c *Core) toolsUse() (status.ToolsUse, string) {
	c.runs.Lock()
	run := c.tooling
	c.runs.Unlock()
	if run != nil {
		return run.use, run.project
	}
	if held, err := filelock.Held(c.home.ToolsRunning()); err == nil && held {
		return status.ToolsUsedElsewhere, ""
	}
	return status.ToolsIdle, ""
}

// usedNow is what uses the tools when their lock was found taken: this
// program's run, or another program's, which may not hold the lock a look
// sees yet.
func (c *Core) usedNow() (status.ToolsUse, string) {
	if use, project := c.toolsUse(); use != status.ToolsIdle {
		return use, project
	}
	return status.ToolsUsedElsewhere, ""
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

func (c *Core) toolsView(facts qualitytools.Facts, use status.ToolsUse) Tools {
	view := Tools{
		SetUpAt: facts.SetUpAt, Grammars: facts.Grammars,
		Folder: c.home.ToolsDir(),
		Status: status.OfTools(status.ToolsFacts{
			PythonFound: facts.Python.Path != "", PythonProblem: facts.PythonProblem,
			Environment: facts.Environment, Tools: facts.Tools,
			MissingGrammars: facts.MissingGrammars, Use: use,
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
