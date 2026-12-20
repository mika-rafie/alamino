package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// useRecipe stores a recipe of the shop and confirms it.
func (en *ending) useRecipe(r recipe.Recipe) {
	en.t.Helper()
	set, err := en.c.SetRecipe(ctx, "shop", r)
	if err != nil {
		en.t.Fatal(err)
	}
	if _, err := en.c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		en.t.Fatal(err)
	}
}

// updatingHere starts an update of the card of a task from its base in the
// core of en, and returns once a command of the recipe runs on the merge,
// with what the update ends with. The recipe of en waits in its install.
func updatingHere(t *testing.T, en *ending, taskID int64) <-chan error {
	t.Helper()
	running := make(chan struct{})
	started := sync.OnceFunc(func() { close(running) })
	ended := make(chan error, 1)
	go func() {
		_, err := en.c.UpdateFromBase(ctx, taskID, OpenProgress{Measure: MeasureOptions{Running: func(setup.Command) { started() }}})
		ended <- err
	}()
	select {
	case <-running:
	case err := <-ended:
		t.Fatalf("the update ended with %v before a command ran", err)
	case <-time.After(30 * time.Second):
		t.Fatal("no command of the update started")
	}
	return ended
}

// An update from base is noted as this program's opening: the status says
// what it does, with one reason on every other control, its Stop is enabled
// and labelled for it, and a stop while the merge is brought up to date
// pushes nothing and leaves the merge recorded and the branch at it, which
// Update the pull request brings up to date, as an update asked again does.
// Closing the core stops it and waits for it the same way.
func TestAnUpdateFromBaseIsStoppedOnlyWhereItLeavesNothingHalfDone(t *testing.T) {
	for _, how := range []string{"stop", "quit"} {
		t.Run(how, func(t *testing.T) {
			asPerson(t)
			en, task, head := approvable(t, checkable(printsEnv()))
			card, err := en.c.db.CardOfTask(ctx, task.ID)
			if err != nil {
				t.Fatal(err)
			}
			en.useRecipe(waitedRecipe())
			en.origin.Write("docs/later.md", "# Later\n")
			merged := en.origin.Commit("a change on main")
			ended := updatingHere(t, en, task.ID)

			if how == "quit" {
				if err := en.c.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
				if err := <-ended; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "merged as") {
					t.Errorf("the update ended with %v, want the stop and what was merged", err)
				}
				measuredNothing(t, en)
				if pushed := en.origin.Git("rev-parse", "refs/heads/"+card.Branch); pushed != head {
					t.Errorf("an update stopped by the close pushed %s over %s", pushed, head)
				}
				return
			}

			shown := en.pullRequest(task.ID).Status
			const why = "The default branch is being merged into this card, and then its pull request brought up to date."
			for _, control := range shown.Controls {
				if control.Action == status.StopOpening {
					if !control.Enabled || control.Label != "Stop the update" {
						t.Errorf("Stop while this program updates the card is %+v, want it enabled as Stop the update", control)
					}
					continue
				}
				if control.Enabled || control.Reason != why {
					t.Errorf("%s is %+v while this program updates the card, want %q", control.Action, control, why)
				}
			}
			if !shown.Opening || !shown.FromBase {
				t.Errorf("the status of a card this program updates is %+v, want it updating from its base", shown)
			}
			if control := en.lineControl(task.ID, status.SendBack); control.Enabled || control.Reason != why {
				t.Errorf("Send back on the line of the card is %+v while this program updates it, want %q", control, why)
			}

			stopped, err := en.c.StopOpening(ctx, task.ID)
			if err != nil {
				t.Fatalf("StopOpening: %v", err)
			}
			measuredNothing(t, en)
			err = <-ended
			if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "was stopped") || !strings.Contains(err.Error(), "merged as") {
				t.Errorf("the stopped update ended with %v, want the stop and what was merged", err)
			}
			if pushed := en.origin.Git("rev-parse", "refs/heads/"+card.Branch); pushed != head {
				t.Errorf("a stopped update pushed %s over %s", pushed, head)
			}
			// The merge is the branch's, as recorded: nothing is half made.
			worktree := en.c.home.CardDir(itoa(card.ID))
			made := gittest.Run(t, worktree, "rev-parse", "HEAD")
			if parents := gittest.Run(t, worktree, "log", "-1", "--format=%P"); parents != head+" "+merged {
				t.Errorf("after the stop the worktree is at %s whose parents are %q, want the merge of %s", made, parents, merged)
			}
			if work, err := en.c.cardEnd(ctx, task.ID); err != nil || !work.work.FullyRun || work.work.Head != made {
				t.Errorf("after the stop the card is not the merge it recorded: %v", err)
			}
			open, _ := stopped.Status.Control(status.OpenPullRequest)
			if stopped.Status.Opening || stopped.Status.FromBase || !open.Enabled || open.Label != "Update the pull request" || stopped.Shown != head {
				t.Errorf("the pull request after the stop is %+v, want it showing %s with Update the pull request enabled", stopped, head)
			}

			// An update asked again finds the merge made, and brings the pull
			// request up to date with it.
			en.useRecipe(checkable(printsEnv()))
			again, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
			if err != nil {
				t.Fatalf("UpdateFromBase again: %v", err)
			}
			if !again.UpToDate || !again.BroughtUpToDate || again.PullRequest.Shown != made {
				t.Errorf("the update asked again = %+v, want the merge %s brought up to date", again, made)
			}
		})
	}
}

