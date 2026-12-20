package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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
func (c *Core) lockCard(ctx context.Context, cardID int64, wait bool) (lock *cardLock, held bool, err error) {
	id := strconv.FormatInt(cardID, 10)
	name := c.home.PullRequestLock(id)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return nil, false, err
	}
	var file *filelock.Lock
	if wait {
		if file, err = filelock.Wait(ctx, name); err != nil {
			return nil, false, err
		}
	} else if file, held, err = filelock.TryLock(name); err != nil || !held {
		return nil, false, err
	}
	return &cardLock{name: name, running: c.home.PullRequestRunning(id), file: file}, true, nil
}

// cardLock is the held lock of the end of a card.
type cardLock struct {
	name string
	// running is the file of the lock a look sees while the pull request of
	// the card is opened, brought up to date or approved
	// (paths.PullRequestRunning), which goes with the card too.
	running string
	file    *filelock.Lock
	// ended says the card was cleaned up under the lock, so its files go
	// when it is let go, and the folder of the locks does not grow by a
	// file for each card that ended.
	ended bool
}

// Unlock lets the lock go, and removes its files once the card ended.
//
// Nothing is left to do under the lock then, so another program that takes
// it meanwhile only finds the card ended. Where the system lets an open
// file be removed (Unix), the file goes while the lock is held, so no one
// can take it between the two. Where it does not (Windows, which refuses it
// for the holder too), it goes once the lock is let go, and a removal that
// fails because another program opened it meanwhile is left to the next end
// of the card or the sweep: that program holds it then, and no file of an
// ended card is in its way.
func (l *cardLock) Unlock() error {
	if !l.ended {
		return l.file.Unlock()
	}
	// No program holds the lock a look sees while this one is held, since
	// what holds it holds this one first: a look that holds a share of it
	// for a moment keeps the file on Windows, and the sweep takes it then.
	_ = os.Remove(l.running)
	removed := os.Remove(l.name)
	if err := l.file.Unlock(); err != nil {
		return err
	}
	if removed != nil && !errors.Is(removed, fs.ErrNotExist) {
		_ = os.Remove(l.name)
	}
	return nil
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
	lock, held, err := c.lockCard(ctx, card.ID, false)
	if err != nil {
		return err
	}
	if !held {
		return fmt.Errorf("the pull request of task %d is being opened, brought up to date or approved, or its card sent back, updated from its base or ended, by another alamino program: try again once that ends", row.ID)
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	// The pull request can have been opened between the look and the lock.
	if err := c.allowed(ctx, row.ID, status.Drop); err != nil {
		return err
	}
	release, err := c.endLeftGoing(ctx, card)
	if err != nil {
		return err
	}
	err = c.db.CloseTask(ctx, row.ID, string(status.ClosedDropped), c.now())
	// What follows is decided by the closing alone: a lock that fails to be
	// let go once the task is closed does not leave the card, and is said
	// with the answer.
	released := release()
	defer func() { err = errors.Join(err, released) }()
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
	lock.ended = true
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
	if _, err := c.stopIn(c.home.CardDir(strconv.FormatInt(card.ID, 10))); err != nil {
		return none, errors.Join(err, lock.Unlock())
	}
	if err := c.db.EndGoingOfCard(ctx, card.ID, string(roleturn.Stopped), leftGoing, c.now()); err != nil {
		return none, errors.Join(err, lock.Unlock())
	}
	if c.releasing == nil {
		return lock.Unlock, nil
	}
	return func() error { return errors.Join(lock.Unlock(), c.releasing()) }, nil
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

// endWaits is why the end of a card whose pull request GitHub says ended
// waits: a turn or the preparation of the card goes on in the program that
// runs the cards.
type endWaits struct{ reason string }

func (e *endWaits) Error() string { return e.reason }

// finishEnd is what follows when GitHub says the pull request of a card
// ended: a merge closes its task as done, and a closing without one as
// dropped, and the card is cleaned up. Both can be done again. With wait it
// waits for another program that ends the card or opens its pull request;
// without, it leaves the card to that program.
//
// A turn or a preparation that a program which stopped left going on is
// ended first, as a drop ends it (endLeftGoing). While one goes on in the
// program that runs the cards, the task stays open, nothing is removed, and
// the error is an *endWaits that says why: the next look at the pull
// request ends the card, once the turn ended.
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
	lock, held, err := c.lockCard(ctx, e.card.ID, wait)
	if err != nil || !held {
		return err
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	release, err := c.endLeftGoing(ctx, *e.card)
	if err != nil {
		return err
	}
	closed := c.db.CloseTask(ctx, e.task.ID, string(closing), c.now())
	// What follows is decided by the closing alone, and a lock that fails
	// to be let go is said with the answer (dropStarted).
	released := release()
	defer func() { err = errors.Join(err, released) }()
	switch err := closed; {
	case errors.Is(err, db.ErrCardRunning):
		how := "closed"
		if closing == status.ClosedDone {
			how = "merged"
		}
		return &endWaits{fmt.Sprintf("Pull request #%d was %s on GitHub, and task %d stays open while a turn of its card runs in the program that runs the cards: the card ends at the next look at the pull request once the turn ended.", e.pr.Number, how, e.task.ID)}
	case errors.Is(err, db.ErrNotOpen):
		// Closed already, by an end of the card that was cut short or by
		// the other program: what the card left goes all the same.
	case err != nil:
		return err
	}
	if err := c.endCard(ctx, e.project.ID, *e.card); err != nil {
		return err
	}
	lock.ended = true
	return nil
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
	// The rest goes all the same when the processes cannot be looked at,
	// and the error says it once the rest is done.
	var looked error
	if _, err := os.Lstat(dir); err == nil {
		stopped, looked = c.stopIn(dir)
	}
	defer func() { err = errors.Join(err, looked) }()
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

// stopProcesses stops every process that stands in the worktree of a card,
// which a program that stopped, or a process that left the group of its
// turn, can leave, and returns how many it stopped. It reaches no process
// outside that folder, and none on a system where the job of a turn already
// took its whole tree.
func stopProcesses(dir string) (int, error) {
	victims, err := procreap.Sweep(procreap.Options{
		Worktrees: []procreap.Worktree{{Dir: dir, RepoID: "cards", RunID: filepath.Base(dir)}},
		Scopes:    []string{dir},
	})
	if err != nil {
		return 0, fmt.Errorf("the processes in the worktree %s could not be looked at: %w", dir, err)
	}
	return len(victims), nil
}

// stopIn is stopProcesses, or what a test put in its place.
func (c *Core) stopIn(dir string) (int, error) {
	if c.stopping != nil {
		return c.stopping(dir)
	}
	return stopProcesses(dir)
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
	err = c.finishEnd(ctx, e, false)
	// A card that waits for a turn of it is no problem of the run: it ends
	// at a later read once the turn ended, and the pull request says why it
	// waits when it is shown.
	if waits := (*endWaits)(nil); errors.As(err, &waits) {
		return nil
	}
	return err
}
