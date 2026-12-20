package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// prepareCard makes the worktree of a card ready with the confirmed recipe
// of its project, once per worktree: it copies the recipe's files there from
// the person's checkout, readable by their owner only and passed over by
// git, and runs the recipe's installs. What the commands print goes to an
// owner-only log and nowhere else. The setup is stored as going on before
// anything runs, so a program that stops in between leaves one the next
// program runs again, and stored with what came of each command once it
// ends. One that fails waits for a retry.
//
// A card whose task was closed meanwhile is not prepared: its setup is not
// recorded, and nothing runs.
func (c *Core) prepareCard(ctx context.Context, card db.Card) error {
	err := c.prepare(ctx, card)
	if errors.Is(err, db.ErrNotOpen) {
		return nil
	}
	return err
}

func (c *Core) prepare(ctx context.Context, card db.Card) error {
	started := c.now()
	fail := func(copied []string, reason string) error {
		return c.db.SetCardSetup(context.WithoutCancel(ctx), db.CardSetup{
			CardID: card.ID, StartedAt: started, EndedAt: c.now(), Reason: reason, Copied: listJSON(copied),
		})
	}
	// What an earlier setup copied may still be in the worktree, so every
	// record of this one keeps it, a refusal included: the clone passes over
	// what the records list, and a copy it forgot could end up in a commit.
	var before []string
	again := false
	if last, err := c.db.CardSetup(ctx, card.ID); err == nil {
		again = true
		_ = json.Unmarshal(last.Copied, &before)
	} else if !errors.Is(err, db.ErrNotFound) {
		return err
	}
	task, err := c.db.Task(ctx, card.TaskID)
	if err != nil {
		return err
	}
	project, err := c.db.Project(ctx, task.ProjectID)
	if err != nil {
		return err
	}
	stored, err := c.storedRecipe(ctx, project)
	if err != nil {
		return fail(before, fmt.Sprintf("The recipe of %s cannot be read: %v", project.Name, err))
	}
	if stored == nil || stored.Status.State != status.RecipeConfirmed {
		return fail(before, status.StartWithoutRecipe+" Confirm the recipe of "+project.Name+", then retry.")
	}
	r := stored.Recipe
	// What an earlier setup copied goes first: a copy is refused where a
	// file is, and a file a changed recipe no longer copies has no place in
	// the worktree.
	copied := union(before, r.Copy)
	if err := c.db.SetCardSetup(ctx, db.CardSetup{CardID: card.ID, StartedAt: started, Copied: listJSON(copied)}); err != nil {
		return err
	}

	e, err := c.Handoffs()
	if err != nil {
		return err
	}
	tree := e.CardDir(card.ID)
	// A setup that runs again follows one a program that stopped left, or
	// one that failed, whose installs may still run in the worktree.
	if again {
		if _, err := c.stopIn(tree); err != nil {
			return stoppedOr(ctx, func() error { return fail(copied, notCleared("setup", err)) })
		}
	}
	if err := e.EnsureWorktree(ctx, card); err != nil {
		return stoppedOr(ctx, func() error { return fail(copied, fmt.Sprintf("The worktree of the card cannot be made: %v", err)) })
	}
	if err := removeCopies(ctx, tree, before); err != nil {
		return stoppedOr(ctx, func() error { return fail(copied, err.Error()) })
	}
	// Git is told to pass over the copied files before they are there, so
	// nothing a role does in the worktree commits one.
	if err := c.exclude(ctx, project, r.Copy); err != nil {
		return stoppedOr(ctx, func() error { return fail(copied, err.Error()) })
	}
	if err := setup.Copy(project.Checkout, tree, r.Copy); err != nil {
		return stoppedOr(ctx, func() error {
			return fail(copied, fmt.Sprintf("The files of the recipe of %s cannot be copied from %s: %v", project.Name, project.Checkout, err))
		})
	}

	logFile := c.home.CardSetupLog(strconv.FormatInt(card.ID, 10))
	log, err := c.openLog(logFile)
	if err != nil {
		return stoppedOr(ctx, func() error { return fail(copied, err.Error()) })
	}
	defer log.Close()
	commands, err := setup.Run(ctx, tree, installsOf(r), setup.Options{Log: log})
	if ctx.Err() != nil {
		// Stopped with the program: the setup stays going on, and the next
		// program that runs the cards runs it again.
		return nil
	}
	if err != nil {
		return fail(copied, err.Error())
	}
	text, err := json.Marshal(commands)
	if err != nil {
		return err
	}
	done := db.CardSetup{CardID: card.ID, StartedAt: started, EndedAt: c.now(), Passed: true, Commands: text, Copied: listJSON(r.Copy)}
	if failed := failedCommands(commands); failed > 0 {
		done.Passed = false
		done.Reason = fmt.Sprintf("%d of the %d installs of the recipe did not pass. The log of the setup holds what they printed.", failed, len(commands))
	}
	return c.db.SetCardSetup(context.WithoutCancel(ctx), done)
}

