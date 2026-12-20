package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/status"
)

// asPerson gives git the identity of the person, which the app makes the
// merge commit of an update under, as git finds it in their configuration.
func asPerson(t *testing.T) {
	t.Helper()
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(key, "Person")
	}
	for _, key := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "person@example.invalid")
	}
}

// kindsOf is the kind of each step told from the one given on, and whether
// each was of an update from base.
func kindsOf(steps []OpenStep, from int) string {
	var kinds []string
	for _, step := range steps[from:] {
		line := step.Kind
		if step.FromBase {
			line += " (update)"
		}
		if step.Kind == StepEnded && step.Error != "" {
			line += " with an error"
		}
		kinds = append(kinds, line)
	}
	return strings.Join(kinds, ", ")
}

// The window sends the card of an open pull request back with the person's
// comment and updates it from its base as the command does, because both
// call the same functions. The comment reaches gh as typed, on its standard
// input; an empty one is refused by the core; a comment gh did not confirm
// is found posted the next time and not posted again. Each update is told to
// the page as an opening is, marked as an update, and answers with what it
// did. The core refuses what the status disables, and tells the page
// nothing then.
func TestTheWindowSendsBackAndUpdatesTheCardAsTheCommandDoes(t *testing.T) {
	useHome(t)
	asPerson(t)
	told := newTold(func(OpenStep) bool { return false })
	service, c, fake, origin := startedShopOn(t, "echo installed> made.txt", told.tell)
	ctx := context.Background()
	card, err := c.Task(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	dir := card.Card.Worktree

	refusedFor(t, "Send back with no pull request", func() error { _, err := service.SendBack(ctx, 1, "Keep it."); return err }(),
		status.SendBack, "This card has no pull request.")
	refusedFor(t, "Update from base with no pull request", func() error { _, err := service.UpdateFromBase(ctx, 1); return err }(),
		status.UpdateFromBase, "This card has no pull request.")
	if len(told.all()) != 0 {
		t.Errorf("a refused update told the page %s", kindsOf(told.all(), 0))
	}

	downThePack(t, c, dir)
	if _, err := service.OpenPullRequest(ctx, 1); err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}

	// A comment that says nothing is refused by the core, before anything
	// reaches gh.
	if _, err := service.SendBack(ctx, 1, "  \n\t"); err == nil || !strings.Contains(err.Error(), "the comment is empty") {
		t.Errorf("an empty comment was answered %v, want it refused as the core refuses it", err)
	}
	if _, commented := fake.Last("pr", "comment"); commented {
		t.Fatal("an empty comment reached gh")
	}

	// What the person types reaches gh as typed, and nothing runs it.
	pwned := filepath.Join(t.TempDir(), "pwned")
	comment := "<b>Keep</b> the old endpoint; $(touch " + pwned + ") `touch " + pwned + "`\n\n<script>alert(1)</script> as typed."
	fake.Change(func(f *fakegh.Forge) { f.Prints = map[string]string{"pr comment": "Posted."} })
	if _, err := service.SendBack(ctx, 1, comment); err == nil || !strings.Contains(err.Error(), "gh did not confirm the comment") {
		t.Fatalf("a send back gh did not confirm answered %v", err)
	}
	fake.Change(func(f *fakegh.Forge) { f.Prints = nil })
	sent, err := service.SendBack(ctx, 1, comment)
	if err != nil {
		t.Fatalf("SendBack: %v", err)
	}
	if !sent.FoundPosted || sent.Undid != "" || sent.PullRequest.Number != 1 {
		t.Errorf("the send back tried again is %+v, want the comment found posted", sent)
	}
	call, _ := fake.Last("pr", "comment")
	if call.Stdin != comment || slices.Contains(call.Args, comment) {
		t.Errorf("gh pr comment was %+v, want the comment on its standard input as typed", call)
	}
	if got := fake.Forge().PR(1).Comments; !slices.Equal(got, []string{comment}) {
		t.Errorf("the pull request has the comments %q, want the comment once", got)
	}
	if _, err := os.Stat(pwned); !errors.Is(err, os.ErrNotExist) {
		t.Error("something ran a command of the comment")
	}
	const hasIt = "A role of this card has it now"
	for _, action := range []status.Action{status.SendBack, status.UpdateFromBase} {
		if control, _ := sent.PullRequest.Status.Control(action); control.Enabled || !strings.Contains(control.Reason, hasIt) {
			t.Errorf("after the send back %s is %+v, want it disabled because %q", action, control, hasIt)
		}
	}
	refusedFor(t, "a second send back", func() error { _, err := service.SendBack(ctx, 1, "Again."); return err }(),
		status.SendBack, hasIt)
	from := len(told.all())
	refusedFor(t, "an update while a role has the card", func() error { _, err := service.UpdateFromBase(ctx, 1); return err }(),
		status.UpdateFromBase, hasIt)
	if len(told.all()) != from {
		t.Errorf("a refused update told the page %s", kindsOf(told.all(), from))
	}

	// The card goes down its pack again, and Open brings the pull request up
	// to date.
	downThePackPrinting(t, c, dir, "2")
	if _, err := service.OpenPullRequest(ctx, 1); err != nil {
		t.Fatalf("OpenPullRequest bringing the pull request up to date: %v", err)
	}

	// The default branch has nothing the card does not: nothing is merged.
	from = len(told.all())
	done, err := service.UpdateFromBase(ctx, 1)
	if err != nil {
		t.Fatalf("UpdateFromBase: %v", err)
	}
	if !done.UpToDate || done.BroughtUpToDate || done.Made != "" || done.Conflicts == nil {
		t.Errorf("an update with nothing to merge is %+v", done)
	}
	if got, want := kindsOf(told.all(), from), "begun (update), ended (update)"; got != want {
		t.Errorf("an update with nothing to merge was told %q, want %q", got, want)
	}
	if text, _ := json.Marshal(done); !strings.Contains(string(text), `"conflicts":[]`) {
		t.Errorf("an update is written as %s, with a list of conflicts the page cannot loop over", text)
	}

	// The default branch moves on: a clean merge is tested, pushed and shown.
	origin.Write("docs/later.md", "# Later\n")
	merged := origin.Commit("a change on main")
	from = len(told.all())
	done, err = service.UpdateFromBase(ctx, 1)
	if err != nil {
		t.Fatalf("UpdateFromBase: %v", err)
	}
	if done.UpToDate || done.Merged != merged || done.Made == "" || len(done.Conflicts) != 0 || done.PullRequest.Shown != done.Made {
		t.Fatalf("a clean update is %+v", done)
	}
	steps := told.all()[from:]
	if len(steps) < 4 || steps[0].Kind != OpenBegun || steps[1].Kind != StepStarted || steps[1].Commit != done.Made ||
		steps[len(steps)-2].Kind != OpenPushing || steps[len(steps)-2].Branch != card.Card.Branch ||
		steps[len(steps)-1].Kind != StepEnded || steps[len(steps)-1].Error != "" {
		t.Errorf("a clean update was told %s, want it to begin, measure the merge, push and end", kindsOf(steps, 0))
	}
	for _, step := range steps {
		if !step.FromBase || step.Task != 1 {
			t.Errorf("a step of the update was told %+v, want it of task 1 and marked as an update", step)
		}
	}
	if got := origin.Git("rev-parse", "refs/heads/"+card.Card.Branch); got != done.Made {
		t.Errorf("GitHub has the branch at %s, want the merge %s", got, done.Made)
	}
	shown, err := service.ShowPullRequest(ctx, 1)
	if err != nil {
		t.Fatalf("ShowPullRequest: %v", err)
	}
	sameAsPrinted(t, "the updated pull request", shown, command(t, "pr", "show", "1", "--json"))
	if approve, _ := shown.Status.Control(status.Approve); !approve.Enabled || shown.GitHub.Head != done.Made {
		t.Errorf("after the update Approve is %+v and GitHub shows %s", approve, shown.GitHub.Head)
	}
}

