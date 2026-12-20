package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/status"
	"github.com/mika-rafie/alamino/internal/types"
)

// asPerson gives git the identity of the person, which the app makes its
// merge commits under, as git finds it in their configuration.
func asPerson(t *testing.T) {
	t.Helper()
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(key, "Person")
	}
	for _, key := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "person@example.invalid")
	}
}

// line is the state of each step of the line of a task, in order.
func (en *ending) line(taskID int64) string {
	en.t.Helper()
	task, err := en.c.Task(ctx, taskID)
	if err != nil {
		en.t.Fatal(err)
	}
	var states []string
	for _, step := range task.Status.Steps {
		states = append(states, string(step.State))
	}
	return strings.Join(states, " ")
}

// lineControl is the control of an action on the line of steps of the card
// of a task, which the board shows, and fails when the line has none.
func (en *ending) lineControl(taskID int64, action status.Action) status.Control {
	en.t.Helper()
	task, err := en.c.Task(ctx, taskID)
	if err != nil {
		en.t.Fatal(err)
	}
	for _, step := range task.Status.Steps {
		for _, control := range step.Controls {
			if control.Action == action {
				return control
			}
		}
	}
	en.t.Fatalf("the line of task %d has no control %s", taskID, action)
	return status.Control{}
}

// lineAt is the line of a card that stands at the step given, of steps in
// all.
func lineAt(steps, at int, mark status.StepState) string {
	var states []string
	for i := range steps {
		switch {
		case i < at:
			states = append(states, string(status.StepDone))
		case i == at:
			states = append(states, string(mark))
		default:
			states = append(states, string(status.StepNotReached))
		}
	}
	return strings.Join(states, " ")
}

// received is what a role of a card is given now, which its turn is given
// too.
func (en *ending) received(card db.Card, role string) handoff.Received {
	en.t.Helper()
	engine, err := en.c.Handoffs()
	if err != nil {
		en.t.Fatal(err)
	}
	seat, err := engine.SeatAt(ctx, en.c.home.CardDir(itoa(card.ID)), role)
	if err != nil {
		en.t.Fatal(err)
	}
	got, err := engine.Receive(ctx, seat)
	if err != nil {
		en.t.Fatalf("Receive(%s): %v", role, err)
	}
	return got
}

// downFrom takes a card down its pack from a role to its end, as fullyRun
// does: each role notes it ran again, and first is what the first of them
// commits besides. It returns the head the card ends at.
func (en *ending) downFrom(card db.Card, from string, first map[string]string) string {
	en.t.Helper()
	library, err := en.c.packs()
	if err != nil {
		en.t.Fatal(err)
	}
	p, _ := library.Pack(card.Pack)
	role, ok := p.Role(from)
	if !ok {
		en.t.Fatalf("the pack %s has no role %s", p.Name(), from)
	}
	for files := first; ; files = nil {
		next, more := p.Next(role.Name)
		to := next.Name
		if !more {
			to = p.Entry().Name
		}
		changes := map[string]string{"notes/" + role.Name + ".txt": role.Name + " ran again\n"}
		for file, text := range files {
			changes[file] = text
		}
		en.handOff(card, role.Name, to, func() { en.commit(card, changes) })
		if !more {
			break
		}
		role = next
	}
	return gittest.Run(en.t, en.c.home.CardDir(itoa(card.ID)), "rev-parse", "HEAD")
}

// relayOpen is a card of the relay pack whose pull request is open: the
// pack whose author, maker, is not its first role.
func relayOpen(t *testing.T) (*ending, Task, db.Card) {
	t.Helper()
	en := newEnding(t, checkable(printsEnv()))
	fixturePacks(t, en.c)
	task, card := en.started("Keep the total", "relay")
	en.fullyRun(card, nil)
	en.open(task.ID)
	return en, task, card
}