// stoppedOr records a failure, unless the run was stopped, which leaves the
// setup going on for the next program to run again.
func stoppedOr(ctx context.Context, record func() error) error {
	if ctx.Err() != nil {
		return nil
	}
	return record()
}

// installsOf is the part of a recipe that makes a worktree ready: its files
// and its installs. Its tests and lints are the roles' to run.
func installsOf(r recipe.Recipe) recipe.Recipe {
	out := recipe.Recipe{Version: r.Version, Copy: r.Copy}
	for _, folder := range r.Folders {
		if len(folder.Commands(lang.StepInstall)) > 0 {
			out.Folders = append(out.Folders, recipe.Folder{Path: folder.Path, Install: folder.Install})
		}
	}
	return out
}

func failedCommands(commands []setup.Command) int {
	n := 0
	for _, command := range commands {
		if command.Outcome != setup.Passed {
			n++
		}
	}
	return n
}

// removeCopies removes from a worktree the files a setup copied there,
// through the tree's own root, so a link cannot lead the removal out of it.
// A file git tracks there now is the card's and stays.
func removeCopies(ctx context.Context, tree string, files []string) error {
	if len(files) == 0 {
		return nil
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		return fmt.Errorf("open the worktree of the card: %w", err)
	}
	defer root.Close()
	for _, file := range files {
		if tracked, _ := git.Run(ctx, tree, "ls-files", "--", file); tracked != "" {
			continue
		}
		if err := root.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s, which an earlier setup copied, from the worktree of the card: %w", file, err)
		}
	}
	return nil
}

// exclude tells git to pass over, in every working tree of a project's
// clone, the files a recipe copies and the files earlier setups copied into
// the worktrees of the project's open cards, which stay there after the
// recipe changed.
//
// It holds the lock of the list while it reads and writes it: the cards of
// a project are made ready side by side, and each list written holds what
// every one of them copied.
func (c *Core) exclude(ctx context.Context, project db.Project, files []string) error {
	return c.excludeWith(ctx, project.ID, func() ([]string, error) { return files, nil })
}

// excludeWith is exclude with the files given by a function, which is called
// with the lock of the list held.
func (c *Core) excludeWith(ctx context.Context, projectID int64, given func() ([]string, error)) (err error) {
	if err := os.MkdirAll(c.home.ClonesDir(), 0o700); err != nil {
		return fmt.Errorf("make the folder of the clones: %w", err)
	}
	lock, err := filelock.Wait(ctx, c.home.ExcludeLock(strconv.FormatInt(projectID, 10)))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	files, err := given()
	if err != nil {
		return err
	}
	lists, err := c.db.CopiedIntoCards(ctx, projectID)
	if err != nil {
		return err
	}
	all := slices.Clone(files)
	for _, list := range lists {
		var copied []string
		if err := json.Unmarshal(list, &copied); err == nil {
			all = union(all, copied)
		}
	}
	return c.cloneOf(projectID).SetExcluded(all)
}

// union returns the paths of two lists, each once, in order.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, path := range b {
		if !slices.Contains(out, path) {
			out = append(out, path)
		}
	}
	return out
}

func listJSON(list []string) []byte {
	if list == nil {
		list = []string{}
	}
	text, _ := json.Marshal(list)
	return text
}