// The window stops the update it started, as Ctrl-C stops the command: the
// status says this program updates the card, with its stop labelled for it,
// and a stop while the merge is measured pushes nothing, leaves no working
// tree, and says what was merged.
func TestTheWindowStopsTheUpdateItStarted(t *testing.T) {
	useHome(t)
	asPerson(t)
	told := newTold(func(s OpenStep) bool { return s.FromBase && s.Kind == StepRunning })
	service, c, _, origin := startedShopOn(t, "echo installed> made.txt", told.tell)
	ctx := context.Background()
	card, err := c.Task(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	downThePack(t, c, card.Card.Worktree)
	opened, err := service.OpenPullRequest(ctx, 1)
	if err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}
	confirmRecipe(t, waits(), printsTheSecret(), marked)
	origin.Write("docs/later.md", "# Later\n")
	origin.Commit("a change on main")

	ended := make(chan error, 1)
	go func() {
		_, err := service.UpdateFromBase(ctx, 1)
		ended <- err
	}()
	told.waitRunning(t)
	running, err := service.ShowPullRequest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	stop, _ := running.Status.Control(status.StopOpening)
	if !running.Status.Opening || !running.Status.FromBase || !stop.Enabled || stop.Label != "Stop the update" {
		t.Fatalf("the pull request while the window updates its card is %+v, want Stop the update enabled", running.Status)
	}
	stopped, err := service.StopOpening(ctx, 1)
	if err != nil {
		t.Fatalf("StopOpening: %v", err)
	}
	if err := <-ended; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "merged as") {
		t.Errorf("the update ended with %v, want the stop and what was merged", err)
	}
	if open, _ := stopped.Status.Control(status.OpenPullRequest); stopped.Status.Opening || !open.Enabled || open.Label != "Update the pull request" {
		t.Errorf("the pull request after the stop is %+v, want Update the pull request enabled", stopped.Status)
	}
	if _, err := os.Stat(home(t).MeasureDir("1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working tree of the measurement is still there: %v", err)
	}
	all := told.all()
	if last := all[len(all)-1]; last.Kind != StepEnded || !last.FromBase || !strings.Contains(last.Error, "was stopped") {
		t.Errorf("the page was last told %+v, want the end of the update and that it was stopped", last)
	}
	if got := origin.Git("rev-parse", "refs/heads/"+card.Card.Branch); got != opened.Shown {
		t.Errorf("a stopped update pushed %s over %s", got, opened.Shown)
	}
	if worktree := gittest.Run(t, card.Card.Worktree, "rev-parse", "HEAD"); worktree == opened.Shown {
		t.Error("the merge of the stopped update is not the card's")
	}
}

// A send back is not cut by the page going away, as an update or an opening
// is not: a comment posted with its card not sent back would be said on the
// pull request and done nowhere.
func TestASendBackIsNotCutByThePageGoingAway(t *testing.T) {
	useHome(t)
	service, c, fake := startedShop(t, "echo installed> made.txt", nil)
	ctx := context.Background()
	card, err := c.Task(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	downThePack(t, c, card.Card.Worktree)
	if _, err := service.OpenPullRequest(ctx, 1); err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}

	gone, cancel := context.WithCancel(ctx)
	cancel()
	sent, err := service.SendBack(gone, 1, "Keep the old endpoint.")
	if err != nil {
		t.Fatalf("SendBack with the page gone: %v", err)
	}
	if got := fake.Forge().PR(1).Comments; !slices.Equal(got, []string{"Keep the old endpoint."}) {
		t.Errorf("the pull request has the comments %q, want the comment once", got)
	}
	if control, _ := sent.PullRequest.Status.Control(status.SendBack); control.Enabled {
		t.Errorf("after the send back Send back is %+v, want it disabled while a role has the card", control)
	}
}
