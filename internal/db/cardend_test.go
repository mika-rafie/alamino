package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A task is closed only while nothing of its card goes on, and a card whose
// task is closed is given no turn and no preparation: of a turn and a
// closing that come together, exactly one is kept.
func TestATaskIsClosedOnlyWhileNothingOfItsCardGoesOnAndThenRunsNothing(t *testing.T) {
	d, card, item := started(t)
	ctx := context.Background()
	turn := NewRoleTurn{CardID: card.ID, Role: "maker", ItemID: item.ID, Step: "work", Agent: "claude", Run: "r", QueuedAt: typed}
	id, err := d.AddRoleTurn(ctx, turn)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.CloseTask(ctx, card.TaskID, "dropped", typed); !errors.Is(err, ErrCardRunning) {
		t.Fatalf("CloseTask while a turn goes on = %v, want ErrCardRunning", err)
	}
	if err := d.EndRoleTurn(ctx, id, TurnEnd{Kind: "ended", At: typed}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetCardSetup(ctx, CardSetup{CardID: card.ID, StartedAt: typed}); err != nil {
		t.Fatal(err)
	}
	if err := d.CloseTask(ctx, card.TaskID, "dropped", typed); !errors.Is(err, ErrCardRunning) {
		t.Fatalf("CloseTask while the preparation goes on = %v, want ErrCardRunning", err)
	}
	if err := d.SetCardSetup(ctx, CardSetup{CardID: card.ID, StartedAt: typed, EndedAt: typed, Passed: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.CloseTask(ctx, card.TaskID, "dropped", typed); err != nil {
		t.Fatalf("CloseTask once nothing goes on: %v", err)
	}

	if _, err := d.AddRoleTurn(ctx, turn); !errors.Is(err, ErrNotOpen) {
		t.Errorf("AddRoleTurn on a card that ended = %v, want ErrNotOpen", err)
	}
	if err := d.SetCardSetup(ctx, CardSetup{CardID: card.ID, StartedAt: typed.Add(time.Hour)}); !errors.Is(err, ErrNotOpen) {
		t.Errorf("SetCardSetup on a card that ended = %v, want ErrNotOpen", err)
	}
	turns, _ := d.RoleTurns(ctx, card.ID)
	setup, _ := d.CardSetup(ctx, card.ID)
	if len(turns) != 1 || setup.Going() || !setup.Passed {
		t.Errorf("the refused records changed the card: turns %+v, setup %+v", turns, setup)
	}
}

func TestWhatACardWasLeftGoingOnIsEndedForItAlone(t *testing.T) {
	d, card, item := started(t)
	ctx := context.Background()
	other := startCard(t, d, addTask(t, d, projectOf(t, d, card), "Another").ID)
	records, err := d.CardRecords(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	add := func(c Card, item int64) {
		t.Helper()
		if _, err := d.AddRoleTurn(ctx, NewRoleTurn{CardID: c.ID, Role: "maker", ItemID: item, Step: "work", Agent: "claude", Run: "r", QueuedAt: typed}); err != nil {
			t.Fatal(err)
		}
		if err := d.SetCardSetup(ctx, CardSetup{CardID: c.ID, StartedAt: typed}); err != nil {
			t.Fatal(err)
		}
	}
	add(card, item.ID)
	add(other, records.Items[0].ID)

	if err := d.EndGoingOfCard(ctx, card.ID, "stopped", "alamino stopped", typed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	turns, _ := d.RoleTurns(ctx, card.ID)
	setup, _ := d.CardSetup(ctx, card.ID)
	if len(turns) != 1 || turns[0].Going() || turns[0].Kind != "stopped" || turns[0].Reason != "alamino stopped" {
		t.Errorf("the turn of the card is %+v", turns)
	}
	if setup.Going() || setup.Passed || setup.Reason != "alamino stopped" {
		t.Errorf("the setup of the card is %+v", setup)
	}
	turns, _ = d.RoleTurns(ctx, other.ID)
	setup, _ = d.CardSetup(ctx, other.ID)
	if !turns[0].Going() || !setup.Going() {
		t.Errorf("another card was ended too: %+v, %+v", turns, setup)
	}
}

func TestEveryCardIsListedWithItsProjectAndWhetherItEnded(t *testing.T) {
	d, card, _ := started(t)
	ctx := context.Background()
	project := projectOf(t, d, card)
	closed := startCard(t, d, addTask(t, d, project, "Dropped").ID)
	if err := d.CloseTask(ctx, closed.TaskID, "dropped", typed); err != nil {
		t.Fatal(err)
	}
	all, err := d.AllCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Card != card || all[0].Ended || all[0].ProjectID != project ||
		all[1].Card != closed || !all[1].Ended || all[1].ProjectID != project {
		t.Errorf("AllCards = %+v", all)
	}
}
