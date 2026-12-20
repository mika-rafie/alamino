package db

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// sampleFor stores a sample of a commit, taken for a card when cardID is
// not 0, and returns it as it is read back.
func sampleFor(t *testing.T, d *DB, projectID, cardID int64, commit, tools string, at time.Time) QualitySample {
	t.Helper()
	s := QualitySample{ProjectID: projectID, CardID: cardID, Commit: commit, MeasuredAt: at, Tools: tools, TestsPassed: 1, Detail: []byte(`{}`)}
	id, err := d.AddQualitySample(context.Background(), s)
	if err != nil {
		t.Fatalf("AddQualitySample: %v", err)
	}
	s.ID = id
	return s
}

func TestThePullRequestOfACardIsRecordedOnceAndReadBack(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)

	if _, ok, err := d.PullRequestOfCard(ctx, card.ID); err != nil || ok {
		t.Fatalf("a new card has a pull request: %v, %v", ok, err)
	}
	sample := sampleFor(t, d, p.ID, card.ID, "head", "digest", typed)
	opened := typed.Add(time.Hour)
	want := PullRequest{
		CardID: card.ID, Number: 12, Base: "main", OpenedAt: opened, OpenedCommit: "head",
		ShownCommit: "head", ShownAt: opened, SampleID: sample.ID,
	}
	if err := d.RecordPullRequest(ctx, want); err != nil {
		t.Fatalf("RecordPullRequest: %v", err)
	}
	got, ok, err := d.PullRequestOfCard(ctx, card.ID)
	if err != nil || !ok || got != want {
		t.Errorf("PullRequestOfCard = %+v, %v, %v, want %+v", got, ok, err, want)
	}
	if got.Merged() || got.Closed() {
		t.Errorf("a new pull request is merged (%v) or closed (%v)", got.Merged(), got.Closed())
	}

	// A card has one, and a second record changes nothing.
	other := want
	other.Number = 13
	if err := d.RecordPullRequest(ctx, other); !errors.Is(err, ErrPullRequestExists) {
		t.Errorf("a second pull request of the card: %v, want ErrPullRequestExists", err)
	}
	if got, _, _ := d.PullRequestOfCard(ctx, card.ID); got != want {
		t.Errorf("after the refusal the record is %+v", got)
	}

	// What the table refuses: a pull request of no card, and one with no
	// number, no base, no commit, no moment, or no recorded test run.
	for name, bad := range map[string]PullRequest{
		"no card": {CardID: card.ID + 7, Number: 1, Base: "main", OpenedAt: opened, OpenedCommit: "h", ShownCommit: "h", ShownAt: opened, SampleID: sample.ID},
	} {
		if err := d.RecordPullRequest(ctx, bad); err == nil {
			t.Errorf("a pull request with %s was recorded", name)
		}
	}
	second := startCard(t, d, addTask(t, d, p.ID, "Another").ID)
	for name, bad := range map[string]PullRequest{
		"no number": {CardID: second.ID, Base: "main", OpenedAt: opened, OpenedCommit: "h", ShownCommit: "h", ShownAt: opened, SampleID: sample.ID},
		"no sample": {CardID: second.ID, Number: 2, Base: "main", OpenedAt: opened, OpenedCommit: "h", ShownCommit: "h", ShownAt: opened, SampleID: sample.ID + 99},
		"no base":   {CardID: second.ID, Number: 2, OpenedAt: opened, OpenedCommit: "h", ShownCommit: "h", ShownAt: opened, SampleID: sample.ID},
		"no commit": {CardID: second.ID, Number: 2, Base: "main", OpenedAt: opened, ShownAt: opened, SampleID: sample.ID},
		"no moment": {CardID: second.ID, Number: 2, Base: "main", OpenedCommit: "h", ShownCommit: "h", SampleID: sample.ID},
	} {
		if err := d.RecordPullRequest(ctx, bad); err == nil {
			t.Errorf("a pull request with %s was recorded", name)
		}
	}
	if _, ok, _ := d.PullRequestOfCard(ctx, second.ID); ok {
		t.Error("a refused record left a pull request")
	}
}

