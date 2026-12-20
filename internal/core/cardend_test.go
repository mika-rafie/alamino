package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/roleturn"
	"github.com/mika-rafie/alamino/internal/standin"
	"github.com/mika-rafie/alamino/internal/status"
)

// prepared starts a card of a new task and prepares its worktree with the
// confirmed recipe, as the run of the cards does before a role runs: the
// files of the recipe are copied into it, and the clone passes over them.
func (en *ending) prepared(title string) (Task, db.Card) {
	en.t.Helper()
	task, err := en.c.AddTask(ctx, NewTask{Project: "shop", Title: title, Body: "The body of " + title + "."})
	if err != nil {
		en.t.Fatal(err)
	}
	engine, err := en.c.Handoffs()
	if err != nil {
		en.t.Fatal(err)
	}
	card, err := engine.Start(ctx, task.ID, "two-pack")
	if err != nil {
		en.t.Fatalf("Start: %v", err)
	}
	if err := en.c.prepareCard(ctx, card); err != nil {
		en.t.Fatalf("prepareCard: %v", err)
	}
	if setup, err := en.c.db.CardSetup(ctx, card.ID); err != nil || !setup.Passed {
		en.t.Fatalf("the preparation of the card is %+v, %v", setup, err)
	}
	return task, card
}

// excluded says whether the exclude file of the shop's clone holds the file
// the recipe copies.
func (en *ending) excluded() bool {
	en.t.Helper()
	text, err := os.ReadFile(filepath.Join(en.c.home.CloneDir("1"), "info", "exclude"))
	if err != nil {
		en.t.Fatal(err)
	}
	return slices.Contains(strings.Split(string(text), "\n"), "/api/.env")
}

// assertEnded fails unless what a card left is gone as a merge leaves it:
// its worktree and the clone's memory of it, its branch in the clone, with
// its last commit kept under its archive tag.
func (en *ending) assertEnded(card db.Card, head string) {
	en.t.Helper()
	repo := en.c.cloneOf(1)
	if _, err := os.Stat(en.c.home.CardDir(itoa(card.ID))); !errors.Is(err, os.ErrNotExist) {
		en.t.Errorf("the worktree of card %d is still there: %v", card.ID, err)
	}
	if listed := gittest.Run(en.t, repo.Dir(), "worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		en.t.Errorf("the clone still knows of the worktree of card %d:\n%s", card.ID, listed)
	}
	if _, err := repo.BranchHead(ctx, card.Branch); err == nil {
		en.t.Errorf("the branch of card %d is still in the clone", card.ID)
	}
	if got := gittest.Run(en.t, repo.Dir(), "rev-parse", "refs/tags/"+clone.ArchiveTag(card.Branch)); got != head {
		en.t.Errorf("the archive tag of card %d is at %s, want %s", card.ID, got, head)
	}
}

// assertCleanedOnce fails when a second cleanup of a card that ended, or a
// sweep, changes anything.
func (en *ending) assertCleanedOnce(card db.Card) {
	en.t.Helper()
	repo := en.c.cloneOf(1)
	refs := gittest.Run(en.t, repo.Dir(), "for-each-ref", "--format=%(refname) %(objectname)")
	cards := snapshot(en.t, en.c.home.CardsDir())
	if err := en.c.endCard(ctx, 1, card); err != nil {
		en.t.Fatalf("endCard again: %v", err)
	}
	if swept, err := en.c.SweepCards(ctx); err != nil || len(swept.Ended) != 0 || len(swept.Left) != 0 || swept.Stopped != 0 {
		en.t.Errorf("a sweep after the end: %+v, %v, want it to find nothing", swept, err)
	}
	if got := gittest.Run(en.t, repo.Dir(), "for-each-ref", "--format=%(refname) %(objectname)"); got != refs {
		en.t.Errorf("a second cleanup changed the refs from\n%s\nto\n%s", refs, got)
	}
	sameSnapshot(en.t, "the cards", cards, snapshot(en.t, en.c.home.CardsDir()))
}

