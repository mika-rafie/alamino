package core

import (
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/status"
)

// What the recipe became after the pull request was opened disables only
// what runs it: the pull request is still read, shown, drawn on the board
// and approved.
func TestAnOpenPullRequestIsShownAndApprovedWhateverBecameOfTheRecipe(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	project, err := en.c.db.Project(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	read := func(want string) {
		t.Helper()
		if _, err := en.c.Task(ctx, task.ID); err != nil {
			t.Fatalf("Task: %v", err)
		}
		shown := en.show(task.ID)
		if approve, _ := shown.Status.Control(status.Approve); !approve.Enabled {
			t.Errorf("Approve is %+v", approve)
		}
		if send, _ := shown.Status.Control(status.SendBack); !send.Enabled {
			t.Errorf("Send back is %+v", send)
		}
		if update, _ := shown.Status.Control(status.UpdateFromBase); update.Enabled || !strings.Contains(update.Reason, want) {
			t.Errorf("Update from base is %+v, want it disabled for %q", update, want)
		}
		board, err := en.c.Board(ctx, "shop")
		if err != nil {
			t.Fatalf("Board: %v", err)
		}
		for _, card := range board.Projects[0].Cards {
			if card.ID == task.ID && card.Status.State == status.Failed {
				t.Errorf("the board says the card failed: %+v", card.Status.Steps)
			}
		}
	}

	// The recipe was reset and the structure of the project cleared: no
	// recipe can be proposed, and none is needed to read the pull request.
	if _, err := en.c.db.DeleteProjectSetup(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	if err := en.c.db.SetProjectSurvey(ctx, project.ID, db.ProjectSurvey{DefaultBranch: project.DefaultBranch}); err != nil {
		t.Fatal(err)
	}
	read("The recipe of this project is not confirmed")

	// A recipe stored in a shape this program cannot read.
	if _, err := en.c.db.SetProjectSetup(ctx, project.ID, []byte("{"), en.c.now()); err != nil {
		t.Fatal(err)
	}
	read("The recipe of this project as it was stored cannot be read")
	_, err = en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	refusedFor(t, err, status.UpdateFromBase, "cannot be read")

	merged, err := en.approve(task.ID)
	if err != nil || merged.Status.State != status.PullRequestMerged {
		t.Fatalf("ApprovePullRequest = %+v, %v", merged.Status, err)
	}
}