func TestASendBackPostsTheCommentAndTheCardGoesDownItsWholePackAgain(t *testing.T) {
	en, task, card := relayOpen(t)
	before := snapshot(t, en.checkout.Dir)
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	steps := len(p.Roles()) + 2
	// What a person types is text to everything it reaches: markup is not
	// read and a shell runs none of it.
	pwned := filepath.Join(t.TempDir(), "pwned")
	comment := "<b>Keep</b> the old endpoint for a release; $(touch " + pwned + ") `touch " + pwned + "` && echo 'x' | cat\n\n<script>alert(1)</script> as typed."

	back, err := en.c.SendBack(ctx, task.ID, comment)
	if err != nil || back.Undid != "" {
		t.Fatalf("SendBack = %+v, %v", back, err)
	}
	sent := back.PullRequest
	call, ok := en.fake.Last("pr", "comment")
	if !ok || call.Stdin != comment || slices.Contains(call.Args, comment) {
		t.Fatalf("gh pr comment was %+v, want the comment on its standard input as typed", call)
	}
	if got := en.fake.Forge().PR(1).Comments; !slices.Equal(got, []string{comment}) {
		t.Errorf("the pull request has the comments %q", got)
	}
	if sent.Status.State != status.PullRequestOpen || sent.Number != 1 {
		t.Errorf("after the send back the pull request is %+v", sent)
	}
	// Every role step and the pull request step are open again, and the
	// first role has the card.
	if got, want := en.line(task.ID), lineAt(steps, 0, status.StepCurrent); got != want {
		t.Errorf("the line is %q, want %q", got, want)
	}
	for _, action := range []status.Action{status.Approve, status.SendBack, status.UpdateFromBase, status.OpenPullRequest} {
		if control, _ := en.pullRequest(task.ID).Status.Control(action); control.Enabled {
			t.Errorf("%s is enabled while the card goes down its pack again", action)
		}
	}
	_, err = en.approve(task.ID)
	refusedFor(t, err, status.Approve, "A role of this card has it again")
	_, err = en.c.SendBack(ctx, task.ID, "Again.")
	refusedFor(t, err, status.SendBack, "A role of this card has it now")

	// The first role is given the comment, which its turn holds as data.
	got := en.received(card, p.Entry().Name)
	if len(got.Items) != 1 || got.Items[0].Return == nil || got.Items[0].Return.Comment != comment ||
		!strings.Contains(got.Items[0].Payload, comment) {
		t.Fatalf("the first role is given %+v", got)
	}
	read, err := en.c.cardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	prompt, _, err := en.c.promptOf(ctx, p, read, stepOf(read, false), got, types.AgentClaude)
	if err != nil {
		t.Fatalf("promptOf: %v", err)
	}
	if _, data, ok := strings.Cut(prompt, ": the operator's comment -----\n"); !ok || !strings.HasPrefix(data, comment+"\n----- END DATA ") {
		t.Errorf("the turn of the first role does not hold the comment as data:\n%s", prompt)
	}

	head := en.downFrom(card, p.Entry().Name, map[string]string{"api/app/old.py": "kept = True\n"})
	if head == sent.Shown {
		t.Fatal("the card went down its pack again with no commit")
	}
	// The card went down its pack again, and its pull request does not show
	// its head yet: it waits for Open to bring it up to date, and Approve
	// waits for that.
	if got, want := en.line(task.ID), lineAt(steps, steps-2, status.StepWaiting); got != want {
		t.Errorf("once fully run again the line is %q, want %q", got, want)
	}
	pending := en.show(task.ID)
	if approve, _ := pending.Status.Control(status.Approve); approve.Enabled || !strings.Contains(approve.Reason, "does not show yet") {
		t.Errorf("before the pull request is brought up to date Approve is %+v", approve)
	}
	open, _ := pending.Status.Control(status.OpenPullRequest)
	if !open.Enabled || open.Label != "Update the pull request" {
		t.Fatalf("Open is %+v", open)
	}
	_, err = en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: pending.Shown, Subject: pending.Subject})
	refusedFor(t, err, status.Approve, "does not show yet")

	updated := en.open(task.ID)
	if updated.Number != 1 || updated.Shown != head || updated.TestRun == nil || updated.TestRun.Commit != head {
		t.Fatalf("the pull request brought up to date is %+v", updated)
	}
	if creates := countCalls(en, "pr", "create"); creates != 1 {
		t.Errorf("gh pr create ran %d times, want once", creates)
	}
	// The text of the pull request is of the head it shows now.
	body := en.fake.Forge().PR(1).Body
	if !strings.Contains(body, "the final commit, `"+head[:12]+"`") || !strings.Contains(body, "api/app/old.py") {
		t.Errorf("the text of the pull request brought up to date is not of %s:\n%s", head, body)
	}
	if call, ok := en.fake.Last("pr", "edit"); !ok || call.Stdin != body || slices.Contains(call.Args, body) {
		t.Errorf("gh pr edit was %+v, want the text on its standard input", call)
	}
	if got := en.origin.Git("rev-parse", "refs/heads/"+card.Branch); got != head {
		t.Errorf("GitHub has the branch at %s, want %s", got, head)
	}
	shown := en.show(task.ID)
	if approve, _ := shown.Status.Control(status.Approve); !approve.Enabled || shown.GitHub.Head != head {
		t.Errorf("once brought up to date Approve is %+v and GitHub shows %s", approve, shown.GitHub.Head)
	}
	if got, want := en.line(task.ID), lineAt(steps, steps-1, status.StepWaiting); got != want {
		t.Errorf("once brought up to date the line is %q, want %q", got, want)
	}
	if _, err := os.Stat(pwned); !os.IsNotExist(err) {
		t.Error("something ran a command of the comment")
	}
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