func TestADroppedCardIsCleanedUpAsAMergedOneAndItsCopiesLeaveTheExcludeFile(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	before := snapshot(t, en.checkout.Dir)
	task, card := en.prepared("Keep the total")
	head := en.commit(card, map[string]string{"api/total.py": "TOTAL = 3\n"})
	if _, err := os.Stat(filepath.Join(en.c.home.CardDir(itoa(card.ID)), "api", ".env")); err != nil {
		t.Fatalf("the recipe did not copy its file into the worktree: %v", err)
	}
	if !en.excluded() {
		t.Fatal("the clone does not pass over the file the recipe copied")
	}

	// Done is the merge's, and Drop is the person's.
	got, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if control, _ := got.Status.Control(status.MarkDone); control.Enabled || control.Reason != "A started task is done when its pull request is merged: approve it, or drop the task." {
		t.Errorf("Done of a started task is %+v", control)
	}
	_, err = en.c.MarkTaskDone(ctx, task.ID)
	refusedFor(t, err, status.MarkDone, "done when its pull request is merged")
	if control, _ := got.Status.Control(status.Drop); !control.Enabled {
		t.Fatalf("Drop of a started task nothing holds is disabled: %s", control.Reason)
	}

	dropped, err := en.c.DropTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("DropTask: %v", err)
	}
	if dropped.Status.State != status.Dropped || dropped.ClosedAt == nil {
		t.Errorf("the dropped task is %+v", dropped.Status)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != string(status.ClosedDropped) {
		t.Errorf("the task is closed as %q", row.ClosedAs)
	}
	en.assertEnded(card, head)
	if en.excluded() {
		t.Error("the file only the dropped card copied is still in the exclude file")
	}
	en.assertCleanedOnce(card)
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

func TestAPullRequestClosedOnGitHubEndsItsCardAsDropped(t *testing.T) {
	en, task, head := approvable(t, checkable(printsEnv()))
	before := snapshot(t, en.checkout.Dir)
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	if got := en.show(task.ID); got.Status.State != status.PullRequestClosed || got.ClosedAt == nil {
		t.Fatalf("closed on GitHub, the pull request is %+v", got)
	}
	got, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status.State != status.NotMerged || got.Status.Label != "Pull request closed" || got.ClosedAt == nil {
		t.Errorf("the task whose pull request was closed is %+v", got.Status)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != string(status.ClosedDropped) {
		t.Errorf("the task is closed as %q, want dropped", row.ClosedAs)
	}
	en.assertEnded(card, head)
	if en.excluded() {
		t.Error("the file only the ended card copied is still in the exclude file")
	}
	// The app deletes nothing on GitHub: a person closed the pull request
	// there, and its branch is theirs to delete.
	if !en.onGitHub(card.Branch) {
		t.Error("the branch was deleted on GitHub")
	}
	// The card ended, so a pull request reopened on GitHub is not taken up
	// again: the record says it was closed.
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "OPEN" })
	if got := en.show(task.ID); got.Status.State != status.PullRequestClosed {
		t.Errorf("reopened after the card ended, the pull request is %s", got.Status.State)
	}
	en.assertCleanedOnce(card)
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

// A pull request closed on GitHub ended its card and dropped its task. Once
// reopened and merged there, it is not taken up again: the record keeps the
// closing, and the task and its pull request both say it was closed.
func TestAPullRequestMergedOnGitHubAfterItsCardEndedByAClosingIsNotTakenUp(t *testing.T) {
	en, task, head := approvable(t, checkable(printsEnv()))
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	closed := en.show(task.ID)
	if closed.Status.State != status.PullRequestClosed || closed.ClosedAt == nil {
		t.Fatalf("closed on GitHub, the pull request is %+v", closed)
	}

	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State, f.PR(1).MergeCommit = "MERGED", head })
	if got := en.show(task.ID); got.Status.State != status.PullRequestClosed || got.MergedAt != nil || got.ClosedAt == nil {
		t.Errorf("merged on GitHub after its card ended, the pull request shows %s, merged at %v, closed at %v",
			got.Status.State, got.MergedAt, got.ClosedAt)
	}
	if got := en.pullRequest(task.ID); got.MergedAt != nil || got.ClosedAt == nil || !got.ClosedAt.Equal(*closed.ClosedAt) {
		t.Errorf("the record holds merged at %v and closed at %v, want the closing as it was at %v", got.MergedAt, got.ClosedAt, closed.ClosedAt)
	}
	got, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status.State != status.NotMerged || got.Status.Label != "Pull request closed" {
		t.Errorf("the task is %s, %q, want it said that its pull request was closed", got.Status.State, got.Status.Label)
	}
}

