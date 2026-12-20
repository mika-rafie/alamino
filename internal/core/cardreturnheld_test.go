package core

import (
	"testing"

	"github.com/mika-rafie/alamino/internal/status"
)

// A card sent back whose first role completes its item with no handoff and
// no commit is at the head its pull request shows, with nothing waiting,
// and has not gone down its pack again: Approve stays refused, on the line
// as by the core.
func TestACardSentBackIsNotApprovedUntilItWentDownItsPackAgain(t *testing.T) {
	en, task, card := relayOpen(t)
	if _, err := en.c.SendBack(ctx, task.ID, "Keep the old endpoint."); err != nil {
		t.Fatalf("SendBack: %v", err)
	}
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	engine, err := en.c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	seat, err := engine.SeatAt(ctx, en.c.home.CardDir(itoa(card.ID)), p.Entry().Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Receive(ctx, seat); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Done(ctx, seat); err != nil {
		t.Fatalf("Done: %v", err)
	}

	pr := en.show(task.ID)
	if work, err := en.c.cardEnd(ctx, task.ID); err != nil || work.facts.FullyRun || work.facts.Busy || work.work.Head != pr.Shown {
		t.Fatalf("the card is not as this test means it: %+v, %v", work.facts, err)
	}
	approve, _ := pr.Status.Control(status.Approve)
	if approve.Enabled {
		t.Errorf("Approve is enabled for a card that did not go down its pack again")
	}
	read, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range read.Status.Steps {
		for _, control := range step.Controls {
			if control.Action == status.Approve && control.Enabled != approve.Enabled {
				t.Errorf("the line has Approve %+v, and the pull request %+v", control, approve)
			}
		}
	}
	_, err = en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: pr.Shown, Subject: pr.Subject})
	refusedFor(t, err, status.Approve, "has not gone down its whole pack since it was given back")
	if _, ok := en.fake.Last("pr", "merge"); ok {
		t.Error("a refused approval reached gh pr merge")
	}
}