func countCalls(en *ending, words ...string) int {
	n := 0
	for _, call := range en.fake.Calls() {
		if len(call.Args) >= len(words) && slices.Equal(call.Args[:len(words)], words) {
			n++
		}
	}
	return n
}

func TestAnUpdateWithACleanMergeIsTestedPushedAndShownByThePullRequest(t *testing.T) {
	asPerson(t)
	en, task, head := approvable(t, checkable(printsEnv()))
	before := snapshot(t, en.checkout.Dir)
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}

	// The default branch is the card's base already.
	done, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err != nil || !done.UpToDate || done.Made != "" || done.PullRequest.Shown != head {
		t.Fatalf("UpdateFromBase of a card up to date = %+v, %v", done, err)
	}

	en.origin.Write("docs/later.md", "# Later\n")
	merged := en.origin.Commit("a change on main")
	done, err = en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err != nil {
		t.Fatalf("UpdateFromBase: %v", err)
	}
	if done.UpToDate || done.Merged != merged || done.Made == "" || len(done.Conflicts) != 0 || done.Role != "" {
		t.Fatalf("UpdateFromBase = %+v", done)
	}
	pr := done.PullRequest
	if pr.Shown != done.Made || pr.TestRun == nil || pr.TestRun.Commit != done.Made || pr.Status.State != status.PullRequestOpen {
		t.Errorf("the pull request after the update is %+v", pr)
	}
	if got := en.origin.Git("rev-parse", "refs/heads/"+card.Branch); got != done.Made {
		t.Errorf("GitHub has the branch at %s, want the merge %s", got, done.Made)
	}
	if parents := en.origin.Git("log", "-1", "--format=%P", done.Made); parents != head+" "+merged {
		t.Errorf("the merge has the parents %q", parents)
	}
	// The text is of the merge, and counts the card's work from the commit
	// of main it merged: what main brought in is not the card's.
	body := en.fake.Forge().PR(1).Body
	if !strings.Contains(body, "the final commit, `"+done.Made[:12]+"`") || !strings.Contains(body, "last updated from") || strings.Contains(body, "docs/later.md") {
		t.Errorf("the text of the updated pull request:\n%s", body)
	}
	worktree := en.c.home.CardDir(itoa(card.ID))
	if got := gittest.Run(t, worktree, "rev-parse", "HEAD"); got != done.Made {
		t.Errorf("the worktree is at %s", got)
	}
	shown := en.show(task.ID)
	if approve, _ := shown.Status.Control(status.Approve); !approve.Enabled || shown.GitHub.Head != done.Made {
		t.Errorf("after the update Approve is %+v and GitHub shows %s", approve, shown.GitHub.Head)
	}
	if work, err := en.c.cardEnd(ctx, task.ID); err != nil || !work.work.FullyRun {
		t.Errorf("after a clean update the card is not fully run: %v", err)
	}
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

