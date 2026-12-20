package roleturn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/types"
)

// DefaultMaxRunning is how many role runs go on at one time when the runner
// is given no other number.
const DefaultMaxRunning = 2

// DefaultMaxWallTime is how long a role run may last when its request gives
// no other time.
const DefaultMaxWallTime = time.Hour

// Config is what a runner is made with.
type Config struct {
	// Home is the app's home. The live logs are written under it, and a
	// role runs only in a card's worktree under it.
	Home *paths.Paths
	// MaxRunning is the most role runs that go on at one time.
	// DefaultMaxRunning when it is not above zero.
	MaxRunning int
	// Programs gives the program an agent is started as, in the place of
	// Program(name) found on the PATH. Tests give the fake agent here.
	Programs map[types.AgentName]string
}

// Runner runs role turns, never more at one time than its cap. A program
// makes one runner and runs every role through it, so the cap holds across
// the program.
type Runner struct {
	home     *paths.Paths
	programs map[types.AgentName]string

	mu      sync.Mutex
	max     int
	turns   map[string]*turnState
	running int
	queue   []*turnState
}

// State is where a turn stands while Run has not returned.
type State string

const (
	// Queued is a turn that waits for a slot, because the most role runs at
	// one time are going on.
	Queued State = "queued"
	// Running is a turn whose agent was started.
	Running State = "running"
)

// Turn is what the runner tells of a turn while Run has not returned. It is
// held in memory only: once Run returns, its Outcome is all there is.
type Turn struct {
	ID       string
	Worktree string
	Agent    types.AgentName
	State    State
	// Reason says why a queued turn waits, in sentences.
	Reason string
	// Since is when the turn entered its state.
	Since time.Time
	// Deadline is when a running turn passes its maximum wall time.
	Deadline time.Time
	// LastActivity is when the agent last printed anything, the sign that
	// tells an agent at work from one that hangs. Zero before the first.
	LastActivity time.Time
}

type turnState struct {
	turn    Turn
	ready   chan struct{}
	onState func(Turn)
}

// New makes a runner.
func New(cfg Config) (*Runner, error) {
	if cfg.Home == nil {
		return nil, errors.New("roleturn: no home is given")
	}
	max := cfg.MaxRunning
	if max <= 0 {
		max = DefaultMaxRunning
	}
	return &Runner{
		home:     cfg.Home,
		programs: cfg.Programs,
		max:      max,
		turns:    map[string]*turnState{},
	}, nil
}

// SetMaxRunning changes the most role runs at one time. A turn that waits
// starts at once when the new number leaves a slot for it, and a run that
// goes on is never stopped by a lower number.
func (r *Runner) SetMaxRunning(n int) {
	if n <= 0 {
		n = DefaultMaxRunning
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.max = n
	r.startQueuedLocked()
}

// MaxRunning is the most role runs at one time.
func (r *Runner) MaxRunning() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.max
}

// Turns lists the turns that are queued or running, the running ones first
// and the queued ones in the order they will start.
func (r *Runner) Turns() []Turn {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Turn, 0, len(r.turns))
	for _, t := range r.turns {
		if t.turn.State == Running {
			out = append(out, t.turn)
		}
	}
	slices.SortFunc(out, func(a, b Turn) int { return a.Since.Compare(b.Since) })
	for _, t := range r.queue {
		out = append(out, t.turn)
	}
	return out
}

// claim records a turn as queued, or refuses it when a turn of the same ID,
// or in the same worktree, has not ended: two runs in one worktree would
// work over each other, and the sweep at the end of one would stop the
// other.
func (r *Runner) claim(req Request) (*turnState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.turns[req.ID]; ok {
		return nil, fmt.Errorf("roleturn: the turn %s is already going on", req.ID)
	}
	for _, t := range r.turns {
		if paths.Canonical(t.turn.Worktree) == paths.Canonical(req.Worktree) {
			return nil, fmt.Errorf("roleturn: the turn %s already runs in %s", t.turn.ID, req.Worktree)
		}
	}
	t := &turnState{
		turn:    Turn{ID: req.ID, Worktree: req.Worktree, Agent: req.Agent.Name, State: Queued, Since: time.Now()},
		ready:   make(chan struct{}),
		onState: req.OnState,
	}
	r.turns[req.ID] = t
	return t, nil
}

// acquire waits for a slot. It reports the turn queued, with its reason,
// when no slot is free, and gives up when ctx ends first.
func (r *Runner) acquire(ctx context.Context, t *turnState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	if r.running < r.max && len(r.queue) == 0 {
		r.startLocked(t)
		r.mu.Unlock()
		return nil
	}
	r.queue = append(r.queue, t)
	t.turn.Reason = queueReason(r.max, len(r.queue)-1)
	queued := t.turn
	r.mu.Unlock()
	notify(t, queued)

	select {
	case <-t.ready:
		return nil
	case <-ctx.Done():
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-t.ready:
		// The slot came as ctx ended: the turn holds it and gives it back.
		return nil
	default:
	}
	r.queue = slices.DeleteFunc(r.queue, func(q *turnState) bool { return q == t })
	r.requeueReasonsLocked()
	return ctx.Err()
}

func queueReason(max, ahead int) string {
	reason := fmt.Sprintf("%d turns of roles run at one time, and %d are running", max, max)
	if max == 1 {
		reason = "1 turn of a role runs at one time, and one is running"
	}
	switch ahead {
	case 0:
		return reason + "."
	case 1:
		return reason + ". 1 other waits before this one."
	default:
		return fmt.Sprintf("%s. %d others wait before this one.", reason, ahead)
	}
}

// startLocked gives t a slot. The caller notifies the turn once r.mu is let
// go.
func (r *Runner) startLocked(t *turnState) {
	r.running++
	t.turn.State = Running
	t.turn.Reason = ""
	t.turn.Since = time.Now()
}

// startQueuedLocked gives the free slots to the turns that wait, in order.
func (r *Runner) startQueuedLocked() {
	for r.running < r.max && len(r.queue) > 0 {
		next := r.queue[0]
		r.queue = r.queue[1:]
		r.startLocked(next)
		close(next.ready)
	}
	r.requeueReasonsLocked()
}

func (r *Runner) requeueReasonsLocked() {
	for i, q := range r.queue {
		q.turn.Reason = queueReason(r.max, i)
	}
}

// release gives back the slot of a turn that held one, and forgets the turn.
func (r *Runner) release(t *turnState, held bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.turns, t.turn.ID)
	if held {
		r.running--
		r.startQueuedLocked()
	}
}

// update changes what a turn tells and gives it to its OnState.
func (r *Runner) update(t *turnState, change func(*Turn)) {
	r.mu.Lock()
	change(&t.turn)
	turn := t.turn
	r.mu.Unlock()
	notify(t, turn)
}

func notify(t *turnState, turn Turn) {
	if t.onState != nil {
		t.onState(turn)
	}
}
