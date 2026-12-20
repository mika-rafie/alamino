package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// RecipeCheck is the last check of the recipe of a project: what came of its
// commands in a fresh working tree. It is kept until the recipe changes.
type RecipeCheck struct {
	// Commit is the commit of the default branch the working tree held.
	Commit    string     `json:"commit"`
	CheckedAt *time.Time `json:"checkedAt"`
	// Passed says every command passed.
	Passed   bool            `json:"passed"`
	Commands []setup.Command `json:"commands"`
	// Log is the file that holds what the commands printed. The next check
	// of the project writes it anew.
	Log string `json:"log"`
}

// CheckProgress is told how a check goes while it runs. Either of its parts
// can be nil.
type CheckProgress struct {
	// Started is told the commit the working tree holds and the file the
	// commands print to, once the tree is ready and before the first
	// command.
	Started func(commit, log string)
	// Running is told each command just before it starts, with the outcome
	// setup.Running. A command that is not run is not told.
	Running func(setup.Command)
	// Ran is told each command once it has run, or once it is known that it
	// will not.
	Ran func(setup.Command)
}

// stoppedCheck is the error of a check that was stopped. It says so in words,
// and it is the stop for errors.Is.
type stoppedCheck struct {
	project string
	stop    error
}

func (s *stoppedCheck) Error() string {
	return fmt.Sprintf("the check of the recipe of %s was stopped, and nothing of it is kept", s.project)
}

func (s *stoppedCheck) Unwrap() error { return s.stop }

// runningCheck is a check of a recipe that this program runs.
type runningCheck struct {
	// stop cancels the context the check runs in.
	stop context.CancelFunc
	// ended is closed once the check has ended and its working tree is gone.
	ended chan struct{}
}

// checkVersion is the shape of a stored check. A stored check of another
// shape is not shown.
const checkVersion = 1

// storedCheck is a check as the database keeps it. Nothing a command printed
// is in it.
type storedCheck struct {
	Version  int             `json:"version"`
	Commit   string          `json:"commit"`
	Passed   bool            `json:"passed"`
	Commands []setup.Command `json:"commands"`
}

// CheckRecipe tries the confirmed recipe of a project in a fresh working tree
// of the default branch, as the app's clone last fetched it: it copies the
// recipe's files there from the person's checkout, runs its commands, keeps
// what came of each, and removes the tree with everything in it.
//
// It is refused for a recipe that is not confirmed as it is, and while
// another check of the project runs, from this program or the other one.
// StopCheck stops it, and so does closing the core.
func (c *Core) CheckRecipe(ctx context.Context, project string, progress CheckProgress) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	current, err := c.recipeOf(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	if err := recipeAllows(current, status.CheckRecipe); err != nil {
		return ProjectRecipe{}, err
	}
	if err := c.check(ctx, row, current, progress); err != nil {
		return ProjectRecipe{}, err
	}
	// The check has ended, so the recipe is read with none running.
	return c.recipeOf(ctx, row)
}

