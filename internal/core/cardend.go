package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/procreap"
	"github.com/mika-rafie/alamino/internal/roleturn"
	"github.com/mika-rafie/alamino/internal/status"
)

// A card ends in one of three ways: its pull request is merged (Approve, or
// a merge GitHub reports), its task is dropped, or its pull request is
// closed on GitHub without a merge. Each closes the task first, done for a
// merge and dropped for the other two, and then removes what the card left
// (endCard). A task is closed only while nothing of its card goes on, and a
// card whose task is closed is given no turn and no preparation (db), so
// once the task is closed nothing of the card runs again, and what it left
// can go. When that cleanup is cut short, the sweep of the program that runs
// the cards finishes it (sweep).

// leftGoing is the reason a turn or a preparation that a program left going
// on when it stopped is ended with.
const leftGoing = "alamino stopped while it was going on"

// lockCard takes the lock of the end of a card, which the opening of its
// pull request holds too (lockPullRequest), so one program at a time opens
// the pull request of a card or ends it. With wait it waits for another
// program that holds it; without, held is false when another holds it.
func (c *Core) lockCard(ctx context.Context, cardID int64, wait bool) (unlock func() error, held bool, err error) {
	name := c.home.PullRequestLock(strconv.FormatInt(cardID, 10))
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return nil, false, err
	}
	if wait {
		lock, err := filelock.Wait(ctx, name)
		if err != nil {
			return nil, false, err
		}
		return lock.Unlock, true, nil
	}
	lock, held, err := filelock.TryLock(name)
	if err != nil || !held {
		return nil, false, err
	}
	return lock.Unlock, true, nil
}

// dropStarted drops a started task: it closes the task as dropped and
// removes what its card left. The status said Drop is enabled: no turn of the
// card runs and no pull request of it is open.
//
// A turn or a preparation recorded as going on while no program runs the
// cards was left by a program that stopped: it is ended, and the processes
// that still stand in the worktree are stopped, under the lock of the run
// of the cards, so none starts meanwhile (endLeftGoing).
//
// Once the task is closed, a cleanup that fails is said with the error, and
// the sweep finishes it.
func (c *Core) dropStarted(ctx context.Context, row db.Task, card db.Card) (err error) {
	unlock, held, err := c.lockCard(ctx, card.ID, false)
	if err != nil {
		return err
	}
	if !held {
		return fmt.Errorf("the pull request of task %d is being opened, or its card ended, by another alamino program: try again once that ends", row.ID)
	}
	defer func() { err = errors.Join(err, unlock()) }()
	// The pull request can have been opened between the look and the lock.
	if err := c.allowed(ctx, row.ID, status.Drop); err != nil {
		return err
	}
	release, err := c.endLeftGoing(ctx, card)
	if err != nil {
		return err
	}
	err = c.db.CloseTask(ctx, row.ID, string(status.ClosedDropped), c.now())
	err = errors.Join(err, release())
	switch {
	case errors.Is(err, db.ErrNotOpen), errors.Is(err, db.ErrCardRunning):
		// The other program closed it or started a turn between the look
		// and the closing. The answer is the one a person would have got a
		// moment later.
		if again := c.allowed(ctx, row.ID, status.Drop); again != nil {
			return again
		}
		return fmt.Errorf("task %d was changed by another program: try again", row.ID)
	case err != nil:
		return err
	}
	if err := c.endCard(ctx, row.ProjectID, card); err != nil {
		return fmt.Errorf("task %d is dropped, and what its card left was not all removed: %w. The program that runs the cards removes the rest when it sweeps them, and alamino card sweep does now", row.ID, err)
	}
	return nil
}

// endLeftGoing ends what of a card is recorded as going on when no program
// runs the cards, which a program that stopped left: its turns end as
// stopped and its preparation as failed, once the processes that still
// stand in its worktree are stopped. It holds the lock of the run of the
// cards until release is called, so no program starts running them
// meanwhile. While a program runs the cards it ends nothing: what is going
// on then is that program's, and the closing of the task is refused.
func (c *Core) endLeftGoing(ctx context.Context, card db.Card) (release func() error, err error) {
	none := func() error { return nil }
	going, err := c.goingOn(ctx, card.ID)
	if err != nil || !going {
		return none, err
	}
	if err := os.MkdirAll(c.home.Root(), 0o700); err != nil {
		return none, err
	}
	lock, held, err := filelock.TryLock(c.home.EngineLock())
	if err != nil || !held {
		return none, err
	}
	stopProcesses(c.home.CardDir(strconv.FormatInt(card.ID, 10)))
	if err := c.db.EndGoingOfCard(ctx, card.ID, string(roleturn.Stopped), leftGoing, c.now()); err != nil {
		return none, errors.Join(err, lock.Unlock())
	}
	return lock.Unlock, nil
}

