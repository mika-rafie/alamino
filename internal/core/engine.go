package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/roleturn"
	"github.com/mika-rafie/alamino/internal/types"
)

// ErrCardsRunElsewhere is returned when the cards are run by another
// alamino program, the app or the command, which only one runs at a time.
var ErrCardsRunElsewhere = errors.New("another alamino program runs the cards: the app, or alamino card run in a terminal")

// DefaultAgent is the agent a role of a pack runs on when its pack leaves
// the choice to the app.
const DefaultAgent = types.AgentClaude

// CardOptions is how the cards are run.
type CardOptions struct {
	// Program is the alamino command-line program, given whole. The helper
	// commands a role runs call it.
	Program string
	// MaxWallTime is how long one turn of a role may run before it is
	// stopped and fails. roleturn.DefaultMaxWallTime when not above zero.
	MaxWallTime time.Duration
	// MaxRunning is the most turns that run at one time, across the cards.
	// A turn beyond it waits, queued with its reason.
	// roleturn.DefaultMaxRunning when not above zero.
	MaxRunning int
	// DefaultAgent is the agent of a role whose pack leaves the choice to
	// the app. DefaultAgent when empty.
	DefaultAgent types.AgentName
	// Wait waits for another program that runs the cards to end, and runs
	// them then, in the place of returning ErrCardsRunElsewhere. The app
	// waits, and the command does not.
	Wait bool
	// UntilIdle returns once no card has a step that can run now: each
	// went down its pack, waits for an answer or a retry, or has nothing
	// to do. Without it the cards run until ctx ends, and a card started
	// meanwhile is taken up.
	UntilIdle bool
	// Problem is told of what went wrong with a card that the records of
	// the card do not hold, once each time it changes, and with the card 0
	// of what went wrong with the read of GitHub or the sweep as a whole.
	// It may be nil.
	Problem func(cardID int64, err error)
	// ReviewEvery is how often GitHub is asked how the pull request of each
	// open card in review stands, from when the run starts, so a card whose
	// pull request was merged or closed there ends (reviewPullRequests).
	// Not asked when not above zero. StartCards makes it DefaultReviewEvery.
	ReviewEvery time.Duration
	// SweepEvery is how often the cards that ended are swept, past the
	// sweep the run does when it starts (SweepCards). Not at an interval
	// when not above zero. StartCards makes it DefaultSweepEvery.
	SweepEvery time.Duration
	// Swept is told of a sweep that removed something, or that left what
	// it was not left before. It may be nil.
	Swept func(Swept)
}

// cardCheck is how often the program that runs the cards reads them again.
// A card started, answered or retried in the other program is taken up
// within about this long.
const cardCheck = 500 * time.Millisecond

// cardRunner is the run of the cards in this program.
type cardRunner struct {
	opts   CardOptions
	runner *roleturn.Runner
	engine *handoff.Engine
	// pathDirs are the folders put first on the PATH of a role: the helper
	// commands, then the commands of the quality tools.
	pathDirs []string

	mu   sync.Mutex
	busy map[int64]bool
	// problems is the last problem told of each card, so each is told once,
	// and reviewed the last told of the look at its pull request.
	problems map[int64]string
	reviewed map[int64]string
	// left is what the last sweep left, so it is told once.
	left string
	wake chan struct{}
}

