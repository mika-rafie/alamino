package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/status"
)

// A card sent back while Approve asks GitHub how its pull request stands
// is not merged: GitHub's head is still the commit shown, since a send back
// pushes nothing, so only the card as it is once Approve holds the lock of
// the pull request says its entry role has it again.
func TestACardSentBackWhileItIsApprovedIsNotMerged(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	shown := en.show(task.ID)
	answer := filepath.Join(t.TempDir(), "answer")
	en.fake.Change(func(f *fakegh.Forge) { f.Waits = map[string]string{"api graphql": answer} })

	asked := func() int {
		n := 0
		for _, call := range en.fake.Calls() {
			if len(call.Args) > 0 && call.Args[0] == "api" {
				n++
			}
		}
		return n
	}
	before := asked()
	approved := make(chan error, 1)
	go func() {
		_, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: shown.Shown, Subject: shown.Subject})
		approved <- err
	}()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if asked() > before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Approve did not ask GitHub how the pull request stands")
		}
	}
	// Approve waits on GitHub, and what asks GitHub from now on does not.
	en.fake.Change(func(f *fakegh.Forge) { f.Waits = nil })
	if _, err := en.c.SendBack(ctx, task.ID, "Keep the old endpoint."); err != nil {
		t.Fatalf("SendBack while Approve asks GitHub: %v", err)
	}
	if err := os.WriteFile(answer, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	err := <-approved
	refusedFor(t, err, status.Approve, "A role of this card has it again")
	if _, merged := en.fake.Last("pr", "merge"); merged {
		t.Error("a card sent back while it was approved reached gh pr merge")
	}
	if pr := en.pullRequest(task.ID); pr.MergedAt != nil {
		t.Errorf("the pull request of a card sent back while it was approved is recorded merged: %+v", pr)
	}
}