func TestAConflictingUpdateGivesTheConflictToTheAuthorAndReopensTheStepsFromIt(t *testing.T) {
	asPerson(t)
	en, task, card := relayOpen(t)
	before := snapshot(t, en.checkout.Dir)
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	author := p.Author().Name
	at := slices.Index(p.RoleNames(), author)
	if at <= 0 {
		t.Fatalf("the author of %s is its first role", p.Name())
	}
	steps := len(p.Roles()) + 2
	shownBefore := en.pullRequest(task.ID).Shown

	en.origin.Write("api/app/main.py", "# rewritten on main\n")
	merged := en.origin.Commit("a change on main the card changed too")
	done, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err != nil {
		t.Fatalf("UpdateFromBase: %v", err)
	}
	if done.Merged != merged || done.Made != "" || !slices.Equal(done.Conflicts, []string{"api/app/main.py"}) || done.Role != author {
		t.Fatalf("UpdateFromBase = %+v", done)
	}
	// Nothing was pushed, and the conflict waits in the worktree.
	if got := en.origin.Git("rev-parse", "refs/heads/"+card.Branch); got != shownBefore {
		t.Errorf("GitHub has the branch at %s", got)
	}
	worktree := en.c.home.CardDir(itoa(card.ID))
	if merging, err := en.c.cloneOf(1).Merging(ctx, worktree); err != nil || !merging {
		t.Errorf("no merge is in progress in the worktree: %v", err)
	}
	// The steps before the author stay done, and those from it on are open
	// again with the pull request step.
	if got, want := en.line(task.ID), lineAt(steps, at, status.StepCurrent); got != want {
		t.Errorf("the line is %q, want %q", got, want)
	}
	for _, action := range []status.Action{status.SendBack, status.UpdateFromBase, status.Approve} {
		if control, _ := en.pullRequest(task.ID).Status.Control(action); control.Enabled {
			t.Errorf("%s is enabled while the author has the conflict", action)
		}
	}
	got := en.received(card, author)
	if len(got.Items) != 1 || got.Items[0].Return == nil || got.Items[0].Return.Merged != merged || !strings.Contains(got.Items[0].Payload, merged) {
		t.Fatalf("the author is given %+v", got)
	}

	// The author resolves the conflict, and the card goes down the pack
	// from it.
	head := en.downFrom(card, author, map[string]string{"api/app/main.py": "# rewritten on main, and kept by the card\n"})
	if parents := gittest.Run(t, worktree, "rev-list", "--parents", "-n", "1", "HEAD~"+itoa(int64(len(p.Roles())-at-1))); !strings.Contains(parents, merged) {
		t.Errorf("the author's commit is not the merge of %s: %s", merged, parents)
	}
	if got, want := en.line(task.ID), lineAt(steps, steps-2, status.StepWaiting); got != want {
		t.Errorf("once fully run again the line is %q, want %q", got, want)
	}
	updated := en.open(task.ID)
	if updated.Shown != head {
		t.Fatalf("the pull request brought up to date is %+v", updated)
	}
	if approve, _ := en.show(task.ID).Status.Control(status.Approve); !approve.Enabled {
		t.Errorf("once brought up to date Approve is %+v", approve)
	}
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

func TestAReturnIsRefusedWhileAnotherProgramUpdatesThePullRequest(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Another program brings the pull request up to date, and holds it.
	unlock, err := en.c.lockPullRequest(ctx, card.ID, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	pr := en.pullRequest(task.ID)
	for _, action := range []status.Action{status.SendBack, status.UpdateFromBase, status.Approve} {
		if control, _ := pr.Status.Control(action); control.Enabled || !strings.Contains(control.Reason, "by an alamino program") {
			t.Errorf("while another program updates it %s is %+v", action, control)
		}
	}
	_, err = en.c.SendBack(ctx, task.ID, "Not now.")
	refusedFor(t, err, status.SendBack, "by an alamino program")
	_, err = en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	refusedFor(t, err, status.UpdateFromBase, "by an alamino program")
	if _, ok := en.fake.Last("pr", "comment"); ok {
		t.Error("a refused send back reached gh pr comment")
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if control, _ := en.pullRequest(task.ID).Status.Control(status.SendBack); !control.Enabled {
		t.Errorf("once the other program ended Send back is %+v", control)
	}
}