// RunCards runs the cards of the home: it makes the worktree of each ready
// with the confirmed recipe of its project, then runs the roles of its pack
// one turn after the other, until the card went down the whole pack, waits
// for the person, or failed. It returns when ctx ends, when Close is
// called, or with UntilIdle once no card has anything to run.
//
// One program runs the cards at a time, so no card is run twice: the app
// waits for its turn, and the command is refused with ErrCardsRunElsewhere.
// A turn that a program left going on when it stopped is resumed, and its
// item is done once.
//
// Before the first turn the cards that ended are swept, and then at
// SweepEvery, and GitHub is asked how the pull requests of the cards in
// review stand at ReviewEvery.
func (c *Core) RunCards(ctx context.Context, opts CardOptions) (err error) {
	if !filepath.IsAbs(opts.Program) {
		return fmt.Errorf("the alamino program the helper commands call is given whole, and %q is not", opts.Program)
	}
	if opts.DefaultAgent == "" {
		opts.DefaultAgent = DefaultAgent
	}
	ctx, ended, err := c.startCards(ctx)
	if err != nil {
		return err
	}
	defer ended()
	if err := os.MkdirAll(c.home.Root(), 0o700); err != nil {
		return err
	}
	var lock *filelock.Lock
	if opts.Wait {
		if lock, err = filelock.Wait(ctx, c.home.EngineLock()); err != nil {
			return nilWhenStopped(ctx, err)
		}
	} else {
		var held bool
		if lock, held, err = filelock.TryLock(c.home.EngineLock()); err != nil {
			return err
		}
		if !held {
			return ErrCardsRunElsewhere
		}
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	// The lock a look sees. Only looks hold it now, for a moment each,
	// because this program holds the other one.
	running, err := filelock.Wait(ctx, c.home.EngineRunning())
	if err != nil {
		return nilWhenStopped(ctx, err)
	}
	defer func() { err = errors.Join(err, running.Unlock()) }()
	c.setCardsHere(true)
	defer c.setCardsHere(false)

	r, err := c.newCardRunner(opts)
	if err != nil {
		return err
	}
	// This program alone runs turns now, so a turn recorded as going on was
	// left by a program that stopped. It ends as stopped, and is resumed.
	// A program that was killed could not stop the agent of such a turn, or
	// the installs of such a preparation, which work on in the card's
	// worktree: they are stopped now, and the step that follows stops what
	// is still there before it starts, and waits for a retry when it cannot
	// (cardStep.clear), so nothing runs there twice at once.
	if err := r.stopWhatWasLeft(ctx, c); err != nil {
		return err
	}
	if _, err := c.db.EndGoingRoleTurns(ctx, string(roleturn.Stopped), "alamino stopped while the turn was going on", c.now()); err != nil {
		return err
	}
	r.sweep(ctx, c)
	defer r.keep(ctx, c)()
	return r.loop(ctx, c)
}

// stopWhatWasLeft stops the processes that stand in the worktree of each
// card with a turn or a preparation recorded as going on, which a program
// that stopped left. Only the program that runs the cards calls it, once it
// holds the lock of the run, so nothing of its own runs there yet. A
// worktree whose processes cannot be looked at is told to Problem, and the
// run goes on: the next step of that card tries again before it starts.
func (r *cardRunner) stopWhatWasLeft(ctx context.Context, c *Core) error {
	cards, err := c.db.CardsGoingOn(ctx)
	if err != nil {
		return err
	}
	for _, id := range cards {
		if _, err := c.stopIn(c.home.CardDir(strconv.FormatInt(id, 10))); err != nil {
			r.tell(ctx, id, fmt.Errorf("what a program that stopped left running in its worktree could not be stopped, so its next step waits for a retry if it still cannot be: %w", err))
		}
	}
	return nil
}

// StartCards runs the cards in the background, as RunCards with Wait, until
// Close is called. The app calls it once it is the only app running. A
// problem that ends the run is told to failed, which may be nil.
func (c *Core) StartCards(opts CardOptions, failed func(error)) {
	opts.Wait, opts.UntilIdle = true, false
	if opts.ReviewEvery <= 0 {
		opts.ReviewEvery = DefaultReviewEvery
	}
	if opts.SweepEvery <= 0 {
		opts.SweepEvery = DefaultSweepEvery
	}
	go func() {
		if err := c.RunCards(context.Background(), opts); err != nil && failed != nil {
			failed(err)
		}
	}()
}

func nilWhenStopped(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// startCards notes that this program runs the cards. It returns the context
// they run in, which Close cancels, and the function to call once the run
// has ended. They are run once at a time in a program, and not once the
// core is closing.
func (c *Core) startCards(ctx context.Context) (context.Context, func(), error) {
	c.runs.Lock()
	defer c.runs.Unlock()
	if c.closing {
		return nil, nil, errors.New("alamino is closing, so the cards are not run")
	}
	if c.cards != nil {
		return nil, nil, errors.New("this program runs the cards already")
	}
	ctx, stop := context.WithCancel(ctx)
	running := &runningCheck{stop: stop, ended: make(chan struct{})}
	c.cards = running
	c.running.Add(1)
	return ctx, func() {
		c.runs.Lock()
		c.cards = nil
		c.runs.Unlock()
		stop()
		close(running.ended)
		c.running.Done()
	}, nil
}

func (c *Core) setCardsHere(here bool) {
	c.runs.Lock()
	defer c.runs.Unlock()
	c.cardsHere = here
}

// cardsRunBy says which program runs the cards now. Another program is seen
// from the lock it holds, which ends with it however it ends.
func (c *Core) cardsRunBy() Where {
	c.runs.Lock()
	here := c.cardsHere
	c.runs.Unlock()
	if here {
		return Here
	}
	if held, err := filelock.Held(c.home.EngineRunning()); err == nil && held {
		return Elsewhere
	}
	return Nowhere
}

func (c *Core) newCardRunner(opts CardOptions) (*cardRunner, error) {
	e, err := c.Handoffs()
	if err != nil {
		return nil, err
	}
	// Written again each time, so they call this program and follow the
	// home.
	helpers, err := handoff.WriteShims(c.home, opts.Program)
	if err != nil {
		return nil, err
	}
	tools, err := c.tools().WriteCommands()
	if err != nil {
		return nil, err
	}
	runner, err := roleturn.New(roleturn.Config{Home: c.home, MaxRunning: opts.MaxRunning, Programs: c.agentPrograms})
	if err != nil {
		return nil, err
	}
	return &cardRunner{
		opts: opts, runner: runner, engine: e, pathDirs: []string{helpers, tools},
		busy: map[int64]bool{}, problems: map[int64]string{}, reviewed: map[int64]string{}, wake: make(chan struct{}, 1),
	}, nil
}

// loop takes up each card that has a step to run and runs that step on a
// goroutine of the card's own, so the cards go on side by side while the
// turns of one card run one after the other. It reads the cards again when
// a step ends and at each cardCheck.
func (r *cardRunner) loop(ctx context.Context, c *Core) error {
	var steps sync.WaitGroup
	defer steps.Wait()
	ticker := time.NewTicker(cardCheck)
	defer ticker.Stop()
	for {
		cards, err := c.db.Cards(ctx)
		if err != nil {
			return nilWhenStopped(ctx, err)
		}
		// Whether a step ran is looked at before the read: a step that ends
		// while the cards are read can leave a turn to run, which only the
		// next read sees, so the run ends only when no step ran during the
		// read and none was started by it.
		idle := r.idle()
		started := false
		for _, card := range cards {
			if ctx.Err() != nil {
				break
			}
			if r.isBusy(card.ID) {
				continue
			}
			if c.reading != nil {
				c.reading(card)
			}
			read, step, err := c.nextStep(ctx, r.engine, card)
			if err != nil {
				r.tellUnlessEnded(ctx, c, card, err)
				continue
			}
			// A turn the status says failed waits for Retry.
			if !step.runnable() || runFacts(step, Here).Failure() != nil {
				continue
			}
			r.setBusy(card.ID, true)
			started = true
			steps.Add(1)
			go func() {
				defer steps.Done()
				defer r.setBusy(card.ID, false)
				var err error
				if step.prepare {
					err = c.prepareCard(ctx, card)
				} else {
					err = c.runTurn(ctx, r, read, step)
				}
				r.tellUnlessEnded(ctx, c, card, err)
			}()
		}
		if c.scanned != nil {
			c.scanned(started, r.isBusy)
		}
		if r.opts.UntilIdle && idle && !started {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
		case <-ticker.C:
		}
	}
}

// nextStep reads what runs next on a card, for the program that runs the
// cards.
//
// The preparation is looked at first, from its own record: a card is
// recorded before its branch is made, and the preparation makes the branch
// when it is missing, so a card that is not prepared has nothing more to
// read. A prepared card is read with a reader of its own, so it sees the
// branch as it is now, with what a turn that just ended committed.
func (c *Core) nextStep(ctx context.Context, e *handoff.Engine, card db.Card) (cardRead, cardStep, error) {
	setup, err := c.cardSetup(ctx, card.ID)
	if err != nil {
		return cardRead{}, cardStep{}, err
	}
	read := cardRead{card: card, setup: setup}
	if step := stepOf(read, true); step.prepare {
		return read, step, nil
	}
	if read, err = c.readCard(ctx, e.Reader(), card); err != nil {
		return cardRead{}, cardStep{}, err
	}
	return read, stepOf(read, true), nil
}

func (r *cardRunner) isBusy(cardID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.busy[cardID]
}

func (r *cardRunner) idle() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.busy) == 0
}

