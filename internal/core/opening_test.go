package core

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// openingHere starts the opening of the pull request of a task in the core
// of en, and returns once a command of the recipe runs on the final commit,
// with what the opening ends with. The recipe of en waits in its install.
func openingHere(t *testing.T, en *ending, taskID int64) <-chan error {
	t.Helper()
	running := make(chan struct{})
	started := sync.OnceFunc(func() { close(running) })
	ended := make(chan error, 1)
	go func() {
		_, err := en.c.OpenPullRequest(ctx, taskID, OpenProgress{Measure: MeasureOptions{Running: func(setup.Command) { started() }}})
		ended <- err
	}()
	select {
	case <-running:
	case err := <-ended:
		t.Fatalf("the opening ended with %v before a command ran", err)
	case <-time.After(30 * time.Second):
		t.Fatal("no command of the opening started")
	}
	return ended
}

// measuredNothing fails when the working tree a measurement makes in the
// app's clone of the shop is left.
func measuredNothing(t *testing.T, en *ending) {
	t.Helper()
	if _, err := os.Stat(en.c.home.MeasureDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the measurement is still there: %v", err)
	}
	if listed := gittest.Run(t, en.c.home.CloneDir("1"), "worktree", "list", "--porcelain"); strings.Contains(listed, en.c.home.MeasureDir("1")) {
		t.Errorf("the clone still knows of the working tree of the measurement:\n%s", listed)
	}
}

// The window opens a pull request and can stop it, as Ctrl-C stops the
// command: the status says this program opens it, only Stop opening is
// enabled, and a stopped opening pushes nothing and leaves no working tree.
func TestAnOpeningIsStoppedByTheProgramThatRunsIt(t *testing.T) {
	en := newEnding(t, waitedRecipe())
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	ended := openingHere(t, en, task.ID)

	shown := en.pullRequest(task.ID).Status
	open, _ := shown.Control(status.OpenPullRequest)
	stop, _ := shown.Control(status.StopOpening)
	if !shown.Opening || !stop.Enabled || open.Enabled || !strings.Contains(open.Reason, "being opened") {
		t.Fatalf("the status of a pull request this program opens is %+v, want it opening with Stop opening alone enabled", shown)
	}
	var refusal *Refusal
	if _, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{}); !errors.As(err, &refusal) || refusal.Control != open {
		t.Errorf("a second opening answered %v, want it refused for the reason shown", err)
	}

	stopped, err := en.c.StopOpening(ctx, task.ID)
	if err != nil {
		t.Fatalf("StopOpening: %v", err)
	}
	// StopOpening returns once the opening has ended and its tree is gone.
	measuredNothing(t, en)
	if again, _ := stopped.Status.Control(status.OpenPullRequest); stopped.Status.Opening || stopped.Number != 0 || !again.Enabled {
		t.Errorf("the pull request after the stop is %+v, want none and Open enabled again", stopped)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "was stopped") {
		t.Errorf("the stopped opening ended with %v, want the stop", err)
	}
	if en.onGitHub(card.Branch) {
		t.Error("a stopped opening pushed the branch")
	}
	if _, err := en.c.StopOpening(ctx, task.ID); !errors.As(err, &refusal) || refusal.Control.Action != status.StopOpening {
		t.Errorf("stopping an opening that ended answered %v, want it refused", err)
	}
}

// Quitting the app closes its core while it may open a pull request. The
// opening is stopped and the working tree of its measurement removed before
// the database closes, and nothing is pushed.
func TestClosingTheCoreStopsTheOpeningAndLeavesNothing(t *testing.T) {
	en := newEnding(t, waitedRecipe())
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	ended := openingHere(t, en, task.ID)

	if err := en.c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the opening ended with %v, want the stop", err)
	}
	measuredNothing(t, en)
	if en.onGitHub(card.Branch) {
		t.Error("an opening stopped by the close pushed the branch")
	}
	if _, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{}); err == nil {
		t.Error("a closed core opened a pull request")
	}
}

// pushedContext is a context that calls closed the first time it is looked
// at after the push of an opening began: the opening runs in a context of
// its own from then on, so that is the read of its answer.
type pushedContext struct {
	context.Context
	pushed atomic.Bool
	once   sync.Once
	closed func()
}

func (p *pushedContext) Done() <-chan struct{} {
	if p.pushed.Load() {
		p.once.Do(p.closed)
	}
	return p.Context.Done()
}