// check runs a check of a recipe the status allows to be checked, and keeps
// what came of it.
func (c *Core) check(ctx context.Context, row db.Project, current ProjectRecipe, progress CheckProgress) (err error) {
	confirmed, err := json.Marshal(current.Recipe)
	if err != nil {
		return fmt.Errorf("check the recipe: %w", err)
	}

	id := strconv.FormatInt(row.ID, 10)
	if err := os.MkdirAll(c.home.ChecksDir(), 0o700); err != nil {
		return err
	}
	lock, held, err := filelock.TryLock(c.home.CheckLock(id))
	if err != nil {
		return err
	}
	if !held {
		// A check started between the look of the status and the lock, so
		// the refusal is the one the status gives now.
		current.Status = recipeStatus(current.Recipe, current.ConfirmedAt != nil, status.CheckingElsewhere)
		return recipeAllows(current, status.CheckRecipe)
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()

	ctx, ended, err := c.startCheck(ctx, row.ID)
	if err != nil {
		return err
	}
	// The check is told ended last of all, once its tree is gone, so a core
	// that is closing waits for the tree to go.
	defer ended()
	// A check that was stopped fails for that reason, whatever step it was
	// in, and a tree it could not remove is said too.
	var left error
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = &stoppedCheck{project: row.Name, stop: ctx.Err()}
		}
		err = errors.Join(err, left)
	}()
	// The lock a look at the status sees. Only looks hold it now, for a
	// moment each, because this check holds the other one.
	running, err := filelock.Wait(ctx, c.home.CheckRunning(id))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, running.Unlock()) }()

	repo := c.cloneOf(row.ID)
	tree := c.home.CheckDir(id)
	// A check that was cut short, by a crash or a machine turned off, can
	// have left its tree. The lock says no check is using it now.
	if err := repo.RemoveWorktree(ctx, tree); err != nil {
		return err
	}
	commit, err := repo.Head(ctx, row.DefaultBranch)
	if err != nil {
		return fmt.Errorf("the repository of %s has not been fetched yet: refresh the project: %w", row.Name, err)
	}
	if err := repo.AddWorktree(ctx, tree, commit); err != nil {
		return err
	}
	// The tree goes, with the copied files in it, however the check ends.
	defer func() {
		if removeErr := repo.RemoveWorktree(context.WithoutCancel(ctx), tree); removeErr != nil {
			left = fmt.Errorf("the working tree of the check is left at %s: %w", tree, removeErr)
		}
	}()

	// Git is told to pass over the copied files before they are there, so
	// that nothing done in the tree sees them as new files to commit.
	if err := c.exclude(ctx, row, current.Recipe.Copy); err != nil {
		return err
	}
	if err := setup.Copy(row.Checkout, tree, current.Recipe.Copy); err != nil {
		return fmt.Errorf("the files of the recipe of %s cannot be copied from %s: %w", row.Name, row.Checkout, err)
	}

	logFile := c.home.CheckLog(id)
	if err := os.MkdirAll(c.home.LogsDir(), 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(logFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open the log of the check: %w", err)
	}
	defer log.Close()
	// A log left readable by others narrows to its owner: what a command
	// prints can quote a copied file.
	if err := log.Chmod(0o600); err != nil {
		return fmt.Errorf("open the log of the check: %w", err)
	}

	if progress.Started != nil {
		progress.Started(commit, logFile)
	}
	commands, err := setup.Run(ctx, tree, current.Recipe, setup.Options{Log: log, Running: progress.Running, Ran: progress.Ran})
	if err != nil {
		return err
	}

	result := storedCheck{Version: checkVersion, Commit: commit, Passed: true, Commands: commands}
	for _, command := range commands {
		if command.Outcome != setup.Passed {
			result.Passed = false
		}
	}
	text, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("keep the check: %w", err)
	}
	kept, err := c.db.SetProjectCheck(ctx, row.ID, confirmed, text, c.now())
	if err != nil {
		return err
	}
	if !kept {
		return fmt.Errorf("the recipe of %s changed while it was being checked, so the check is not kept", row.Name)
	}
	return nil
}

// StopCheck stops the check of the recipe of a project that this program
// runs, and returns once the check has ended and its working tree is gone.
// A stopped check keeps nothing. It is refused when this program runs no
// check of the project, as the status says: a check is stopped by the
// program that runs it.
func (c *Core) StopCheck(ctx context.Context, project string) (ProjectRecipe, error) {
	row, err := c.find(ctx, project)
	if err != nil {
		return ProjectRecipe{}, err
	}
	current, err := c.recipeOf(ctx, row)
	if err != nil {
		return ProjectRecipe{}, err
	}
	if err := recipeAllows(current, status.StopCheck); err != nil {
		return ProjectRecipe{}, err
	}
	c.runs.Lock()
	running := c.checks[row.ID]
	c.runs.Unlock()
	// A check that ended since the status was read has nothing left to stop.
	if running != nil {
		running.stop()
		select {
		case <-running.ended:
		case <-ctx.Done():
			return ProjectRecipe{}, ctx.Err()
		}
	}
	return c.recipeOf(ctx, row)
}