func TestAMergeIsRecordedOnceAndAClosedPullRequestCanBeSeenOpenAgain(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)
	sample := sampleFor(t, d, p.ID, card.ID, "head", "digest", typed)
	if err := d.RecordPullRequest(ctx, PullRequest{
		CardID: card.ID, Number: 12, Base: "main", OpenedAt: typed, OpenedCommit: "head", ShownCommit: "head", ShownAt: typed, SampleID: sample.ID,
	}); err != nil {
		t.Fatal(err)
	}
	read := func() PullRequest {
		t.Helper()
		got, ok, err := d.PullRequestOfCard(ctx, card.ID)
		if err != nil || !ok {
			t.Fatalf("PullRequestOfCard: %v, %v", ok, err)
		}
		return got
	}

	seen := typed.Add(time.Hour)
	if err := d.SetPullRequestClosed(ctx, card.ID, seen); err != nil {
		t.Fatalf("SetPullRequestClosed: %v", err)
	}
	if got := read(); !got.Closed() || !got.ClosedAt.Equal(seen) || got.Merged() {
		t.Errorf("seen closed, the record is %+v", got)
	}
	if err := d.SetPullRequestClosed(ctx, card.ID, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Closed() {
		t.Errorf("seen open again, the record is still closed at %v", got.ClosedAt)
	}

	// A merge ends it: it is not closed, and neither a second merge nor a
	// closing changes what was recorded first.
	if err := d.SetPullRequestClosed(ctx, card.ID, seen); err != nil {
		t.Fatal(err)
	}
	merged := seen.Add(time.Hour)
	if err := d.MarkPullRequestMerged(ctx, card.ID, "squash", merged); err != nil {
		t.Fatalf("MarkPullRequestMerged: %v", err)
	}
	want := read()
	if !want.Merged() || want.MergeCommit != "squash" || !want.MergedAt.Equal(merged) || want.Closed() {
		t.Errorf("merged, the record is %+v", want)
	}
	if err := d.MarkPullRequestMerged(ctx, card.ID, "another", merged.Add(time.Hour)); err != nil {
		t.Errorf("a merge recorded twice: %v", err)
	}
	if err := d.SetPullRequestClosed(ctx, card.ID, merged.Add(time.Hour)); err != nil {
		t.Errorf("a closing after the merge: %v", err)
	}
	if got := read(); got != want {
		t.Errorf("after the merge the record changed to %+v, want %+v", got, want)
	}

	// A card with no pull request has nothing to change.
	other := startCard(t, d, addTask(t, d, p.ID, "Another").ID)
	if err := d.MarkPullRequestMerged(ctx, other.ID, "squash", merged); !errors.Is(err, ErrNotFound) {
		t.Errorf("a merge of no pull request: %v, want ErrNotFound", err)
	}
	if err := d.SetPullRequestClosed(ctx, other.ID, seen); !errors.Is(err, ErrNotFound) {
		t.Errorf("a closing of no pull request: %v, want ErrNotFound", err)
	}
}