// An opening that worked is answered with its pull request even when the
// app quits as it ends: the core is closed only once that answer was read.
func TestAnOpeningThatWorkedIsAnsweredWhenTheAppQuitsAsItEnds(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)

	closing := make(chan error, 1)
	asked := &pushedContext{Context: context.Background()}
	asked.closed = func() {
		go func() { closing <- en.c.Close() }()
		// A close that does not wait for the answer closes the database
		// under its read, which a close that waits cannot.
		select {
		case err := <-closing:
			closing <- err
		case <-time.After(2 * time.Second):
		}
	}
	opened, err := en.c.OpenPullRequest(asked, task.ID, OpenProgress{Pushing: func(string) { asked.pushed.Store(true) }})
	if err != nil || opened.Number == 0 {
		t.Errorf("the opening that worked was answered %+v, %v, want its pull request", opened, err)
	}
	if err := <-closing; err != nil {
		t.Errorf("Close: %v", err)
	}
}

// The opening tells the page how it goes: each measurement as it starts,
// then the push.
func TestAnOpeningTellsItsMeasurementAndItsPush(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	head := en.fullyRun(card, nil)

	var told []string
	opened, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{
		Measure: MeasureOptions{Started: func(commit, _ string) { told = append(told, "measure "+commit) }},
		Pushing: func(branch string) { told = append(told, "push "+branch) },
	})
	if err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}
	if want := []string{"measure " + head, "push " + card.Branch}; strings.Join(told, "\n") != strings.Join(want, "\n") {
		t.Errorf("the opening told %q, want %q", told, want)
	}
	if opened.Number == 0 || opened.Status.Opening {
		t.Errorf("the opened pull request is %+v, want a number and no opening", opened)
	}
}

// Bringing an open pull request up to date is an opening too: the status
// says this program does it, with one reason on every other control, only
// the program that does it stops it, and a stop pushes nothing and leaves
// the pull request showing what it showed.
func TestBringingAPullRequestUpToDateIsStoppedAsAnOpeningIs(t *testing.T) {
	en, task, head := approvable(t, checkable(printsEnv()))
	if _, err := en.c.SendBack(ctx, task.ID, "Keep the old endpoint."); err != nil {
		t.Fatal(err)
	}
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	en.downFrom(card, p.Entry().Name, nil)
	set, err := en.c.SetRecipe(ctx, "shop", waitedRecipe())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := en.c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	ended := openingHere(t, en, task.ID)

	shown := en.pullRequest(task.ID).Status
	const why = "The pull request of this card is being brought up to date."
	for _, control := range shown.Controls {
		if control.Action == status.StopOpening {
			if !control.Enabled {
				t.Errorf("Stop opening is disabled while this program brings the pull request up to date: %q", control.Reason)
			}
			continue
		}
		if control.Enabled || control.Reason != why {
			t.Errorf("%s is %+v while this program brings the pull request up to date, want %q", control.Action, control, why)
		}
	}
	if !shown.Opening {
		t.Error("the status does not say this program brings the pull request up to date")
	}

	stopped, err := en.c.StopOpening(ctx, task.ID)
	if err != nil {
		t.Fatalf("StopOpening: %v", err)
	}
	measuredNothing(t, en)
	if err := <-ended; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "was stopped") {
		t.Errorf("the stopped update ended with %v, want the stop", err)
	}
	if again, _ := stopped.Status.Control(status.OpenPullRequest); stopped.Status.Opening || stopped.Shown != head || !again.Enabled {
		t.Errorf("the pull request after the stop is %+v, want it showing %s with Update enabled again", stopped, head)
	}
	if pushed := strings.TrimSpace(en.origin.Git("rev-parse", "refs/heads/"+card.Branch)); pushed != head {
		t.Errorf("a stopped update pushed %s over %s", pushed, head)
	}
}

// A drop while this program opens the pull request of the card would end
// the card under the opening. The status holds Drop with the reason while
// the opening runs, and the core refuses it for that reason, so the two
// agree; once the opening is stopped, the task is dropped.
func TestATaskIsNotDroppedWhileThisProgramOpensThePullRequestOfItsCard(t *testing.T) {
	en := newEnding(t, waitedRecipe())
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	ended := openingHere(t, en, task.ID)

	const reason = "The pull request of this card is being opened"
	got, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if control, _ := got.Status.Control(status.Drop); control.Enabled || !strings.HasPrefix(control.Reason, reason) {
		t.Errorf("Drop while the pull request is opened is %+v, want it disabled because %q", control, reason)
	}
	_, err = en.c.DropTask(ctx, task.ID)
	refusedFor(t, err, status.Drop, reason)

	if _, err := en.c.StopOpening(ctx, task.ID); err != nil {
		t.Fatalf("StopOpening: %v", err)
	}
	<-ended
	if _, err := en.c.DropTask(ctx, task.ID); err != nil {
		t.Fatalf("DropTask once the opening was stopped: %v", err)
	}
	if _, err := os.Stat(en.c.home.CardDir(itoa(card.ID))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the worktree of the dropped card is still there: %v", err)
	}
}