// goingOn says a turn or the preparation of a card is recorded as going on.
func (c *Core) goingOn(ctx context.Context, cardID int64) (bool, error) {
	turns, err := c.db.RoleTurns(ctx, cardID)
	if err != nil {
		return false, err
	}
	setup, err := c.cardSetup(ctx, cardID)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(turns, db.RoleTurn.Going) || setup != nil && setup.Going(), nil
}

// finishEnd is what follows when GitHub says the pull request of a card
// ended: a merge closes its task as done, and a closing without one as
// dropped, and the card is cleaned up. Both can be done again. With wait it
// waits for another program that ends the card or opens its pull request;
// without, it leaves the card to that program.
//
// While a role has the card again, as it can once the person sent it back,
// the task stays open and nothing is removed: the next look at the pull
// request ends it, once the turn ended.
func (c *Core) finishEnd(ctx context.Context, e cardEnd, wait bool) (err error) {
	closing := status.ClosedDropped
	switch {
	case e.pr == nil:
		return nil
	case e.pr.Merged():
		closing = status.ClosedDone
	case !e.pr.Closed():
		return nil
	}
	unlock, held, err := c.lockCard(ctx, e.card.ID, wait)
	if err != nil || !held {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	switch err := c.db.CloseTask(ctx, e.task.ID, string(closing), c.now()); {
	case errors.Is(err, db.ErrCardRunning):
		return nil
	case errors.Is(err, db.ErrNotOpen):
		// Closed already, by an end of the card that was cut short or by
		// the other program: what the card left goes all the same.
	case err != nil:
		return err
	}
	return c.endCard(ctx, e.project.ID, *e.card)
}

// endCard removes what a card that ended leaves behind, whichever way it
// ended: the processes that still stand in its worktree under the home, the
// worktree with the files the recipe copied into it and the lock it was made
// under, those files from the
// exclude file of the app's clone when no other card holds them
// (excludeLeft), and its branch in the clone, whose last commit stays
// readable under the tag archive/<branch>, so the samples of its commits
// keep their commits.
//
// It touches only the worktree and the branch recorded with the card. It can
// be run again, after a crash too: what is gone already is left gone. It is
// refused while a turn or the preparation of the card is recorded as going
// on, and while its task is open: a card ends by the closing of its task.
func (c *Core) endCard(ctx context.Context, projectID int64, card db.Card) error {
	_, err := c.cleanUp(ctx, projectID, card)
	return err
}

// cleanUp is endCard, and says how many processes it stopped.
func (c *Core) cleanUp(ctx context.Context, projectID int64, card db.Card) (stopped int, err error) {
	going, err := c.goingOn(ctx, card.ID)
	if err != nil {
		return 0, err
	}
	if going {
		return 0, fmt.Errorf("a role of card %d is running, so its worktree and its branch are left", card.ID)
	}
	task, err := c.db.Task(ctx, card.TaskID)
	if err != nil {
		return 0, err
	}
	if task.ClosedAs == "" {
		return 0, fmt.Errorf("the task of card %d is open, so its worktree and its branch are left", card.ID)
	}
	repo := c.cloneOf(projectID)
	dir := c.home.CardDir(strconv.FormatInt(card.ID, 10))
	if _, err := os.Lstat(dir); err == nil {
		stopped = stopProcesses(dir)
	}
	if err := repo.RemoveWorktree(ctx, dir); err != nil {
		return stopped, fmt.Errorf("remove the worktree of card %d: %w", card.ID, err)
	}
	// The lock its worktree was made under: no worktree is made again for
	// a card whose task is closed.
	if err := os.Remove(c.home.CardLock(strconv.FormatInt(card.ID, 10))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return stopped, err
	}
	if err := c.excludeLeft(ctx, projectID); err != nil {
		return stopped, err
	}
	if _, _, err := repo.Archive(ctx, card.Branch); err != nil {
		return stopped, err
	}
	return stopped, repo.DeleteBranch(ctx, card.Branch)
}

// stopProcesses stops every process that stands in the worktrees of cards
// named, which a program that stopped, or a process that left the group of
// its turn, can leave, and returns how many it stopped. It reaches no
// process outside those folders, and none on a system where the job of a
// turn already took its whole tree.
func stopProcesses(dirs ...string) int {
	if len(dirs) == 0 {
		return 0
	}
	worktrees := make([]procreap.Worktree, 0, len(dirs))
	for _, dir := range dirs {
		worktrees = append(worktrees, procreap.Worktree{Dir: dir, RepoID: "cards", RunID: filepath.Base(dir)})
	}
	victims, err := procreap.Sweep(procreap.Options{Worktrees: worktrees, Scopes: dirs})
	if err != nil {
		slog.Warn("the processes in the worktrees of cards could not be looked at", "error", err)
		return 0
	}
	for _, v := range victims {
		slog.Info("stopped a process left in the worktree of a card", "pid", v.PID, "worktree", v.Worktree, "command", v.Command, "sigkill", v.Killed)
	}
	return len(victims)
}

// excludeLeft writes the exclude file of the clone of a project again once
// a card of it ended, so the files only the cards that ended copied leave
// it, and those the worktrees of its open cards hold stay. The files the
// recipe copies stay too while a check of the recipe or a measurement goes
// on, since a check or a measurement of the project can hold them in its
// working tree: each holds the lock a look sees before it writes the list.
func (c *Core) excludeLeft(ctx context.Context, projectID int64) error {
	return c.excludeWith(ctx, projectID, func() ([]string, error) {
		checking, err := filelock.Held(c.home.CheckRunning(strconv.FormatInt(projectID, 10)))
		if err != nil {
			return nil, err
		}
		measuring, err := filelock.Held(c.home.ToolsRunning())
		if err != nil {
			return nil, err
		}
		if !checking && !measuring {
			return nil, nil
		}
		return c.storedCopies(ctx, projectID)
	})
}

// DefaultReviewEvery is how often the program that runs the cards in the
// app asks GitHub how the pull requests of the cards in review stand.
const DefaultReviewEvery = 5 * time.Minute

// reviewLimit bounds one look at the pull requests of the cards in review.
// What was not read by then is read at the next.
const reviewLimit = 2 * time.Minute

// reviewPullRequests asks GitHub how the pull request of each open card in
// review stands, one call per pull request, and ends the card whose pull
// request was merged or closed there as ShowPullRequest does. A pull request
// recorded merged is not asked about again, and its card is ended if it was
// not. What went wrong with a card is told to tell. It reads nothing of a
// card that has no pull request, and gives up at reviewLimit.
func (c *Core) reviewPullRequests(ctx context.Context, tell func(cardID int64, err error)) error {
	ctx, cancel := context.WithTimeout(ctx, reviewLimit)
	defer cancel()
	cards, err := c.db.CardsInReview(ctx)
	if err != nil {
		return err
	}
	for _, card := range cards {
		if ctx.Err() != nil {
			return nil
		}
		tell(card.ID, c.reviewCard(ctx, card))
	}
	return nil
}

// reviewCard asks GitHub how the pull request of one card stands, records
// a merge or a closing it reports, and ends the card then, unless another
// program ends it.
func (c *Core) reviewCard(ctx context.Context, card db.Card) error {
	task, err := c.db.Task(ctx, card.TaskID)
	if err != nil {
		return err
	}
	project, err := c.db.Project(ctx, task.ProjectID)
	if err != nil {
		return err
	}
	pr, opened, err := c.db.PullRequestOfCard(ctx, card.ID)
	if err != nil || !opened {
		return err
	}
	e := cardEnd{task: task, project: project, card: &card, pr: &pr}
	if !pr.Merged() {
		host, err := c.hostOf(project)
		if err != nil {
			return err
		}
		read, err := host.PR(ctx, pr.Number)
		if err != nil {
			return fmt.Errorf("ask GitHub how pull request #%d stands: %w", pr.Number, err)
		}
		if err := c.recordEnd(ctx, &e, read); err != nil {
			return err
		}
	}
	return c.finishEnd(ctx, e, false)
}