func TestASampleOfACardIsNoSampleOfTheProjectsBranch(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	card := startCard(t, d, addTask(t, d, p.ID, "Show the total").ID)
	other := startCard(t, d, addTask(t, d, p.ID, "Another").ID)

	ofBranch := sampleFor(t, d, p.ID, 0, "base", "digest", typed)
	ofBase := sampleFor(t, d, p.ID, card.ID, "base", "digest", typed.Add(time.Hour))
	ofHead := sampleFor(t, d, p.ID, card.ID, "head", "digest", typed.Add(2*time.Hour))
	older := sampleFor(t, d, p.ID, card.ID, "head", "other tools", typed.Add(3*time.Hour))

	// The history of the project holds only what was measured of its branch.
	if got, err := d.QualitySamples(ctx, p.ID, 10); err != nil || len(got) != 1 || got[0].ID != ofBranch.ID || got[0].CardID != 0 {
		t.Errorf("QualitySamples = %+v, %v, want only %+v", got, err, ofBranch)
	}
	if got, err := d.QualitySample(ctx, ofHead.ID); err != nil || got.ID != ofHead.ID || got.CardID != card.ID || got.Commit != "head" {
		t.Errorf("QualitySample = %+v, %v", got, err)
	}
	if _, err := d.QualitySample(ctx, older.ID+99); !errors.Is(err, ErrNotFound) {
		t.Errorf("a sample that does not exist: %v, want ErrNotFound", err)
	}

	// The sample of a commit is the last one the same tools took, for the
	// branch or for a card.
	if got, ok, err := d.SampleOfCommit(ctx, p.ID, "base", "digest"); err != nil || !ok || got.ID != ofBase.ID {
		t.Errorf("SampleOfCommit(base) = %+v, %v, %v, want sample %d", got, ok, err, ofBase.ID)
	}
	if got, ok, err := d.SampleOfCommit(ctx, p.ID, "head", "other tools"); err != nil || !ok || got.ID != older.ID {
		t.Errorf("SampleOfCommit(head, other tools) = %+v, %v, %v", got, ok, err)
	}
	for _, none := range [][2]string{{"base", "other tools"}, {"elsewhere", "digest"}} {
		if got, ok, err := d.SampleOfCommit(ctx, p.ID, none[0], none[1]); err != nil || ok {
			t.Errorf("SampleOfCommit(%s, %s) = %+v, %v, %v, want none", none[0], none[1], got, ok, err)
		}
	}
	// The sample of a card is one taken for that card.
	if got, ok, err := d.SampleOfCard(ctx, card.ID, "head", "digest"); err != nil || !ok || got.ID != ofHead.ID {
		t.Errorf("SampleOfCard(head) = %+v, %v, %v, want sample %d", got, ok, err, ofHead.ID)
	}
	if got, ok, err := d.SampleOfCard(ctx, other.ID, "head", "digest"); err != nil || ok {
		t.Errorf("the sample of another card = %+v, %v, %v, want none", got, ok, err)
	}

	// A card's samples and its pull request go with its task, and the
	// sample of the branch stays.
	if err := d.RecordPullRequest(ctx, PullRequest{
		CardID: card.ID, Number: 3, Base: "main", OpenedAt: typed, OpenedCommit: "head", ShownCommit: "head", ShownAt: typed, SampleID: ofHead.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM task WHERE id = ?`, card.TaskID); err != nil {
		t.Fatalf("delete the task of a card with a pull request: %v", err)
	}
	if _, ok, err := d.PullRequestOfCard(ctx, card.ID); err != nil || ok {
		t.Errorf("the pull request of a removed card is still there: %v, %v", ok, err)
	}
	if _, ok, _ := d.SampleOfCard(ctx, card.ID, "head", "digest"); ok {
		t.Error("the sample of a removed card is still there")
	}
	if got, ok, err := d.SampleOfCommit(ctx, p.ID, "base", "digest"); err != nil || !ok || got.ID != ofBranch.ID {
		t.Errorf("after the card went, SampleOfCommit(base) = %+v, %v, %v, want the sample of the branch", got, ok, err)
	}
	// And a project goes with all of it at once.
	sample := sampleFor(t, d, p.ID, other.ID, "head2", "digest", typed)
	if err := d.RecordPullRequest(ctx, PullRequest{
		CardID: other.ID, Number: 4, Base: "main", OpenedAt: typed, OpenedCommit: "head2", ShownCommit: "head2", ShownAt: typed, SampleID: sample.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM project WHERE id = ?`, p.ID); err != nil {
		t.Fatalf("delete a project that has a card with a pull request: %v", err)
	}
}

func TestADatabaseFromBeforePullRequestsKeepsItsSamples(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	ctx := context.Background()
	old, err := open(path, migrations[:8])
	if err != nil {
		t.Fatal(err)
	}
	p, err := old.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatal(err)
	}
	// As the program of that step stored a sample.
	if _, err := old.sql.ExecContext(ctx,
		`INSERT INTO quality_sample (project_id, commit_id, measured_at, tools, tests_passed, tests_failed, detail)
		 VALUES (?, 'c0ffee', ?, 'digest', 2, 1, '{}')`, p.ID, timeText(typed)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if version, err := d.SchemaVersion(); err != nil || version != len(migrations) {
		t.Errorf("the schema is at step %d, %v, want %d", version, err, len(migrations))
	}
	got, err := d.QualitySamples(ctx, p.ID, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("QualitySamples = %+v, %v, want the one sample", got, err)
	}
	if s := got[0]; s.CardID != 0 || s.Commit != "c0ffee" || s.TestsPassed != 2 || s.TestsFailed != 1 || !s.MeasuredAt.Equal(typed) {
		t.Errorf("the sample came through as %+v", s)
	}
}

func TestTheEndedCardsAreThoseOfClosedTasksWhosePullRequestWasMergedOrClosed(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	record := func(title, pr, closing string) Card {
		task := addTask(t, d, p.ID, title)
		card := startCard(t, d, task.ID)
		sample := sampleFor(t, d, p.ID, card.ID, "head-"+title, "digest", typed)
		number := int(card.ID) + 10
		if err := d.RecordPullRequest(ctx, PullRequest{CardID: card.ID, Number: number, Base: "main", OpenedAt: typed,
			OpenedCommit: "h", ShownCommit: "h", ShownAt: typed, SampleID: sample.ID}); err != nil {
			t.Fatal(err)
		}
		switch pr {
		case "merged":
			if err := d.MarkPullRequestMerged(ctx, card.ID, "merged", typed); err != nil {
				t.Fatal(err)
			}
		case "closed":
			if err := d.SetPullRequestClosed(ctx, card.ID, typed); err != nil {
				t.Fatal(err)
			}
		}
		if closing != "" {
			if err := d.CloseTask(ctx, task.ID, closing, typed); err != nil {
				t.Fatal(err)
			}
		}
		return card
	}
	done := record("Merged and done", "merged", "done")
	record("Merged, not closed yet", "merged", "")
	record("Open", "open", "")
	record("Open, and the task closed", "open", "dropped")
	dropped := record("Closed on GitHub and dropped", "closed", "dropped")
	record("Closed on GitHub, not ended yet", "closed", "")

	ended, err := d.EndedCards(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]EndedCard{
		done.TaskID:    {TaskID: done.TaskID, Pack: done.Pack, Number: int(done.ID) + 10, Merged: true},
		dropped.TaskID: {TaskID: dropped.TaskID, Pack: dropped.Pack, Number: int(dropped.ID) + 10, Closed: true},
	}
	if len(ended) != len(want) || ended[done.TaskID] != want[done.TaskID] || ended[dropped.TaskID] != want[dropped.TaskID] {
		t.Errorf("EndedCards = %+v, want %+v", ended, want)
	}
	if other, err := d.EndedCards(ctx, p.ID+1); err != nil || len(other) != 0 {
		t.Errorf("the ended cards of another project: %+v, %v", other, err)
	}
	// The cards of the open tasks with a pull request are in review, those
	// whose end was recorded and not finished too.
	review, err := d.CardsInReview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var tasks []int64
	for _, card := range review {
		tasks = append(tasks, card.TaskID)
	}
	if want := []int64{done.TaskID + 1, done.TaskID + 2, dropped.TaskID + 1}; !slices.Equal(tasks, want) {
		t.Errorf("the cards in review are of the tasks %v, want %v", tasks, want)
	}
}
