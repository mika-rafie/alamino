package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func startCard(t *testing.T, d *DB, taskID int64) Card {
	t.Helper()
	card, err := d.StartCard(context.Background(), NewCard{
		TaskID: taskID, Pack: "pair", Branch: fmt.Sprintf("alamino/%d", taskID),
		BaseCommit: "base", Entry: "maker", At: typed,
	})
	if err != nil {
		t.Fatalf("StartCard: %v", err)
	}
	return card
}

func TestACardIsStartedWithItsTaskWaitingForTheEntryRole(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	task := addTask(t, d, p.ID, "Show the total")
	card := startCard(t, d, task.ID)

	r, err := d.CardRecords(ctx, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Card != card || r.Task.ID != task.ID {
		t.Errorf("records of %+v name %+v and task %d", card, r.Card, r.Task.ID)
	}
	if len(r.Handoffs) != 1 || len(r.Items) != 1 {
		t.Fatalf("a new card has %d handoffs and %d items, want one of each", len(r.Handoffs), len(r.Items))
	}
	h, item := r.Handoffs[0], r.Items[0]
	if h.Type != HandoffTask || h.Sender != "" || !slices.Equal(h.Recipients, []string{"maker"}) || h.Priority != 50 {
		t.Errorf("the first handoff is %+v", h)
	}
	if item.Role != "maker" || item.HandoffID != h.ID || !item.Waiting() {
		t.Errorf("the first item is %+v", item)
	}
	if got, err := d.CardOfTask(ctx, task.ID); err != nil || got != card {
		t.Errorf("CardOfTask = %+v, %v", got, err)
	}
	if cards, err := d.Cards(ctx); err != nil || len(cards) != 1 || cards[0] != card {
		t.Errorf("Cards = %+v, %v", cards, err)
	}
}

func TestATaskHasOneCardAndAClosedTaskNone(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	task := addTask(t, d, p.ID, "Once")
	startCard(t, d, task.ID)
	if _, err := d.StartCard(ctx, NewCard{TaskID: task.ID, Pack: "pair", Branch: "other", BaseCommit: "b", Entry: "maker", At: typed}); !errors.Is(err, ErrCardExists) {
		t.Errorf("a second card of a task: %v, want ErrCardExists", err)
	}
	closed := addTask(t, d, p.ID, "Closed")
	if err := d.CloseTask(ctx, closed.ID, "dropped", typed); err != nil {
		t.Fatal(err)
	}
	if _, err := d.StartCard(ctx, NewCard{TaskID: closed.ID, Pack: "pair", Branch: "closed", BaseCommit: "b", Entry: "maker", At: typed}); !errors.Is(err, ErrNotOpen) {
		t.Errorf("a card of a closed task: %v, want ErrNotOpen", err)
	}
	if cards, err := d.Cards(ctx); err != nil || len(cards) != 1 {
		t.Errorf("Cards = %+v, %v, want the one card", cards, err)
	}
}

func TestAChangeOfACardIsKeptWholeOrNotAtAll(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Whole").ID)
	refused := errors.New("refused")
	err := d.ChangeCard(ctx, card.ID, func(r CardRecords, c *CardChange) error {
		if err := c.Dequeue([]int64{r.Items[0].ID}, "head", typed); err != nil {
			return err
		}
		return refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("ChangeCard = %v", err)
	}
	r, _ := d.CardRecords(ctx, card.ID)
	if !r.Items[0].Waiting() {
		t.Errorf("a refused change dequeued the item: %+v", r.Items[0])
	}
}

func TestAnItemMovesOnlyFromTheStateItIsIn(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Moves").ID)
	r, _ := d.CardRecords(ctx, card.ID)
	id := r.Items[0].ID
	move := func(f func(*CardChange) error) error {
		return d.ChangeCard(ctx, card.ID, func(_ CardRecords, c *CardChange) error { return f(c) })
	}
	if err := move(func(c *CardChange) error { return c.Complete([]int64{id}, typed) }); !errors.Is(err, ErrCardChanged) {
		t.Errorf("completing a waiting item: %v, want ErrCardChanged", err)
	}
	if err := move(func(c *CardChange) error { return c.Dequeue([]int64{id}, "head", typed) }); err != nil {
		t.Fatal(err)
	}
	if err := move(func(c *CardChange) error { return c.Dequeue([]int64{id}, "head", typed) }); !errors.Is(err, ErrCardChanged) {
		t.Errorf("dequeuing an item twice: %v, want ErrCardChanged", err)
	}
	if err := move(func(c *CardChange) error { return c.Complete([]int64{id}, typed.Add(time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	r, _ = d.CardRecords(ctx, card.ID)
	if got := r.Items[0]; got.BaseCommit != "head" || got.InProcess() || got.Waiting() || got.CompletedAt.IsZero() {
		t.Errorf("the item is %+v", got)
	}
	// An item of another card is not moved through this one.
	other := startCard(t, d, addTask(t, d, p.ID, "Other").ID)
	o, _ := d.CardRecords(ctx, other.ID)
	if err := move(func(c *CardChange) error { return c.Dequeue([]int64{o.Items[0].ID}, "head", typed) }); !errors.Is(err, ErrCardChanged) {
		t.Errorf("dequeuing an item of another card: %v, want ErrCardChanged", err)
	}
}

func TestAMergeOnlyItemIsStoredDoneAndARoleHasOnePendingChallenge(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Copies").ID)
	err := d.ChangeCard(ctx, card.ID, func(_ CardRecords, c *CardChange) error {
		if err := c.Challenge("checker", "one", "c1", typed); err != nil {
			return err
		}
		if err := c.Challenge("checker", "two", "c2", typed); err != nil {
			return err
		}
		_, err := c.Send(NewHandoff{
			Sender: "checker", Type: HandoffGit, Recipients: []string{"maker"}, Priority: 0, Commit: "c2",
			Items: []NewItem{{Role: "maker", MergeOnly: true}},
		}, typed)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := d.CardRecords(ctx, card.ID)
	if len(r.Audits) != 2 || r.Audits[0].SettledAt.IsZero() || !r.Audits[1].SettledAt.IsZero() {
		t.Errorf("audits = %+v, want the first settled and the second pending", r.Audits)
	}
	last := r.Items[len(r.Items)-1]
	if last.Waiting() || last.InProcess() {
		t.Errorf("a merge-only item is %+v, want done", last)
	}
	// The database holds one pending challenge per role of a card.
	_, err = d.sql.Exec(`INSERT INTO handoff_audit (card_id, role, candidate, commit_id, challenged_at) VALUES (?, 'checker', 'x', 'c', 't')`, card.ID)
	if err == nil {
		t.Error("a second pending challenge of a role was stored")
	}
}

func TestAQuestionIsAnsweredOnce(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Asks").ID)
	var id int64
	err := d.ChangeCard(ctx, card.ID, func(r CardRecords, c *CardChange) (err error) {
		id, err = c.Ask(r.Items[0].ID, "Which total?", typed)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AnswerQuestion(ctx, id, "The cart's.", typed); err != nil {
		t.Fatal(err)
	}
	if err := d.AnswerQuestion(ctx, id, "Again.", typed); !errors.Is(err, ErrAnswered) {
		t.Errorf("a second answer: %v, want ErrAnswered", err)
	}
	if err := d.AnswerQuestion(ctx, id+1, "None.", typed); !errors.Is(err, ErrNotFound) {
		t.Errorf("an answer to no question: %v, want ErrNotFound", err)
	}
	r, _ := d.CardRecords(ctx, card.ID)
	if len(r.Questions) != 1 || r.Questions[0].Text != "Which total?" || r.Questions[0].Answer != "The cart's." {
		t.Errorf("questions = %+v", r.Questions)
	}
}