// A stop before the merge leaves nothing merged: the card and its pull
// request are as they were, and Update from base is enabled again.
func TestAnUpdateStoppedBeforeItsMergeMergesNothing(t *testing.T) {
	asPerson(t)
	en, task, head := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.origin.Write("docs/later.md", "# Later\n")
	en.origin.Commit("a change on main")

	stop, cancel := context.WithCancel(ctx)
	defer cancel()
	// The update is stopped as soon as it began, before it fetched.
	_, err = en.c.UpdateFromBase(stop, task.ID, OpenProgress{Begun: cancel})
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "nothing was merged") {
		t.Fatalf("the update stopped as it began ended with %v, want the stop and that nothing was merged", err)
	}
	if got := gittest.Run(t, en.c.home.CardDir(itoa(card.ID)), "rev-parse", "HEAD"); got != head {
		t.Errorf("the worktree is at %s after a stop before the merge, want %s", got, head)
	}
	pr := en.pullRequest(task.ID)
	if update, _ := pr.Status.Control(status.UpdateFromBase); !update.Enabled || pr.Status.Opening || pr.Shown != head {
		t.Errorf("after a stop before the merge the pull request is %+v, want it as it was with Update from base enabled", pr)
	}
	if work, err := en.c.cardEnd(ctx, task.ID); err != nil || len(work.work.Records.Returns) != 0 {
		t.Errorf("a stop before the merge recorded a return: %v", err)
	}
}

// A stop that lands once the merge is recorded, when the move of the
// worktree to it then fails, says the merge was made, with the error of the
// move: neither that nothing was merged, nor the stop alone.
func TestAnUpdateStoppedOnceItsMergeIsRecordedSaysWhatWentWrong(t *testing.T) {
	asPerson(t)
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.origin.Write("docs/later.md", "# Later\n")
	en.origin.Commit("a change on main")
	worktree := en.c.home.CardDir(itoa(card.ID))
	gitDir := gittest.Run(t, worktree, "rev-parse", "--absolute-git-dir")
	en.c.updated = func(cardID int64) {
		// The stop StopOpening sends, without its wait for the end of the
		// update, which runs this.
		en.c.runs.Lock()
		en.c.openings[cardID].stop()
		en.c.runs.Unlock()
		// A git that holds the index of the worktree keeps it from moving.
		if err := os.WriteFile(filepath.Join(gitDir, "index.lock"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	_, err = en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("the update ended with %v, want the stop", err)
	}
	if text := err.Error(); !strings.Contains(text, "stopped once the default branch was merged as") ||
		!strings.Contains(text, "move the working tree to") || strings.Contains(text, "nothing was merged") {
		t.Errorf("the update ended with %q, want what was merged and why the worktree did not move", text)
	}
}
