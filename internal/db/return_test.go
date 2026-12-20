package db

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestAReturnIsStoredWithTheHandoffThatGivesTheCardBack(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)
	at := typed.Add(time.Hour)

	returns := []NewReturn{
		{Kind: ReturnSendBack, To: "maker", Comment: "Keep the <b>total</b> & $(run)", Head: "head"},
		{Kind: ReturnUpdate, To: "maker", Head: "head", Merged: "main"},
		{Kind: ReturnUpdate, Head: "head", Merged: "main2", Made: "merge"},
	}
	for _, n := range returns {
		if err := d.ChangeCard(ctx, card.ID, func(_ CardRecords, c *CardChange) error {
			_, err := c.Return(n, at)
			return err
		}); err != nil {
			t.Fatalf("Return(%+v): %v", n, err)
		}
	}
	r, err := d.CardRecords(ctx, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Returns) != 3 || len(r.Handoffs) != 3 || len(r.Items) != 3 {
		t.Fatalf("three returns made %d returns, %d handoffs and %d items", len(r.Returns), len(r.Handoffs), len(r.Items))
	}
	// The two that give the card back are handoffs from no role, as the
	// task the card started with is, each with an item that waits.
	for i, ret := range r.Returns[:2] {
		h := r.Handoffs[i+1]
		if ret.HandoffID != h.ID || h.Type != HandoffTask || h.Sender != "" || !slices.Equal(h.Recipients, []string{"maker"}) {
			t.Errorf("return %+v was delivered by %+v", ret, h)
		}
		if item := r.Items[i+1]; item.HandoffID != h.ID || item.Role != "maker" || !item.Waiting() {
			t.Errorf("return %+v made the item %+v", ret, item)
		}
		if got, ok := r.ReturnOf(h.ID); !ok || got != ret {
			t.Errorf("ReturnOf(%d) = %+v, %v", h.ID, got, ok)
		}
	}
	sent := r.Returns[0]
	if sent.Kind != ReturnSendBack || sent.Comment != returns[0].Comment || sent.Head != "head" || !sent.At.Equal(at) {
		t.Errorf("the send back is %+v", sent)
	}
	if clean := r.Returns[2]; clean.HandoffID != 0 || clean.Made != "merge" || clean.Merged != "main2" {
		t.Errorf("the clean update is %+v", clean)
	}
	if _, ok := r.ReturnOf(r.Handoffs[0].ID); ok {
		t.Error("the task the card started with is taken for a return")
	}
	if _, ok := r.ReturnOf(0); ok {
		t.Error("no handoff is taken for the clean update")
	}

	// What the table refuses, and a refused return leaves no handoff.
	for name, bad := range map[string]NewReturn{
		"a send back with no comment":           {Kind: ReturnSendBack, To: "maker", Head: "head"},
		"a send back that merged":               {Kind: ReturnSendBack, To: "maker", Comment: "c", Head: "head", Merged: "main"},
		"a send back to no role":                {Kind: ReturnSendBack, Comment: "c", Head: "head"},
		"an update that merged nothing":         {Kind: ReturnUpdate, To: "maker", Head: "head"},
		"a clean update that gives the card":    {Kind: ReturnUpdate, To: "maker", Head: "head", Merged: "main", Made: "merge"},
		"an update that neither gives nor made": {Kind: ReturnUpdate, Head: "head", Merged: "main"},
		"no head":                               {Kind: ReturnUpdate, Merged: "main", Made: "merge"},
		"another kind":                          {Kind: "rebase", Head: "head", Merged: "main", Made: "merge"},
	} {
		err := d.ChangeCard(ctx, card.ID, func(_ CardRecords, c *CardChange) error {
			_, err := c.Return(bad, at)
			return err
		})
		if err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	if again, _ := d.CardRecords(ctx, card.ID); len(again.Returns) != 3 || len(again.Handoffs) != 3 {
		t.Errorf("refused returns left %d returns and %d handoffs", len(again.Returns), len(again.Handoffs))
	}
}

func TestThePullRequestOfACardShowsTheHeadItWasBroughtUpTo(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)
	first := sampleFor(t, d, p.ID, card.ID, "head", "", typed)
	if err := d.RecordPullRequest(ctx, PullRequest{
		CardID: card.ID, Number: 12, Base: "main", OpenedAt: typed, OpenedCommit: "head", ShownCommit: "head", ShownAt: typed, SampleID: first.ID,
	}); err != nil {
		t.Fatal(err)
	}
	later := typed.Add(time.Hour)
	second := sampleFor(t, d, p.ID, card.ID, "next", "", later)
	if err := d.ShowPullRequestAt(ctx, card.ID, "next", second.ID, later); err != nil {
		t.Fatalf("ShowPullRequestAt: %v", err)
	}
	got, _, err := d.PullRequestOfCard(ctx, card.ID)
	if err != nil || got.ShownCommit != "next" || !got.ShownAt.Equal(later) || got.SampleID != second.ID || got.OpenedCommit != "head" {
		t.Errorf("brought up to date, the record is %+v, %v", got, err)
	}

	// A merged pull request shows what it was merged at.
	if err := d.MarkPullRequestMerged(ctx, card.ID, "squash", later); err != nil {
		t.Fatal(err)
	}
	if err := d.ShowPullRequestAt(ctx, card.ID, "after", first.ID, later); !errors.Is(err, ErrNotOpen) {
		t.Errorf("a merged pull request brought up to date: %v, want ErrNotOpen", err)
	}
	other := startCard(t, d, addTask(t, d, p.ID, "Another").ID)
	if err := d.ShowPullRequestAt(ctx, other.ID, "next", second.ID, later); !errors.Is(err, ErrNotFound) {
		t.Errorf("no pull request brought up to date: %v, want ErrNotFound", err)
	}
}

// The first try of a send back is kept while the comment stays the same,
// replaced by a try of another comment, and cleared once a send back is
// recorded.
func TestTheFirstTryOfASendBackIsKeptUntilOneIsRecorded(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)
	tried := func(comment string, seen, want int) {
		t.Helper()
		got, err := d.SendBackTried(ctx, card.ID, comment, seen)
		if err != nil || got != want {
			t.Fatalf("SendBackTried(%q, %d) = %d, %v, want %d", comment, seen, got, err, want)
		}
	}
	tried("Keep the total.", 0, 0)
	tried("Keep the total.", 1, 0)
	tried("Drop the total.", 2, 2)

	// An update recorded keeps it, and a send back clears it.
	for _, n := range []NewReturn{
		{Kind: ReturnUpdate, Head: "head", Merged: "main", Made: "merge"},
		{Kind: ReturnSendBack, To: "maker", Comment: "Drop the total.", Head: "head"},
	} {
		if err := d.ChangeCard(ctx, card.ID, func(_ CardRecords, c *CardChange) error {
			_, err := c.Return(n, typed)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if n.Kind == ReturnUpdate {
			tried("Drop the total.", 3, 2)
		}
	}
	tried("Drop the total.", 3, 3)
}
