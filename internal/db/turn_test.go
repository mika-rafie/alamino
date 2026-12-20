package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

// started is a card with its first item, for a turn to be of.
func started(t *testing.T) (*DB, Card, InboxItem) {
	t.Helper()
	d, p := withProject(t)
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)
	r, err := d.CardRecords(context.Background(), card.ID)
	if err != nil {
		t.Fatal(err)
	}
	return d, card, r.Items[0]
}

func TestARoleTurnIsQueuedThenStartedThenEndedAsItWas(t *testing.T) {
	d, card, item := started(t)
	ctx := context.Background()
	id, err := d.AddRoleTurn(ctx, NewRoleTurn{
		CardID: card.ID, Role: "maker", ItemID: item.ID, Step: "work",
		Agent: "claude", Model: "large", Effort: "high", Run: "card-1-item-1", QueuedAt: typed,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.QueueRoleTurn(ctx, id, "queued: the cap is reached"); err != nil {
		t.Fatal(err)
	}
	turns, err := d.RoleTurns(ctx, card.ID)
	if err != nil || len(turns) != 1 {
		t.Fatalf("RoleTurns = %+v, %v", turns, err)
	}
	if got := turns[0]; !got.Going() || !got.StartedAt.IsZero() || got.Reason != "queued: the cap is reached" || got.Kind != "" {
		t.Errorf("a queued turn reads %+v", got)
	}

	if err := d.StartRoleTurn(ctx, id, typed.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	end := TurnEnd{
		Kind: "ended", Session: "s-1", Resumed: true, TokensReported: true,
		Tokens:        Tokens{Input: 100, Output: 50, CacheRead: 7, CacheCreation: 3, Reasoning: 2},
		SessionTokens: Tokens{Input: 300, Output: 90, CacheRead: 8, CacheCreation: 4, Reasoning: 5},
		Wall:          1500 * time.Millisecond, Queued: 250 * time.Millisecond, At: typed.Add(3 * time.Second),
	}
	if err := d.EndRoleTurn(ctx, id, end); err != nil {
		t.Fatal(err)
	}
	// A second end changes nothing: the call ended once.
	if err := d.EndRoleTurn(ctx, id, TurnEnd{Kind: "failed", Reason: "late", At: typed.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	turns, _ = d.RoleTurns(ctx, card.ID)
	got := turns[0]
	want := RoleTurn{
		ID: id, CardID: card.ID, Role: "maker", ItemID: item.ID, Step: "work",
		Agent: "claude", Model: "large", Effort: "high", Run: "card-1-item-1", Session: "s-1", Resumed: true,
		QueuedAt: typed, StartedAt: typed.Add(time.Second), EndedAt: typed.Add(3 * time.Second), Kind: "ended",
		Tokens: end.Tokens, SessionTokens: end.SessionTokens, TokensReported: true,
		Wall: end.Wall, Queued: end.Queued,
	}
	if got != want {
		t.Errorf("an ended turn reads\n%+v\nwant\n%+v", got, want)
	}
}

func TestTheTurnsOfACardAreSummedPerRole(t *testing.T) {
	d, card, item := started(t)
	ctx := context.Background()
	add := func(role, step string, end *TurnEnd) {
		t.Helper()
		id, err := d.AddRoleTurn(ctx, NewRoleTurn{CardID: card.ID, Role: role, ItemID: item.ID, Step: step, Agent: "claude", Run: "r", QueuedAt: typed})
		if err != nil {
			t.Fatal(err)
		}
		if end != nil {
			end.At = typed
			if err := d.EndRoleTurn(ctx, id, *end); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("maker", "work", &TurnEnd{Kind: "ended", TokensReported: true, Tokens: Tokens{Input: 10, Output: 1}, Wall: time.Second})
	add("checker", "work", &TurnEnd{Kind: "failed", Reason: "no program", Wall: 2 * time.Second})
	add("maker", "audit", &TurnEnd{Kind: "ended", TokensReported: true, Tokens: Tokens{Input: 5, Output: 2}, Wall: 3 * time.Second, Queued: time.Second})
	add("maker", "continue", nil)

	turns, err := d.RoleTurns(ctx, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mine := TurnsOf(turns, "maker"); len(mine) != 3 || mine[1].Step != "audit" {
		t.Errorf("the turns of the maker are %+v", mine)
	}
	sums := SumByRole(turns)
	want := []RoleSum{
		{Role: "maker", Agent: "claude", Calls: 2, Tokens: Tokens{Input: 15, Output: 3}, Wall: 4 * time.Second, Queued: time.Second},
		{Role: "checker", Agent: "claude", Calls: 1, Unreported: 1, Wall: 2 * time.Second},
	}
	if len(sums) != 2 || sums[0] != want[0] || sums[1] != want[1] {
		t.Errorf("the sums are\n%+v\nwant\n%+v", sums, want)
	}
}

func TestTheTurnsAProgramLeftAreEndedAndARetryIsAskedOnce(t *testing.T) {
	d, card, item := started(t)
	ctx := context.Background()
	id, err := d.AddRoleTurn(ctx, NewRoleTurn{CardID: card.ID, Role: "maker", ItemID: item.ID, Step: "work", Agent: "claude", Run: "r", QueuedAt: typed})
	if err != nil {
		t.Fatal(err)
	}
	// A call that goes on is not one to retry.
	if err := d.RetryRoleTurn(ctx, id, typed); !errors.Is(err, ErrNotRetried) {
		t.Errorf("a retry of a call that goes on: %v", err)
	}
	if n, err := d.EndGoingRoleTurns(ctx, "stopped", "the program stopped", typed); err != nil || n != 1 {
		t.Fatalf("EndGoingRoleTurns = %d, %v", n, err)
	}
	if n, _ := d.EndGoingRoleTurns(ctx, "stopped", "again", typed); n != 0 {
		t.Errorf("%d turns were ended twice", n)
	}
	turns, _ := d.RoleTurns(ctx, card.ID)
	if got := turns[0]; got.Kind != "stopped" || got.Reason != "the program stopped" || got.Going() {
		t.Errorf("the turn reads %+v", got)
	}
	if err := d.RetryRoleTurn(ctx, id, typed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := d.RetryRoleTurn(ctx, id, typed.Add(time.Hour)); !errors.Is(err, ErrNotRetried) {
		t.Errorf("a second retry: %v", err)
	}
	turns, _ = d.RoleTurns(ctx, card.ID)
	if !turns[0].RetriedAt.Equal(typed.Add(time.Minute)) {
		t.Errorf("retried at %v", turns[0].RetriedAt)
	}
}

func TestWhatIsNotAStepOrAnEndOfATurnIsRefused(t *testing.T) {
	d, card, item := started(t)
	ctx := context.Background()
	if _, err := d.AddRoleTurn(ctx, NewRoleTurn{CardID: card.ID, Role: "maker", ItemID: item.ID, Step: "dance", Agent: "claude", Run: "r", QueuedAt: typed}); err == nil {
		t.Error("a step nobody knows was stored")
	}
	id, err := d.AddRoleTurn(ctx, NewRoleTurn{CardID: card.ID, Role: "maker", ItemID: item.ID, Step: "work", Agent: "claude", Run: "r", QueuedAt: typed})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.EndRoleTurn(ctx, id, TurnEnd{Kind: "vanished", At: typed}); err == nil {
		t.Error("an end nobody knows was stored")
	}
}

func TestTheSetupOfACardIsKeptOncePerCardAndRetriedOnce(t *testing.T) {
	d, card, _ := started(t)
	ctx := context.Background()
	if _, err := d.CardSetup(ctx, card.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a card nobody set up reads %v", err)
	}
	// A setup is stored when it starts, with no end, and is not retried
	// while it goes on.
	if err := d.SetCardSetup(ctx, CardSetup{CardID: card.ID, StartedAt: typed}); err != nil {
		t.Fatal(err)
	}
	if got, err := d.CardSetup(ctx, card.ID); err != nil || !got.Going() || got.Passed || string(got.Commands) != "[]" || string(got.Copied) != "[]" {
		t.Errorf("a setup that goes on reads %+v, %v", got, err)
	}
	if err := d.RetryCardSetup(ctx, card.ID, typed); !errors.Is(err, ErrNotRetried) {
		t.Errorf("a retry of a setup that goes on: %v", err)
	}
	if err := d.SetCardSetup(ctx, CardSetup{CardID: card.ID, StartedAt: typed, Passed: true}); err == nil {
		t.Error("a setup that passed with no end was stored")
	}
	failed := CardSetup{CardID: card.ID, StartedAt: typed, EndedAt: typed.Add(time.Second), Reason: "an install did not pass",
		Commands: []byte(`[{"folder":"api"}]`), Copied: []byte(`[".env"]`)}
	if err := d.SetCardSetup(ctx, failed); err != nil {
		t.Fatal(err)
	}
	if got, err := d.CardSetup(ctx, card.ID); err != nil || got.Going() || got.Passed || got.Reason != failed.Reason ||
		string(got.Commands) != string(failed.Commands) || string(got.Copied) != string(failed.Copied) {
		t.Errorf("CardSetup = %+v, %v", got, err)
	}
	if lists, err := d.CopiedIntoCards(ctx, projectOf(t, d, card)); err != nil || len(lists) != 1 || string(lists[0]) != `[".env"]` {
		t.Errorf("CopiedIntoCards = %q, %v", lists, err)
	}
	if err := d.RetryCardSetup(ctx, card.ID, typed); err != nil {
		t.Fatal(err)
	}
	if err := d.RetryCardSetup(ctx, card.ID, typed); !errors.Is(err, ErrNotRetried) {
		t.Errorf("a second retry: %v", err)
	}
	// The next setup takes the place of the last, and its retry with it.
	if err := d.SetCardSetup(ctx, CardSetup{CardID: card.ID, StartedAt: typed, EndedAt: typed, Passed: true, Commands: []byte(`[]`)}); err != nil {
		t.Fatal(err)
	}
	got, err := d.CardSetup(ctx, card.ID)
	if err != nil || !got.Passed || !got.RetriedAt.IsZero() || got.Reason != "" {
		t.Errorf("CardSetup = %+v, %v", got, err)
	}
	if err := d.RetryCardSetup(ctx, card.ID, typed); !errors.Is(err, ErrNotRetried) {
		t.Errorf("a retry of a setup that passed: %v", err)
	}
}

func TestTheStartedTasksOfAProjectAreItsOpenTasksWithACard(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	one := addTask(t, d, p.ID, "one")
	addTask(t, d, p.ID, "two")
	if n, err := d.StartedTasks(ctx, p.ID); err != nil || n != 0 {
		t.Fatalf("StartedTasks = %d, %v", n, err)
	}
	startCard(t, d, one.ID)
	if n, _ := d.StartedTasks(ctx, p.ID); n != 1 {
		t.Errorf("StartedTasks = %d, want 1", n)
	}
	if err := d.CloseTask(ctx, one.ID, "done", typed); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.StartedTasks(ctx, p.ID); n != 0 {
		t.Errorf("StartedTasks = %d after the task was closed", n)
	}
}

func projectOf(t *testing.T, d *DB, card Card) int64 {
	t.Helper()
	task, err := d.Task(context.Background(), card.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	return task.ProjectID
}