// setBusy notes that a step of a card runs or ended, and wakes the loop
// when it ended.
func (r *cardRunner) setBusy(cardID int64, busy bool) {
	r.mu.Lock()
	if busy {
		r.busy[cardID] = true
	} else {
		delete(r.busy, cardID)
	}
	r.mu.Unlock()
	if !busy {
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
}

// tell gives Problem what went wrong with a card, once each time it changes.
// What goes wrong once the run is stopped is the stop: a git command it
// ended fails with words of its own, and nothing of it is told.
func (r *cardRunner) tell(ctx context.Context, cardID int64, err error) {
	r.tellOnce(ctx, r.problems, cardID, err)
}

// tellUnlessEnded is tell for what went wrong with a card the run read
// from the list of the cards, unless its task was closed meanwhile: a card
// ends by a drop, or by a look at GitHub in this program or the other, and
// its branch can be gone before the run reads it. A card that ended is
// passed over quietly, and leaves the list at the next read.
func (r *cardRunner) tellUnlessEnded(ctx context.Context, c *Core, card db.Card, err error) {
	if err != nil {
		if task, taskErr := c.db.Task(ctx, card.TaskID); taskErr == nil && task.ClosedAs != "" {
			err = nil
		}
	}
	r.tell(ctx, card.ID, err)
}

// tellOnce is tell, with the last problem of each card kept in told.
func (r *cardRunner) tellOnce(ctx context.Context, told map[int64]string, cardID int64, err error) {
	if ctx.Err() != nil {
		return
	}
	text := ""
	if err != nil {
		text = err.Error()
	}
	r.mu.Lock()
	changed := told[cardID] != text
	told[cardID] = text
	r.mu.Unlock()
	if changed && err != nil && r.opts.Problem != nil {
		r.opts.Problem(cardID, err)
	}
}

// keep asks GitHub how the pull requests of the cards in review stand at
// once and then at ReviewEvery, and sweeps the cards at SweepEvery, until
// ctx ends or the function it returns is called, which returns once
// neither goes on.
func (r *cardRunner) keep(ctx context.Context, c *Core) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var going sync.WaitGroup
	every := func(interval time.Duration, now bool, do func()) {
		if interval <= 0 {
			return
		}
		going.Add(1)
		go func() {
			defer going.Done()
			if now {
				do()
			}
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					do()
				}
			}
		}()
	}
	every(r.opts.ReviewEvery, true, func() {
		err := c.reviewPullRequests(ctx, func(cardID int64, err error) {
			r.tellOnce(ctx, r.reviewed, cardID, err)
		})
		if err != nil {
			err = fmt.Errorf("the pull requests of the cards in review could not be read: %w", err)
		}
		r.tellOnce(ctx, r.reviewed, 0, err)
	})
	every(r.opts.SweepEvery, false, func() { r.sweep(ctx, c) })
	return func() {
		cancel()
		going.Wait()
	}
}

// sweep sweeps the cards that ended, and tells Swept of what it removed,
// and of what it left when that changed.
func (r *cardRunner) sweep(ctx context.Context, c *Core) {
	swept, err := c.SweepCards(ctx)
	r.tellOnce(ctx, r.problems, 0, err)
	if err != nil {
		return
	}
	left := fmt.Sprint(swept.Left, swept.Unowned)
	r.mu.Lock()
	changed := r.left != left
	r.left = left
	r.mu.Unlock()
	if (len(swept.Ended) > 0 || swept.Stopped > 0 || changed) && r.opts.Swept != nil {
		r.opts.Swept(swept)
	}
}