// startCheck notes that this program checks the recipe of a project. It
// returns the context the check runs in, which StopCheck and Close cancel,
// and the function to call once the check has ended. No check starts once
// the core is closing.
func (c *Core) startCheck(ctx context.Context, projectID int64) (context.Context, func(), error) {
	c.runs.Lock()
	defer c.runs.Unlock()
	if c.closing {
		return nil, nil, errors.New("alamino is closing, so the check does not start")
	}
	ctx, stop := context.WithCancel(ctx)
	running := &runningCheck{stop: stop, ended: make(chan struct{})}
	c.checks[projectID] = running
	c.running.Add(1)
	return ctx, func() {
		c.runs.Lock()
		delete(c.checks, projectID)
		c.runs.Unlock()
		stop()
		close(running.ended)
		c.running.Done()
	}, nil
}

// stopRuns stops every check, setup of the tools, measurement, opening of a
// pull request and run of the cards this program runs, and returns once each
// has ended and its working tree is gone. None starts after it.
func (c *Core) stopRuns() {
	c.runs.Lock()
	c.closing = true
	for _, running := range c.checks {
		running.stop()
	}
	for _, running := range c.openings {
		running.stop()
	}
	if c.tooling != nil {
		c.tooling.stop()
	}
	if c.cards != nil {
		c.cards.stop()
	}
	c.runs.Unlock()
	c.running.Wait()
}

// checkingOf says whether a check of the recipe of a project runs now, and
// in which program. Another program's check is seen from the lock it holds,
// which ends with that program however it ends, so nothing is stored that
// could outlive it. A lock that cannot be looked at counts as free: the
// check itself is still refused while one runs.
func (c *Core) checkingOf(projectID int64) status.Checking {
	c.runs.Lock()
	_, here := c.checks[projectID]
	c.runs.Unlock()
	if here {
		return status.CheckingHere
	}
	if held, err := filelock.Held(c.home.CheckRunning(strconv.FormatInt(projectID, 10))); err == nil && held {
		return status.CheckingElsewhere
	}
	return status.NotChecking
}

// runningNow is the checks, setups of the tools and measurements some
// program runs now, by the file each holds a lock on.
func (c *Core) runningNow() map[string]bool {
	running := map[string]bool{}
	// A setup of the tools or a measurement holds the same lock, which a
	// look can be made at.
	if held, err := filelock.Held(c.home.ToolsRunning()); err == nil && held {
		running[c.home.ToolsRunning()] = true
	}
	// So does the run of the cards.
	if held, err := filelock.Held(c.home.EngineRunning()); err == nil && held {
		running[c.home.EngineRunning()] = true
	}
	entries, err := os.ReadDir(c.home.ChecksDir())
	if err != nil {
		return running
	}
	for _, entry := range entries {
		name := entry.Name()
		file := filepath.Join(c.home.ChecksDir(), name)
		// Only the file looks are made at: a look at the lock a check
		// starts with could turn that check away.
		if file != c.home.CheckRunning(strings.TrimSuffix(name, filepath.Ext(name))) {
			continue
		}
		if held, err := filelock.Held(file); err == nil && held {
			running[name] = true
		}
	}
	return running
}

// checkOf reads a stored check. A check of another shape counts as none.
func (c *Core) checkOf(projectID int64, text []byte, at time.Time) *RecipeCheck {
	if at.IsZero() {
		return nil
	}
	var read storedCheck
	if err := json.Unmarshal(text, &read); err != nil || read.Version != checkVersion {
		return nil
	}
	if read.Commands == nil {
		read.Commands = []setup.Command{}
	}
	return &RecipeCheck{
		Commit: read.Commit, CheckedAt: moment(at), Passed: read.Passed, Commands: read.Commands,
		Log: c.home.CheckLog(strconv.FormatInt(projectID, 10)),
	}
}
