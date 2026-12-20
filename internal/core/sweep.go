package core

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
)

// Swept is what a sweep of the cards did.
type Swept struct {
	// Ended is the cards that ended whose worktree, branch or processes
	// the sweep removed.
	Ended []int64 `json:"ended"`
	// Stopped is how many processes it stopped in their worktrees.
	Stopped int `json:"stopped"`
	// Left is the cards that ended whose leftovers stay, with why.
	Left []SweepLeft `json:"left"`
	// Unowned is the folders in the folder of the worktrees of the cards
	// with no card recorded for them, past the ones a system writes. The
	// sweep leaves them, and says them. Files there are not listed.
	Unowned []string `json:"unowned"`
}

// SweepLeft is a card that ended whose leftovers the sweep did not remove.
type SweepLeft struct {
	Card   int64  `json:"card"`
	Task   int64  `json:"task"`
	Reason string `json:"reason"`
}

// DefaultSweepEvery is how often the program that runs the cards in the app
// sweeps them, past the sweep it does when it starts.
const DefaultSweepEvery = 10 * time.Minute

// SweepCards removes what the cards that ended left behind: the processes
// that stand in their worktrees, the worktrees, and their branches in the
// app's clones, whose last commits stay under their archive tags, as endCard
// does when a card ends. It finishes an end that was cut short, by a crash
// or a kill, and can be run again: a card with nothing left is passed over.
//
// It touches only the worktrees and the branches recorded with cards, and
// the processes that stand in those worktrees. What else stands in the
// folder of the worktrees is left, and said in Unowned.
//
// It runs beside the program that runs the cards, since a card that ended
// runs nothing: its task is closed only while nothing of it goes on, and
// then nothing of it starts. The program that runs the cards sweeps when it
// starts and at an interval (CardOptions.SweepEvery).
func (c *Core) SweepCards(ctx context.Context) (Swept, error) {
	// The folders are read before the cards: a card is recorded before its
	// worktree is made, so every folder read has its card in the read that
	// follows, and none is taken for unowned.
	entries, err := os.ReadDir(c.home.CardsDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Swept{}, err
	}
	cards, err := c.db.AllCards(ctx)
	if err != nil {
		return Swept{}, err
	}
	swept := Swept{Ended: []int64{}, Left: []SweepLeft{}, Unowned: []string{}}
	known := map[string]bool{}
	branches := map[int64]map[string]string{}
	for _, card := range cards {
		id := strconv.FormatInt(card.ID, 10)
		known[filepath.Base(c.home.CardDir(id))] = true
		known[filepath.Base(c.home.CardLock(id))] = true
		if !card.Ended {
			continue
		}
		left := func(err error) {
			swept.Left = append(swept.Left, SweepLeft{Card: card.ID, Task: card.TaskID, Reason: err.Error()})
		}
		heads, read := branches[card.ProjectID]
		if !read {
			heads, err = c.cloneOf(card.ProjectID).BranchHeads(ctx)
			if err != nil {
				left(err)
				continue
			}
			branches[card.ProjectID] = heads
		}
		_, hasBranch := heads[card.Branch]
		if !hasBranch && !anyThere(c.home.CardDir(id), c.home.CardLock(id), c.home.PullRequestLock(id), c.home.PullRequestRunning(id)) {
			continue
		}
		stopped, done, err := c.sweepCard(ctx, card.ProjectID, card.Card)
		swept.Stopped += stopped
		switch {
		case err != nil:
			left(err)
		case done:
			swept.Ended = append(swept.Ended, card.ID)
		}
	}
	for _, entry := range entries {
		if entry.IsDir() && !known[entry.Name()] && !systemFolders[entry.Name()] {
			swept.Unowned = append(swept.Unowned, filepath.Join(c.home.CardsDir(), entry.Name()))
		}
	}
	slices.Sort(swept.Unowned)
	return swept, nil
}

// systemFolders are folders a system writes in any folder it looks at,
// which are not the person's and not a card's.
var systemFolders = map[string]bool{
	".Spotlight-V100": true, ".Trashes": true, ".fseventsd": true, ".TemporaryItems": true,
	"$RECYCLE.BIN": true, "System Volume Information": true,
}

// anyThere says one of the paths is there, or might be: one that cannot be
// looked at is taken for there, so the cleanup says why.
func anyThere(names ...string) bool {
	for _, path := range names {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

// sweepCard cleans up a card that ended, under the lock of its end. A card
// another program is ending is left to it, and done is false.
func (c *Core) sweepCard(ctx context.Context, projectID int64, card db.Card) (stopped int, done bool, err error) {
	lock, held, err := c.lockCard(ctx, card.ID, false)
	if err != nil || !held {
		return 0, false, err
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	stopped, err = c.cleanUp(ctx, projectID, card)
	lock.ended = err == nil
	return stopped, err == nil, err
}