func TestATaskIsNotClosedWhileATurnOfItsCardRunsOrWaits(t *testing.T) {
	c, _ := newCore(t)
	confirmed(t, c, preparable("exit 0"))
	if err := os.MkdirAll(c.home.Root(), 0o700); err != nil {
		t.Fatal(err)
	}
	// Another program runs the cards.
	running, held, err := filelock.TryLock(c.home.EngineRunning())
	if err != nil || !held {
		t.Fatalf("the lock of the run of the cards: %v, %v", held, err)
	}
	defer running.Unlock()
	for _, c2 := range []struct {
		name   string
		queued string
		reason string
	}{
		{"runs", "", "A turn of this task is running"},
		{"waits for a slot", "2 turns are running, and 2 run at a time.", "A turn of this task waits for a slot"},
	} {
		t.Run(c2.name, func(t *testing.T) {
			id := startedTask(t, c)
			setUp(t, c, id, true)
			read, err := c.cardOfTask(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			turn, err := c.db.AddRoleTurn(ctx, db.NewRoleTurn{
				CardID: read.card.ID, Role: read.next.Role, ItemID: read.next.Item, Step: "work",
				Agent: "claude", Run: "card-" + itoa(read.card.ID), QueuedAt: c.now(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if c2.queued != "" {
				if err := c.db.QueueRoleTurn(ctx, turn, c2.queued); err != nil {
					t.Fatal(err)
				}
			}
			task, err := c.Task(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for action, act := range map[status.Action]func() (Task, error){
				status.Drop:     func() (Task, error) { return c.DropTask(ctx, id) },
				status.MarkDone: func() (Task, error) { return c.MarkTaskDone(ctx, id) },
			} {
				control, _ := task.Status.Control(action)
				if control.Enabled || !strings.HasPrefix(control.Reason, c2.reason) {
					t.Errorf("%s is %+v, want it disabled because %q", action, control, c2.reason)
				}
				_, err := act()
				var refusal *Refusal
				if !errors.As(err, &refusal) || refusal.Control != control {
					t.Errorf("%s: %v, want the refusal the status shows, %+v", action, err, control)
				}
			}
			if row, _ := c.db.Task(ctx, id); row.ClosedAs != "" {
				t.Errorf("the task was closed as %q", row.ClosedAs)
			}
			if _, err := os.Stat(c.home.CardDir(itoa(read.card.ID))); err != nil {
				t.Errorf("the worktree of the card is gone: %v", err)
			}
		})
	}
}

// stays starts a process that stands in a folder until it is stopped, as a
// process a killed program left in a worktree does, and returns a channel
// that is closed once it ended. The shell that starts it ends at once, so
// it is no process of this one, as what a killed program left is not: the
// stop leaves alone what this program runs.
func stays(t *testing.T, dir string) <-chan struct{} {
	t.Helper()
	program := standin.Write(t, filepath.Join(t.TempDir(), "stays"),
		"#!/bin/sh\nsleep 600 </dev/null >/dev/null 2>&1 &\necho $!\n")
	cmd := exec.Command(program)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("the process that stays did not say its pid: %q", out)
	}
	left, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		for left.Signal(syscall.Signal(0)) == nil {
			time.Sleep(20 * time.Millisecond)
		}
		close(ended)
	}()
	t.Cleanup(func() {
		_ = left.Kill()
		<-ended
	})
	return ended
}

// assertStopped fails unless a process stays started has ended.
func assertStopped(t *testing.T, ended <-chan struct{}) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the process in the worktree still runs")
	}
}

func TestADropEndsWhatAProgramThatStoppedLeftGoingOn(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.prepared("Keep the total")
	head := gittest.Run(t, en.c.home.CardDir(itoa(card.ID)), "rev-parse", "HEAD")
	read, err := en.c.cardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The program that ran the turn was killed: the turn is recorded as
	// going on, no program runs the cards, and the agent's process still
	// stands in the worktree.
	turn, err := en.c.db.AddRoleTurn(ctx, db.NewRoleTurn{
		CardID: card.ID, Role: read.next.Role, ItemID: read.next.Item, Step: "work",
		Agent: "claude", Run: "card-" + itoa(card.ID), QueuedAt: en.c.now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var ended <-chan struct{}
	if runtime.GOOS != "windows" {
		ended = stays(t, en.c.home.CardDir(itoa(card.ID)))
	}
	got, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if control, _ := got.Status.Control(status.Drop); !control.Enabled {
		t.Fatalf("Drop of a card whose turn no program runs is disabled: %s", control.Reason)
	}
	if _, err := en.c.DropTask(ctx, task.ID); err != nil {
		t.Fatalf("DropTask: %v", err)
	}
	turns, err := en.c.db.RoleTurns(ctx, card.ID)
	if err != nil || len(turns) != 1 || turns[0].ID != turn || turns[0].Kind != string(roleturn.Stopped) || turns[0].Reason != leftGoing {
		t.Errorf("the turn left going on is %+v, %v, want it stopped because %q", turns, err, leftGoing)
	}
	if ended != nil {
		assertStopped(t, ended)
	}
	en.assertEnded(card, head)
	if en.excluded() {
		t.Error("the file only the dropped card copied is still in the exclude file")
	}
}

func TestTheProgramThatRunsTheCardsEndsWhatGitHubEndedAndSweepsWhatAKillLeft(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	before := snapshot(t, en.checkout.Dir)
	// Two cards in review: GitHub merges the first and closes the second.
	mergedTask, mergedCard := en.started("Keep the total", "two-pack")
	mergedHead := en.fullyRun(mergedCard, nil)
	en.open(mergedTask.ID)
	closedTask, closedCard := en.started("Show the total", "two-pack")
	closedHead := en.fullyRun(closedCard, nil)
	en.open(closedTask.ID)
	// A third was dropped, and the program was killed before what the card
	// left was removed, with a process still standing in its worktree.
	killedTask, killedCard := en.prepared("Print the total")
	killedHead := gittest.Run(t, en.c.home.CardDir(itoa(killedCard.ID)), "rev-parse", "HEAD")
	if err := en.c.db.CloseTask(ctx, killedTask.ID, string(status.ClosedDropped), en.c.now()); err != nil {
		t.Fatal(err)
	}
	var ended <-chan struct{}
	if runtime.GOOS != "windows" {
		ended = stays(t, en.c.home.CardDir(itoa(killedCard.ID)))
	}
	// A folder no card is recorded for, which is not the app's to delete.
	stray := filepath.Join(en.c.home.CardsDir(), "stray")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stray, "notes.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	en.fake.Change(func(f *fakegh.Forge) {
		f.PR(1).State, f.PR(1).MergeCommit = "MERGED", mergedHead
		f.PR(2).State = "CLOSED"
	})

	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu     sync.Mutex
		sweeps []Swept
	)
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- en.c.RunCards(runCtx, CardOptions{
			Program: program, ReviewEvery: 20 * time.Millisecond, SweepEvery: 20 * time.Millisecond,
			Problem: func(card int64, err error) { t.Errorf("card %d: %v", card, err) },
			Swept: func(s Swept) {
				mu.Lock()
				defer mu.Unlock()
				sweeps = append(sweeps, s)
			},
		})
	}()
	closedAs := func(id int64) string {
		row, err := en.c.db.Task(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return row.ClosedAs
	}
	// The branch is the last that goes when a card ends.
	gone := func(card db.Card) bool {
		_, err := en.c.cloneOf(1).BranchHead(ctx, card.Branch)
		return err != nil
	}
	eventually(t, "the cards GitHub ended are ended", func() bool {
		return closedAs(mergedTask.ID) == string(status.ClosedDone) && closedAs(closedTask.ID) == string(status.ClosedDropped) &&
			gone(mergedCard) && gone(closedCard)
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("RunCards: %v", err)
	}

	if got, _ := en.c.Task(ctx, mergedTask.ID); got.Status.State != status.Merged {
		t.Errorf("the task merged on GitHub is %s", got.Status.State)
	}
	if got, _ := en.c.Task(ctx, closedTask.ID); got.Status.State != status.NotMerged {
		t.Errorf("the task whose pull request was closed on GitHub is %s", got.Status.State)
	}
	en.assertEnded(mergedCard, mergedHead)
	en.assertEnded(closedCard, closedHead)
	en.assertEnded(killedCard, killedHead)
	if ended != nil {
		assertStopped(t, ended)
	}
	if text, err := os.ReadFile(filepath.Join(stray, "notes.txt")); err != nil || string(text) != "mine\n" {
		t.Errorf("the folder no card is recorded for was touched: %q, %v", text, err)
	}
	// The sweep when the run started removed what the killed program left,
	// and said the folder it left.
	mu.Lock()
	defer mu.Unlock()
	if len(sweeps) == 0 || !slices.Contains(sweeps[0].Ended, killedCard.ID) || !slices.Equal(sweeps[0].Unowned, []string{stray}) || len(sweeps[0].Left) != 0 {
		t.Errorf("the sweeps told are %+v, want the first to remove card %d and leave %s", sweeps, killedCard.ID, stray)
	}
	if ended != nil && sweeps[0].Stopped == 0 {
		t.Errorf("the first sweep stopped no process: %+v", sweeps[0])
	}
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

// goingTurn records a turn of the last item of a card as going on, as a
// program that ran it and was killed leaves it.
func (en *ending) goingTurn(card db.Card) int64 {
	en.t.Helper()
	records, err := en.c.db.CardRecords(ctx, card.ID)
	if err != nil || len(records.Items) == 0 {
		en.t.Fatalf("the items of card %d: %+v, %v", card.ID, records.Items, err)
	}
	item := records.Items[len(records.Items)-1]
	turn, err := en.c.db.AddRoleTurn(ctx, db.NewRoleTurn{
		CardID: card.ID, Role: item.Role, ItemID: item.ID, Step: "work",
		Agent: "claude", Run: "card-" + itoa(card.ID), QueuedAt: en.c.now(),
	})
	if err != nil {
		en.t.Fatal(err)
	}
	return turn
}

// cardsRunElsewhere holds the locks of the run of the cards until the test
// ends, as another program that runs them does.
func (en *ending) cardsRunElsewhere() {
	en.t.Helper()
	if err := os.MkdirAll(en.c.home.Root(), 0o700); err != nil {
		en.t.Fatal(err)
	}
	for _, name := range []string{en.c.home.EngineLock(), en.c.home.EngineRunning()} {
		lock, held, err := filelock.TryLock(name)
		if err != nil || !held {
			en.t.Fatalf("the lock %s: %v, %v", name, held, err)
		}
		en.t.Cleanup(func() { _ = lock.Unlock() })
	}
}

func TestAPullRequestClosedOnGitHubEndsTheTurnAKilledProgramLeftAndTheCard(t *testing.T) {
	en, task, head := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn := en.goingTurn(card)
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	shown := en.show(task.ID)
	if shown.Waits != "" || shown.Unfinished != "" {
		t.Errorf("with no program running the cards, the end was left: %q, %q", shown.Waits, shown.Unfinished)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != string(status.ClosedDropped) {
		t.Fatalf("the task is closed as %q, want dropped", row.ClosedAs)
	}
	turns, err := en.c.db.RoleTurns(ctx, card.ID)
	if err != nil || turns[len(turns)-1].ID != turn || turns[len(turns)-1].Kind != string(roleturn.Stopped) {
		t.Errorf("the turn left going on is %+v, %v, want it stopped", turns, err)
	}
	en.assertEnded(card, head)
}

func TestAPullRequestClosedOnGitHubSaysWhyItsCardWaitsWhileATurnRunsElsewhere(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.goingTurn(card)
	en.cardsRunElsewhere()
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	shown := en.show(task.ID)
	if shown.Status.State != status.PullRequestClosed || !strings.Contains(shown.Waits, "a turn of its card runs") {
		t.Errorf("the pull request closed while a turn runs elsewhere is %s, waits %q", shown.Status.State, shown.Waits)
	}
	// Nothing failed, so nothing is said to be left undone.
	if shown.Unfinished != "" {
		t.Errorf("the wait for the turn is said to be left undone: %q", shown.Unfinished)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != "" {
		t.Errorf("the task was closed as %q while a turn of its card runs", row.ClosedAs)
	}
	if _, err := os.Stat(en.c.home.CardDir(itoa(card.ID))); err != nil {
		t.Errorf("the worktree of the card is gone: %v", err)
	}
}

// A card that ends, by a drop or by a look at GitHub in this program or the
// other, between the read of the list of the cards and the read of the card
// is passed over by the run, and no problem is told of it.
func TestACardThatEndsWhileTheRunReadsItIsPassedOverQuietly(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.prepared("Keep the total")
	ended := false
	en.c.reading = func(read db.Card) {
		if read.ID != card.ID || ended {
			return
		}
		ended = true
		if _, err := en.c.DropTask(ctx, task.ID); err != nil {
			t.Fatalf("DropTask: %v", err)
		}
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	err = en.c.RunCards(ctx, CardOptions{
		Program: program, UntilIdle: true,
		Problem: func(card int64, err error) { problems = append(problems, err.Error()) },
	})
	if err != nil {
		t.Fatalf("RunCards: %v", err)
	}
	if !ended {
		t.Fatal("the run did not read the card")
	}
	if len(problems) != 0 {
		t.Errorf("a card that ended normally was told as a problem: %q", problems)
	}
}

// The sweep lists the folders no card is recorded for, and not the files a
// system or a person's file manager writes beside them.
func TestTheSweepListsOnlyTheFoldersNoCardOwns(t *testing.T) {
	c, _ := newCore(t)
	for _, name := range []string{"stray", ".Trashes"} {
		if err := os.MkdirAll(filepath.Join(c.home.CardsDir(), name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{".DS_Store", "Thumbs.db", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(c.home.CardsDir(), name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	swept, err := c.SweepCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(c.home.CardsDir(), "stray")}; !slices.Equal(swept.Unowned, want) {
		t.Errorf("Unowned = %q, want %q", swept.Unowned, want)
	}
}

// A closing recorded while the card could not end yet, because a turn of it
// runs, is taken back when GitHub says the pull request is open again, and
// the task stays open.
func TestAClosingRecordedWhileATurnRunsIsTakenBackWhenThePullRequestIsReopened(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.goingTurn(card)
	en.cardsRunElsewhere()
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	if got := en.show(task.ID); got.Status.State != status.PullRequestClosed || got.ClosedAt == nil {
		t.Fatalf("closed on GitHub, the pull request is %+v", got)
	}
	// Without GitHub the record says so.
	if got := en.pullRequest(task.ID); got.Status.State != status.PullRequestClosed || got.ClosedAt == nil {
		t.Errorf("the record says %s, closed at %v", got.Status.State, got.ClosedAt)
	}
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "OPEN" })
	if got := en.show(task.ID); got.Status.State != status.PullRequestOpen || got.ClosedAt != nil || got.Waits != "" {
		t.Errorf("open again, the pull request is %s, closed at %v, waits %q", got.Status.State, got.ClosedAt, got.Waits)
	}
	if got := en.pullRequest(task.ID); got.ClosedAt != nil {
		t.Errorf("the record still holds the closing: %v", got.ClosedAt)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != "" {
		t.Errorf("the task was closed as %q", row.ClosedAs)
	}
}

// When the lock of the run of the cards, taken to end what a stopped program
// left going on, fails to be let go after the task was closed, the card ends
// all the same, and the failure is said with the answer.
func TestACardEndsWhenTheLockOfTheRunFailsToBeLetGoAfterTheClosing(t *testing.T) {
	const failed = "letting go of the lock failed"
	t.Run("drop", func(t *testing.T) {
		en := newEnding(t, checkable(printsEnv()))
		task, card := en.prepared("Keep the total")
		head := gittest.Run(t, en.c.home.CardDir(itoa(card.ID)), "rev-parse", "HEAD")
		en.goingTurn(card)
		en.c.releasing = func() error { return errors.New(failed) }
		if _, err := en.c.DropTask(ctx, task.ID); err == nil || !strings.Contains(err.Error(), failed) {
			t.Errorf("the drop answered %v, want it to say %q", err, failed)
		}
		if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != string(status.ClosedDropped) {
			t.Fatalf("the task is closed as %q, want dropped", row.ClosedAs)
		}
		en.assertEnded(card, head)
	})
	t.Run("closed on GitHub", func(t *testing.T) {
		en, task, head := approvable(t, checkable(printsEnv()))
		card, err := en.c.db.CardOfTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		en.goingTurn(card)
		en.c.releasing = func() error { return errors.New(failed) }
		en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
		if _, err := en.c.ShowPullRequest(ctx, task.ID); err == nil || !strings.Contains(err.Error(), failed) {
			t.Errorf("the show answered %v, want it to say %q", err, failed)
		}
		if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != string(status.ClosedDropped) {
			t.Fatalf("the task is closed as %q, want dropped", row.ClosedAs)
		}
		en.assertEnded(card, head)
	})
}

// A card whose pull request GitHub closed waits for a turn of it that runs
// in the program that runs the cards. That is no problem of the run: the
// read of the pull requests in review tells nothing of it, and the card
// stays to end at a later read.
func TestTheReadOfThePullRequestsInReviewTellsNoProblemOfACardThatWaitsForItsTurn(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.goingTurn(card)
	en.cardsRunElsewhere()
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	told := map[int64]error{}
	if err := en.c.reviewPullRequests(ctx, func(id int64, err error) { told[id] = err }); err != nil {
		t.Fatalf("reviewPullRequests: %v", err)
	}
	if _, read := told[card.ID]; !read || told[card.ID] != nil {
		t.Errorf("the read of card %d told %v (read: %v), want no problem", card.ID, told[card.ID], read)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != "" {
		t.Errorf("the task was closed as %q while a turn of its card runs", row.ClosedAs)
	}
}

// The lock of the end of a card goes with the card, so the folder of the
// locks does not grow by a file for each card that ended: after a drop, an
// end GitHub reported and a sweep, including one of a card that ended
// before the lock went with it.
func TestTheLockOfTheEndOfACardGoesWithTheCard(t *testing.T) {
	// The lock of the end of a card, and the one a look sees while the pull
	// request of the card is opened, brought up to date or approved.
	locksOf := func(en *ending, card db.Card) []string {
		return []string{en.c.home.PullRequestLock(itoa(card.ID)), en.c.home.PullRequestRunning(itoa(card.ID))}
	}
	gone := func(t *testing.T, paths []string) {
		t.Helper()
		for _, path := range paths {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the lock %s of the card is still there: %v", filepath.Base(path), err)
			}
		}
	}
	t.Run("drop", func(t *testing.T) {
		en := newEnding(t, checkable(printsEnv()))
		task, card := en.prepared("Keep the total")
		if _, err := en.c.DropTask(ctx, task.ID); err != nil {
			t.Fatalf("DropTask: %v", err)
		}
		gone(t, locksOf(en, card))
	})
	t.Run("closed on GitHub", func(t *testing.T) {
		en, task, _ := approvable(t, checkable(printsEnv()))
		card, err := en.c.db.CardOfTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
		en.show(task.ID)
		gone(t, locksOf(en, card))
	})
	t.Run("merged", func(t *testing.T) {
		en, task, _ := approvable(t, checkable(printsEnv()))
		card, err := en.c.db.CardOfTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		shown := en.show(task.ID)
		if _, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: shown.Shown, Subject: shown.Subject}); err != nil {
			t.Fatalf("ApprovePullRequest: %v", err)
		}
		gone(t, locksOf(en, card))
	})
	t.Run("sweep", func(t *testing.T) {
		en := newEnding(t, checkable(printsEnv()))
		task, card := en.prepared("Keep the total")
		if _, err := en.c.DropTask(ctx, task.ID); err != nil {
			t.Fatalf("DropTask: %v", err)
		}
		// A card that ended before its locks went with it left them.
		for _, path := range locksOf(en, card) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := en.c.SweepCards(ctx); err != nil {
			t.Fatalf("SweepCards: %v", err)
		}
		gone(t, locksOf(en, card))
	})
}
