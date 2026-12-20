package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
)

func TestAStartedTaskIsDroppedAndTheSweepListsWhatNoCardOwns(t *testing.T) {
	worktree := startedCard(t)
	home := os.Getenv("ALAMINO_HOME")

	if got := refused(t, "task", "done", "1"); got != "alamino: Done is not possible for task 1. A started task is done when its pull request is merged: approve it, or drop the task.\n" {
		t.Errorf("task done of a started task: %q", got)
	}
	same(t, "task drop", ok(t, "task", "drop", "1"), "Task 1 of shop is dropped: Holy Hand Grenade\n")
	if _, err := os.Stat(worktree); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the worktree of the dropped task is still there: %v", err)
	}
	shown := squeezed(ok(t, "task", "show", "1"))
	if !strings.Contains(shown, " status Dropped\n") || strings.Contains(shown, "\nSteps\n") {
		t.Errorf("task show of the dropped task:\n%s", shown)
	}

	same(t, "a sweep with nothing left", ok(t, "card", "sweep"), "No card that ended left anything behind.\n")
	stray := filepath.Join(home, "cards", "stray")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	same(t, "a sweep with a folder no card owns", ok(t, "card", "sweep"),
		"No card is recorded for these, so they were left:\n  "+stray+"\n")
	var swept core.Swept
	if err := json.Unmarshal([]byte(ok(t, "card", "sweep", "--json")), &swept); err != nil {
		t.Fatal(err)
	}
	if len(swept.Ended) != 0 || len(swept.Left) != 0 || !slices.Equal(swept.Unowned, []string{stray}) {
		t.Errorf("card sweep --json: %+v", swept)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("the sweep touched the folder no card owns: %v", err)
	}
}

// A turn no program runs was left going on by one that stopped, and is not
// said to run.
func TestATurnLeftGoingOnIsNotSaidToRun(t *testing.T) {
	turn := &core.CardTurn{Role: "coder", Step: "work"}
	for runner, want := range map[core.Where]string{
		core.Nowhere:   "the coder role was going on when alamino stopped (work)",
		core.Elsewhere: "the coder role runs (work)",
		core.Here:      "the coder role runs (work)",
	} {
		task := core.Task{Card: &core.Card{Pack: "two-pack", Runner: runner, Turn: turn}}
		if got := cardState(task); got != want {
			t.Errorf("with the cards run %q: %q, want %q", runner, got, want)
		}
	}
}

func TestAPreparationLeftGoingOnIsNotSaidToRun(t *testing.T) {
	going := &core.Preparation{State: "going"}
	for runner, want := range map[core.Where]string{
		core.Nowhere:   "the worktree was being made ready when alamino stopped",
		core.Elsewhere: "the worktree is being made ready",
		core.Here:      "the worktree is being made ready",
	} {
		task := core.Task{Card: &core.Card{Pack: "two-pack", Runner: runner, Preparation: going}}
		if got := cardState(task); got != want {
			t.Errorf("with the cards run %q: %q, want %q", runner, got, want)
		}
	}
}

// The processes a sweep stopped are said, also for a card whose cleanup
// was not finished.
func TestASweepSaysTheProcessesItStopped(t *testing.T) {
	for name, c := range map[string]struct {
		swept core.Swept
		want  string
	}{
		"removed": {core.Swept{Ended: []int64{4}, Stopped: 1},
			"Removed what the cards that ended left: card 4.\nStopped 1 process left in the worktrees of cards that ended.\n"},
		"left": {core.Swept{Stopped: 2, Left: []core.SweepLeft{{Card: 5, Task: 7, Reason: "the branch is at a commit its tag does not keep"}}},
			"Stopped 2 processes left in the worktrees of cards that ended.\nCard 5 of task 7 ended, and what it left stays: the branch is at a commit its tag does not keep\n"},
	} {
		var out strings.Builder
		if err := printSwept(&out, c.swept); err != nil {
			t.Fatal(err)
		}
		same(t, name, out.String(), c.want)
	}
}
