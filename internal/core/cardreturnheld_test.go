package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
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

// A file a role left in the worktree that git neither tracks nor ignores
// does not hold an update back, unless the default branch has a file there
// that the merge would write over. A change to a tracked file that no role
// committed holds it back, and the status says so before anything is
// fetched.
func TestWhatTheWorktreeHoldsDisablesUpdateFromBaseWithItsReason(t *testing.T) {
	asPerson(t)
	en, task, card := relayOpen(t)
	worktree := en.c.home.CardDir(itoa(card.ID))
	write := func(file, text string) {
		t.Helper()
		full := filepath.Join(worktree, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	updateIs := func(enabled bool, reason string) {
		t.Helper()
		update, _ := en.pullRequest(task.ID).Status.Control(status.UpdateFromBase)
		if update.Enabled != enabled || !strings.Contains(update.Reason, reason) {
			t.Errorf("Update from base is %+v, want enabled %v for %q", update, enabled, reason)
		}
		// The line, which the board reads on every change, does not look in
		// the worktree: its Update from base is checked when it is pressed.
		if line := en.lineControl(task.ID, status.UpdateFromBase); !line.Enabled {
			t.Errorf("the line has %+v, from what only the worktree holds", line)
		}
	}

	// A report a role's test run left.
	write("coverage.xml", "<coverage/>\n")
	updateIs(true, "")

	// The default branch adds a file where the worktree holds one no role
	// committed: the merge would write over it, so nothing is merged.
	write("docs/later.md", "# Kept by a role\n")
	en.origin.Write("docs/later.md", "# Later\n")
	merged := en.origin.Commit("a change on main")
	shown := en.pullRequest(task.ID).Shown
	_, err := en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	if err == nil || !strings.Contains(err.Error(), "docs/later.md") || !strings.Contains(err.Error(), "send the card back") {
		t.Fatalf("UpdateFromBase over an untracked file = %v", err)
	}
	if work, err := en.c.cardEnd(ctx, task.ID); err != nil || work.work.Head != shown || work.work.Base() != card.BaseCommit {
		t.Fatalf("the refused update moved the card: %v", err)
	}
	if err := os.Remove(filepath.Join(worktree, "docs", "later.md")); err != nil {
		t.Fatal(err)
	}

	// A change to a tracked file that no role committed.
	write("api/app/main.py", "# changed and not committed\n")
	updateIs(false, "holds a change to api/app/main.py that no role committed")
	_, err = en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	refusedFor(t, err, status.UpdateFromBase, "api/app/main.py")
	gittest.Run(t, worktree, "checkout", "--", "api/app/main.py")

	done, err := en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	if err != nil || done.Merged != merged || done.Made == "" || done.PullRequest.Shown != done.Made {
		t.Fatalf("UpdateFromBase with a stray report = %+v, %v", done, err)
	}
	if got, err := os.ReadFile(filepath.Join(worktree, "coverage.xml")); err != nil || string(got) != "<coverage/>\n" {
		t.Errorf("the update did not leave the stray report as it was: %q, %v", got, err)
	}
}

// The recipe came to copy a file the card's branch holds after its pull
// request was opened. A merge of the default branch would push it, so the
// update is refused before anything is merged or recorded, and the card is
// left as it was.
func TestAnUpdateThatWouldPushACopiedFileIsRefusedBeforeItIsRecorded(t *testing.T) {
	asPerson(t)
	en, task, head := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	held := "notes/" + p.Entry().Name + ".txt"
	r := checkable(printsEnv())
	r.Copy = append(r.Copy, held)
	set, err := en.c.SetRecipe(ctx, "shop", r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := en.c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	en.origin.Write("docs/later.md", "# Later\n")
	en.origin.Commit("a change on main")

	pr := en.pullRequest(task.ID)
	update, _ := pr.Status.Control(status.UpdateFromBase)
	if update.Enabled || !strings.Contains(update.Reason, held) {
		t.Errorf("Update from base is %+v, want it disabled for %s", update, held)
	}
	// The line of the card, which the board shows, says the same.
	if line := en.lineControl(task.ID, status.UpdateFromBase); line != update {
		t.Errorf("the line has Update from base %+v, and the pull request %+v", line, update)
	}
	_, err = en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	refusedFor(t, err, status.UpdateFromBase, held+", a file the recipe copies")
	work, err := en.c.cardEnd(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if work.work.Head != head || len(work.work.Records.Returns) != 0 {
		t.Errorf("the refused update moved the card to %s or recorded %+v", work.work.Head, work.work.Records.Returns)
	}
	if got := gittest.Run(t, en.c.home.CardDir(itoa(card.ID)), "rev-parse", "HEAD"); got != head {
		t.Errorf("the worktree moved to %s", got)
	}
	if approve, _ := en.show(task.ID).Status.Control(status.Approve); !approve.Enabled {
		t.Errorf("after the refused update Approve is %+v", approve)
	}
}

// The default branch changing a file the recipe copies is not the card
// adding it: the pull request does not show it, and the push sends no
// commit GitHub does not have. A default branch that tracks the file breaks
// the recipe, which copies only files git does not track, so the update is
// refused before anything is merged until the recipe no longer copies it,
// and then it goes through.
func TestAnUpdateBringsInADefaultBranchThatChangedACopiedFile(t *testing.T) {
	asPerson(t)
	en, task, head := approvable(t, checkable(printsEnv()))
	en.origin.Write("api/.env", "KEY=committed-on-main\n")
	en.origin.Git("add", "--force", "api/.env")
	merged := en.origin.Commit("main tracks the file the recipe copies")

	_, err := en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	if err == nil || !strings.Contains(err.Error(), "has api/.env, a file the recipe copies") || !strings.Contains(err.Error(), "nothing was merged") {
		t.Fatalf("UpdateFromBase onto a tracked copied file = %v", err)
	}
	if work, err := en.c.cardEnd(ctx, task.ID); err != nil || work.work.Head != head || len(work.work.Records.Returns) != 0 {
		t.Fatalf("the refused update moved the card: %v", err)
	}

	r := checkable(printsEnv())
	r.Copy = nil
	set, err := en.c.SetRecipe(ctx, "shop", r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := en.c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	done, err := en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	if err != nil || done.Merged != merged || done.Made == "" || done.PullRequest.Shown != done.Made {
		t.Fatalf("UpdateFromBase = %+v, %v", done, err)
	}
	if approve, _ := en.show(task.ID).Status.Control(status.Approve); !approve.Enabled {
		t.Errorf("after the update Approve is %+v", approve)
	}
}

// strayMerge leaves a merge of the default branch in progress in the
// worktree of a card with nothing recorded of it, as a conflicting update
// stopped between its merge and its record leaves it, and returns the
// commit it merges.
func strayMerge(en *ending, card db.Card) string {
	en.t.Helper()
	en.origin.Write("api/app/main.py", "# rewritten on main\n")
	en.origin.Commit("a change on main the card changed too")
	repo := en.c.cloneOf(1)
	merged, err := repo.Fetch(ctx, "main")
	if err != nil {
		en.t.Fatal(err)
	}
	if conflicts, err := repo.MergeInto(ctx, en.c.home.CardDir(itoa(card.ID)), merged, "Merge main"); err != nil || len(conflicts) == 0 {
		en.t.Fatalf("MergeInto = %q, %v", conflicts, err)
	}
	return merged
}

func TestAnUpdateUndoesAMergeAStoppedUpdateLeftAndSaysSo(t *testing.T) {
	asPerson(t)
	en, task, card := relayOpen(t)
	merged := strayMerge(en, card)
	for _, action := range []status.Action{status.UpdateFromBase, status.SendBack} {
		if control, _ := en.show(task.ID).Status.Control(action); !control.Enabled {
			t.Errorf("with a merge nothing recorded %s is %+v", action, control)
		}
	}

	done, err := en.c.UpdateFromBase(ctx, task.ID, MeasureOptions{})
	if err != nil {
		t.Fatalf("UpdateFromBase: %v", err)
	}
	if !strings.Contains(done.Undid, "merge of "+merged[:12]) || !strings.Contains(done.Undid, "undone") {
		t.Errorf("the update says it undid %q", done.Undid)
	}
	// The update merged again, and recorded the conflict this time.
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	if done.Merged != merged || done.Role != p.Author().Name || len(done.Conflicts) == 0 {
		t.Fatalf("UpdateFromBase = %+v", done)
	}
	work, err := en.c.cardEnd(ctx, task.ID)
	if err != nil || len(work.work.Records.Returns) != 1 || !work.facts.Merging {
		t.Fatalf("after the update the card is %+v, %v", work.facts, err)
	}
}

func TestASendBackUndoesAMergeAStoppedUpdateLeftAndSaysSo(t *testing.T) {
	asPerson(t)
	en, task, card := relayOpen(t)
	merged := strayMerge(en, card)

	sent, err := en.c.SendBack(ctx, task.ID, "Keep the old endpoint.")
	if err != nil {
		t.Fatalf("SendBack: %v", err)
	}
	if !strings.Contains(sent.Undid, "merge of "+merged[:12]) {
		t.Errorf("the send back says it undid %q", sent.Undid)
	}
	if merging, err := en.c.cloneOf(1).Merging(ctx, en.c.home.CardDir(itoa(card.ID))); err != nil || merging {
		t.Errorf("the first role is given a worktree with a merge in progress: %v", err)
	}
}

// gh posted the comment of a send back and answered with something that is
// not its address. The card is not sent back, the error says gh did not
// confirm the comment, and the send back tried again does not post it a
// second time.
func TestACommentGhDidNotConfirmIsNotPostedTwice(t *testing.T) {
	en, task, card := relayOpen(t)
	en.fake.Change(func(f *fakegh.Forge) { f.Prints = map[string]string{"pr comment": "Posted."} })
	comment := "Keep the old endpoint."
	_, err := en.c.SendBack(ctx, task.ID, comment)
	if err == nil || !strings.Contains(err.Error(), "gh did not confirm the comment on pull request #1") || strings.Contains(err.Error(), "was not posted") {
		t.Fatalf("SendBack with an answer that is not an address = %v", err)
	}
	if work, err := en.c.cardEnd(ctx, task.ID); err != nil || len(work.work.Records.Returns) != 0 {
		t.Fatalf("the card was sent back: %v", err)
	}

	en.fake.Change(func(f *fakegh.Forge) { f.Prints = nil })
	again, err := en.c.SendBack(ctx, task.ID, comment)
	if err != nil {
		t.Fatalf("SendBack again: %v", err)
	}
	if got := en.fake.Forge().PR(1).Comments; !slices.Equal(got, []string{comment}) {
		t.Errorf("the pull request has the comments %q, want the comment once", got)
	}
	if !again.FoundPosted {
		t.Error("the send back tried again does not say it found the comment posted")
	}
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	if got := en.received(card, p.Entry().Name); len(got.Items) != 1 || got.Items[0].Return == nil || got.Items[0].Return.Comment != comment {
		t.Fatalf("the first role is given %+v", got)
	}

	// The same comment, once the card went down its pack again, is a send
	// back of its own, and is posted.
	en.downFrom(card, p.Entry().Name, nil)
	if _, err := en.c.SendBack(ctx, task.ID, comment); err != nil {
		t.Fatalf("SendBack once more: %v", err)
	}
	if got := en.fake.Forge().PR(1).Comments; !slices.Equal(got, []string{comment, comment}) {
		t.Errorf("the pull request has the comments %q, want the comment twice", got)
	}
}

// The person wrote the same text on the pull request themselves, before
// any try of the send back: only a comment of that text more than the
// first try of this send back found is taken for its own, so the comment is
// posted.
func TestACommentThePersonWroteThemselvesDoesNotStandForTheSendBack(t *testing.T) {
	en, task, _ := relayOpen(t)
	comment := "Keep the old endpoint."
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).Comments = []string{comment} })
	sent, err := en.c.SendBack(ctx, task.ID, comment)
	if err != nil {
		t.Fatalf("SendBack: %v", err)
	}
	if got := en.fake.Forge().PR(1).Comments; !slices.Equal(got, []string{comment, comment}) {
		t.Errorf("the pull request has the comments %q, want the person's and the send back's", got)
	}
	if sent.FoundPosted {
		t.Error("the send back says it found its comment posted, from a comment the person wrote")
	}
}
