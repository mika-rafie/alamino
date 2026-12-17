package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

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
	// Ran is told each command once it has run, or once it is known that it
	// will not.
	Ran func(setup.Command)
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
func (c *Core) CheckRecipe(ctx context.Context, project string, progress CheckProgress) (checked ProjectRecipe, err error) {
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
	confirmed, err := json.Marshal(current.Recipe)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("check the recipe: %w", err)
	}

	id := strconv.FormatInt(row.ID, 10)
	if err := os.MkdirAll(c.home.ChecksDir(), 0o700); err != nil {
		return ProjectRecipe{}, err
	}
	lock, held, err := filelock.TryLock(c.home.CheckLock(id))
	if err != nil {
		return ProjectRecipe{}, err
	}
	if !held {
		return ProjectRecipe{}, fmt.Errorf("a check of the recipe of %s is running already", row.Name)
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()

	repo := c.cloneOf(row.ID)
	tree := c.home.CheckDir(id)
	// A check that was cut short, by a crash or a machine turned off, can
	// have left its tree. The lock says no check is using it now.
	if err := repo.RemoveWorktree(ctx, tree); err != nil {
		return ProjectRecipe{}, err
	}
	commit, err := repo.Head(ctx, row.DefaultBranch)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("the repository of %s has not been fetched yet: refresh the project: %w", row.Name, err)
	}
	if err := repo.AddWorktree(ctx, tree, commit); err != nil {
		return ProjectRecipe{}, err
	}
	// The tree goes, with the copied files in it, however the check ends.
	defer func() {
		if removeErr := repo.RemoveWorktree(context.WithoutCancel(ctx), tree); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("the working tree of the check is left at %s: %w", tree, removeErr))
		}
	}()

	// Git is told to pass over the copied files before they are there, so
	// that nothing done in the tree sees them as new files to commit.
	if err := repo.SetExcluded(current.Recipe.Copy); err != nil {
		return ProjectRecipe{}, err
	}
	if err := setup.Copy(row.Checkout, tree, current.Recipe.Copy); err != nil {
		return ProjectRecipe{}, fmt.Errorf("the files of the recipe of %s cannot be copied from %s: %w", row.Name, row.Checkout, err)
	}

	logFile := c.home.CheckLog(id)
	if err := os.MkdirAll(c.home.LogsDir(), 0o700); err != nil {
		return ProjectRecipe{}, err
	}
	log, err := os.OpenFile(logFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("open the log of the check: %w", err)
	}
	defer log.Close()
	// A log left readable by others narrows to its owner: what a command
	// prints can quote a copied file.
	if err := log.Chmod(0o600); err != nil {
		return ProjectRecipe{}, fmt.Errorf("open the log of the check: %w", err)
	}

	if progress.Started != nil {
		progress.Started(commit, logFile)
	}
	commands, err := setup.Run(ctx, tree, current.Recipe, setup.Options{Log: log, Ran: progress.Ran})
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("the check of the recipe of %s was stopped, and nothing of it is kept: %w", row.Name, err)
	}

	result := storedCheck{Version: checkVersion, Commit: commit, Passed: true, Commands: commands}
	for _, command := range commands {
		if command.Outcome != setup.Passed {
			result.Passed = false
		}
	}
	text, err := json.Marshal(result)
	if err != nil {
		return ProjectRecipe{}, fmt.Errorf("keep the check: %w", err)
	}
	kept, err := c.db.SetProjectCheck(ctx, row.ID, confirmed, text, c.now())
	if err != nil {
		return ProjectRecipe{}, err
	}
	if !kept {
		return ProjectRecipe{}, fmt.Errorf("the recipe of %s changed while it was being checked, so the check is not kept", row.Name)
	}
	return c.recipeOf(ctx, row)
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
