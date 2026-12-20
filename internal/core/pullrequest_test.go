package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/clone"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/filelock"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/qualitytools/toolstest"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/status"
)

// ending is a core with the shop registered and its recipe confirmed, and
// the fake gh answering for the shop's repository from the repository that
// stands in for it on GitHub, so what the app pushes is on GitHub at once.
type ending struct {
	t        *testing.T
	c        *Core
	checkout *gittest.Repo
	// origin is the repository on GitHub.
	origin *gittest.Repo
	fake   *fakegh.Fake
}

func newEnding(t *testing.T, r recipe.Recipe) *ending {
	t.Helper()
	c, _ := newCore(t)
	checkout, origin := confirmed(t, c, r)
	fake := fakegh.Install(t, "github.com", "acme/shop")
	fake.Over(origin.Dir)
	return &ending{t: t, c: c, checkout: checkout, origin: origin, fake: fake}
}

// roleIdentity is who makes a commit of a role.
var roleIdentity = []string{"-c", "user.name=Role", "-c", "user.email=role@example.invalid"}

// started starts a card of a new task with a pack.
func (en *ending) started(title, packName string) (Task, db.Card) {
	en.t.Helper()
	task, err := en.c.AddTask(ctx, NewTask{Project: "shop", Title: title, Body: "The body of " + title + "."})
	if err != nil {
		en.t.Fatal(err)
	}
	engine, err := en.c.Handoffs()
	if err != nil {
		en.t.Fatal(err)
	}
	card, err := engine.Start(ctx, task.ID, packName)
	if err != nil {
		en.t.Fatalf("Start: %v", err)
	}
	// The worktree was prepared, as the runner of cards does before a role
	// runs, so a card no role runs does not wait to run.
	at := en.c.now()
	if err := en.c.db.SetCardSetup(ctx, db.CardSetup{CardID: card.ID, StartedAt: at, EndedAt: at, Passed: true}); err != nil {
		en.t.Fatal(err)
	}
	return task, card
}

// commit commits files in the worktree of a card, as a role does, and
// returns the commit.
func (en *ending) commit(card db.Card, files map[string]string, force ...string) string {
	en.t.Helper()
	dir := en.c.home.CardDir(itoa(card.ID))
	for file, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			en.t.Fatal(err)
		}
		if text == "" {
			if err := os.Remove(full); err != nil {
				en.t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			en.t.Fatal(err)
		}
	}
	gittest.Run(en.t, dir, "add", "--all")
	for _, file := range force {
		gittest.Run(en.t, dir, "add", "--force", file)
	}
	gittest.Run(en.t, dir, append(roleIdentity, "commit", "--quiet", "-m", "a commit of a role")...)
	return gittest.Run(en.t, dir, "rev-parse", "HEAD")
}

// handOff takes the item of a role and hands its work to the role given,
// through the audit gate. work commits what the role does first.
func (en *ending) handOff(card db.Card, role, to string, work func()) {
	en.t.Helper()
	engine, err := en.c.Handoffs()
	if err != nil {
		en.t.Fatal(err)
	}
	dir := en.c.home.CardDir(itoa(card.ID))
	seat, err := engine.SeatAt(ctx, dir, role)
	if err != nil {
		en.t.Fatal(err)
	}
	if _, err := engine.Receive(ctx, seat); err != nil {
		en.t.Fatalf("Receive(%s): %v", role, err)
	}
	work()
	draft := filepath.Join(dir, "tmp", "handoff.txt")
	text := "type: git_handoff\nto: " + to + "\n"
	for range 2 {
		if err := os.MkdirAll(filepath.Dir(draft), 0o755); err != nil {
			en.t.Fatal(err)
		}
		if err := os.WriteFile(draft, []byte(text), 0o644); err != nil {
			en.t.Fatal(err)
		}
		sent, err := engine.Send(ctx, seat, draft)
		if err != nil {
			en.t.Fatalf("Send(%s): %v", role, err)
		}
		if sent.Handoff != 0 {
			return
		}
	}
	en.t.Fatalf("the handoff of %s was not queued", role)
}

// fullyRun takes a card down every role of its pack: each role adds a line
// to the service and a note of its own, and the last hands off to the
// first, which is the terminal broadcast. extra, when it is set, is what the
// first role commits besides.
func (en *ending) fullyRun(card db.Card, extra map[string]string, force ...string) string {
	en.t.Helper()
	library, err := en.c.packs()
	if err != nil {
		en.t.Fatal(err)
	}
	p, _ := library.Pack(card.Pack)
	service := "from fastapi import FastAPI\napp = FastAPI()\n"
	for role, first := p.Entry(), true; ; first = false {
		next, more := p.Next(role.Name)
		to := next.Name
		if !more {
			to = p.Entry().Name
		}
		service += "# " + role.Name + "\n"
		files := map[string]string{"api/app/main.py": service, "notes/" + role.Name + ".txt": role.Name + "\n"}
		var forced []string
		if first {
			for file, text := range extra {
				files[file] = text
			}
			forced = force
		}
		en.handOff(card, role.Name, to, func() { en.commit(card, files, forced...) })
		if !more {
			break
		}
		role = next
	}
	return gittest.Run(en.t, en.c.home.CardDir(itoa(card.ID)), "rev-parse", "HEAD")
}

// pullRequest is the pull request of a task as the app recorded it.
func (en *ending) pullRequest(taskID int64) PullRequest {
	en.t.Helper()
	pr, err := en.c.PullRequest(ctx, taskID)
	if err != nil {
		en.t.Fatalf("PullRequest: %v", err)
	}
	return pr
}

func (en *ending) show(taskID int64) PullRequest {
	en.t.Helper()
	pr, err := en.c.ShowPullRequest(ctx, taskID)
	if err != nil {
		en.t.Fatalf("ShowPullRequest: %v", err)
	}
	return pr
}

func (en *ending) open(taskID int64) PullRequest {
	en.t.Helper()
	pr, err := en.c.OpenPullRequest(ctx, taskID, OpenProgress{})
	if err != nil {
		en.t.Fatalf("OpenPullRequest: %v", err)
	}
	return pr
}

// approve shows the pull request and approves what it showed.
func (en *ending) approve(taskID int64) (PullRequest, error) {
	en.t.Helper()
	shown := en.show(taskID)
	return en.c.ApprovePullRequest(ctx, taskID, Approval{Head: shown.Shown, Subject: shown.Subject})
}

// onGitHub says whether the repository on GitHub has a branch.
func (en *ending) onGitHub(branch string) bool {
	en.t.Helper()
	return en.origin.Git("branch", "--list", branch) != ""
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// refusedFor asserts err is a refusal of the action whose reason holds want.
func refusedFor(t *testing.T, err error, action status.Action, want string) {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("err = %v, want a refusal of %s holding %q", err, action, want)
	}
	if refusal.Control.Action != action || !strings.Contains(refusal.Control.Reason, want) {
		t.Errorf("refusal %+v, want %s refused because %q", refusal.Control, action, want)
	}
}

func TestAPullRequestIsOpenedWithItsFiveSectionsInTheConventionOfTheProject(t *testing.T) {
	for _, c := range []struct {
		pack string
		// author is the role that writes the change, and roles the roles of
		// the pack in order.
		author string
		roles  []string
	}{
		{"two-pack", "coder", []string{"coder", "cleaner"}},
		// A pack of other names, whose author is not its first role.
		{"relay", "maker", []string{"scout", "maker", "Polisher", "warden", "closer"}},
	} {
		t.Run(c.pack, func(t *testing.T) {
			en := newEnding(t, checkable(printsEnv()))
			if c.pack == "relay" {
				fixturePacks(t, en.c)
			}
			before := snapshot(t, en.checkout.Dir)
			task, card := en.started("Keep the total of the cart", c.pack)
			head := en.fullyRun(card, nil)
			if pr := en.pullRequest(task.ID); pr.Number != 0 || pr.Status.State != status.NoPullRequest {
				t.Fatalf("before it is opened the pull request is %+v", pr)
			}

			opened := en.open(task.ID)
			if opened.Number != 1 || opened.Shown != head || opened.Base != "main" || opened.Branch != card.Branch ||
				opened.URL != "https://github.com/acme/shop/pull/1" || opened.Status.State != status.PullRequestOpen || !opened.Status.AwaitsApproval {
				t.Fatalf("OpenPullRequest = %+v", opened)
			}
			// The branch is on GitHub at the final commit, pushed from the
			// app's clone.
			if got := en.origin.Git("rev-parse", "refs/heads/"+card.Branch); got != head {
				t.Errorf("GitHub has the branch at %s, want %s", got, head)
			}
			call, ok := en.fake.Last("pr", "create")
			if !ok {
				t.Fatal("no pull request was created")
			}
			if !slices.Contains(call.Args, "--title=api: Keep the total of the cart") || !slices.Contains(call.Args, "--body-file=-") ||
				!slices.Contains(call.Args, "--base=main") || !slices.Contains(call.Args, "--head="+card.Branch) {
				t.Errorf("gh pr create was given %q", call.Args)
			}
			// The body is on standard input, with the five sections in order.
			body := "\n" + call.Stdin
			at := -1
			for _, section := range []string{"## Intent", "## What Changed", "## Risk Assessment", "## Testing", "## Pipeline"} {
				i := strings.Index(body, "\n"+section+"\n")
				if i <= at {
					t.Errorf("the section %s is not where it belongs in:\n%s", section, body)
				}
				at = i
			}
			for _, want := range []string{
				"The body of Keep the total of the cart.",
				"- `api/app/main.py` (+" + itoa(int64(len(c.roles))) + " -0)",
				"The app ran the recipe on the final commit, `" + head[:12] + "`",
				"`crapper` skipped",
				"The commit the card started from was not measured",
				"The card went down the pack `" + c.pack + "`",
			} {
				if !strings.Contains(body, want) {
					t.Errorf("the body does not say %q:\n%s", want, body)
				}
			}
			// Each role, in the order of the pack, with its one commit.
			at = -1
			for _, role := range c.roles {
				line := "- `" + role + "`, with an agent not recorded: 1 commit, "
				i := strings.Index(body, line)
				if i <= at {
					t.Errorf("%q is not where it belongs in:\n%s", line, body)
				}
				at = i
			}
			// A file only the roles after the author changed is a sweep.
			sweeper := c.roles[slices.Index(c.roles, c.author)+1]
			if !strings.Contains(body, "- `notes/"+sweeper+".txt`, by `"+sweeper+"`") {
				t.Errorf("the body does not name the sweep of %s:\n%s", sweeper, body)
			}
			for _, unwanted := range []string{"Co-Authored-By", "Generated with", "KEY=from-the-checkout"} {
				if strings.Contains(body, unwanted) {
					t.Errorf("the body holds %q", unwanted)
				}
			}
			// The app's own run of the recipe is kept with the card, and the
			// history of the project's branch holds nothing of it.
			if opened.TestRun == nil || opened.TestRun.Commit != head || opened.TestRun.TestsPassed != 1 {
				t.Errorf("the test run is %+v", opened.TestRun)
			}
			if q, err := en.c.Quality(ctx, "shop"); err != nil || len(q.Samples) != 0 {
				t.Errorf("the samples of the shop's branch are %+v, %v", q.Samples, err)
			}
			sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
		})
	}
}

func TestThePipelineOfACardItsRolesRanNamesTheAgentTokensAndTimeOfEachRole(t *testing.T) {
	f := newCardRunWith(t, nil, checkable(printsEnv()), "actions:\n"+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt"))
	fake := fakegh.Install(t, "github.com", "acme/shop")
	fake.Over(f.origin.Dir)
	task := f.start("Show the total", "")
	f.run()
	if task = f.task(task.ID); !fullyRun(task) {
		t.Fatalf("the card ends as %+v:\n%s", task.Status, f.ran())
	}

	if _, err := f.c.OpenPullRequest(ctx, task.ID, OpenProgress{}); err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}
	call, ok := fake.Last("pr", "create")
	if !ok {
		t.Fatal("no pull request was created")
	}
	_, pipeline, found := strings.Cut(call.Stdin, "## Pipeline\n")
	if !found {
		t.Fatalf("the body has no Pipeline:\n%s", call.Stdin)
	}
	// Each role, in the order of the pack, with the agent its turns ran
	// with, what they spent and how long they took.
	at := -1
	for _, role := range []string{"coder", "cleaner"} {
		line := "- `" + role + "`, with `claude`: 1 commit, 1 audit, 200 tokens in and 100 out, "
		i := strings.Index(pipeline, line)
		if i <= at {
			t.Fatalf("%q is not where it belongs in:\n%s", line, pipeline)
		}
		at = i
		rest, _, _ := strings.Cut(pipeline[i+len(line):], "\n")
		if !strings.HasSuffix(rest, "s.") || strings.Contains(rest, "not recorded") {
			t.Errorf("the time of %s reads %q", role, rest)
		}
	}
	if strings.Contains(pipeline, "not recorded") {
		t.Errorf("the pipeline says something is not recorded:\n%s", pipeline)
	}
}

// TestAPullRequestIsNotOpenedNorACardCleanedUpWhileATurnRuns has the last
// turn of a card still run after its handoff made the card fully run.
func TestAPullRequestIsNotOpenedNorACardCleanedUpWhileATurnRuns(t *testing.T) {
	f := newCardRunWith(t, nil, checkable(printsEnv()),
		"actions:\n"+handsOff("coder", "cleaner", "feature.txt")+handsOff("cleaner", "coder", "feature.txt")+"    delay_after_ms: 3000\n")
	task := f.start("Show the total", "")
	stop := f.background()
	defer stop()
	eventually(t, "the card is fully run while its last turn runs", func() bool {
		turns := f.turns(task.ID)
		return fullyRun(f.task(task.ID)) && len(turns) == 4 && turns[3] == "cleaner audit "
	})
	pr, err := f.c.PullRequest(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if open, _ := pr.Status.Control(status.OpenPullRequest); open.Enabled || open.Reason != "A role of this card is running." {
		t.Errorf("Open is %+v while a turn runs", open)
	}
	card, err := f.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.c.endCard(ctx, 1, card); err == nil || !strings.Contains(err.Error(), "is running") {
		t.Errorf("endCard while a turn runs: %v", err)
	}
	if _, err := os.Stat(f.c.home.CardDir(itoa(card.ID))); err != nil {
		t.Errorf("the worktree of the card is gone: %v", err)
	}
	eventually(t, "Open is enabled once the turn ended", func() bool {
		pr, err := f.c.PullRequest(ctx, task.ID)
		open, _ := pr.Status.Control(status.OpenPullRequest)
		return err == nil && open.Enabled
	})
}

func TestACardThatDidNotGoDownItsWholePackIsNotOpened(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	_, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
	refusedFor(t, err, status.OpenPullRequest, "its last role has not handed off yet")

	// A commit after the terminal broadcast is one no role audited.
	en.fullyRun(card, nil)
	en.commit(card, map[string]string{"late.txt": "late\n"})
	_, err = en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
	refusedFor(t, err, status.OpenPullRequest, "a commit after its last role handed off")

	if en.onGitHub(card.Branch) || len(en.fake.Calls()) != 0 {
		t.Errorf("a refusal pushed the branch (%v) or asked GitHub %+v", en.onGitHub(card.Branch), en.fake.Calls())
	}
	// A task with no card has nothing to open.
	other, err := en.c.AddTask(ctx, NewTask{Project: "shop", Title: "Not started"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = en.c.OpenPullRequest(ctx, other.ID, OpenProgress{})
	refusedFor(t, err, status.OpenPullRequest, "not started with a pack")
}

func TestABranchThatAddsACopiedFileIsNotPushed(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	// The first role commits the copied file, and the next takes it out
	// again: the commit that holds it would still be pushed.
	en.fullyRun(card, map[string]string{"api/.env": "KEY=from-the-checkout\n"}, "api/.env")
	if got := en.pullRequest(task.ID).Status; got.State != status.NoPullRequest {
		t.Fatalf("the status is %+v", got)
	}
	_, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
	refusedFor(t, err, status.OpenPullRequest, "adds api/.env, a file the recipe copies")

	if en.onGitHub(card.Branch) || len(en.fake.Calls()) != 0 {
		t.Errorf("the branch was pushed (%v) or GitHub asked %+v", en.onGitHub(card.Branch), en.fake.Calls())
	}
	if _, ok, err := en.c.db.PullRequestOfCard(ctx, card.ID); err != nil || ok {
		t.Errorf("a pull request was recorded: %v, %v", ok, err)
	}
}

func TestApproveMergesTheExactHeadShownAndTheCardIsCleanedUp(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	before := snapshot(t, en.checkout.Dir)
	task, card := en.started("Keep the total", "two-pack")
	head := en.fullyRun(card, nil)
	en.open(task.ID)

	shown := en.show(task.ID)
	if control, _ := shown.Status.Control(status.Approve); !control.Enabled {
		t.Fatalf("with no check at all Approve is disabled: %s", control.Reason)
	}
	if shown.Subject != "api: Keep the total (#1)" || shown.GitHub == nil || shown.GitHub.Head != head || len(shown.GitHub.Checks) != 0 {
		t.Fatalf("the pull request shown is %+v, on GitHub %+v", shown, shown.GitHub)
	}
	// What was approved must be what is shown.
	if _, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: head, Subject: "api: Something else (#1)"}); err == nil {
		t.Fatal("a subject that was not shown was approved")
	}
	if _, ok := en.fake.Last("pr", "merge"); ok {
		t.Fatal("a refused approval merged")
	}

	merged, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: shown.Shown, Subject: shown.Subject})
	if err != nil {
		t.Fatalf("ApprovePullRequest: %v", err)
	}
	call, _ := en.fake.Last("pr", "merge")
	for _, want := range []string{"--squash", "--delete-branch", "--match-head-commit=" + head, "--subject=api: Keep the total (#1)"} {
		if !slices.Contains(call.Args, want) {
			t.Errorf("gh pr merge was given %q, want %q among them", call.Args, want)
		}
	}
	if merged.Status.State != status.PullRequestMerged || merged.MergeCommit == "" || merged.MergedAt == nil {
		t.Errorf("after the merge the pull request is %+v", merged)
	}
	if got := en.origin.Git("log", "-1", "--format=%s", "main"); got != "api: Keep the total (#1)" {
		t.Errorf("main of GitHub is at a commit named %q", got)
	}

	// The branch is gone on GitHub and in the app's clone, the worktree is
	// gone, the last commit is kept under its tag, and the task is done.
	repo := en.c.cloneOf(1)
	if en.onGitHub(card.Branch) {
		t.Error("the branch is still on GitHub")
	}
	if _, err := repo.BranchHead(ctx, card.Branch); err == nil {
		t.Error("the branch is still in the clone")
	}
	if _, err := os.Stat(en.c.home.CardDir(itoa(card.ID))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the worktree of the card is still there: %v", err)
	}
	if got := gittest.Run(t, repo.Dir(), "rev-parse", "refs/tags/"+clone.ArchiveTag(card.Branch)); got != head {
		t.Errorf("the archive tag is at %s, want %s", got, head)
	}
	// The task is closed as done, and says it was merged.
	if row, err := en.c.db.Task(ctx, task.ID); err != nil || row.ClosedAs != string(status.ClosedDone) {
		t.Errorf("the task is closed as %q, %v, want done", row.ClosedAs, err)
	}
	if got, err := en.c.Task(ctx, task.ID); err != nil || got.Status.State != status.Merged || got.Status.Lane != status.DoneLane {
		t.Errorf("the task is %+v, %v, want it merged in the done lane", got.Status, err)
	}

	// The workflow runs GitHub starts for the merge commit are read.
	en.fake.Change(func(f *fakegh.Forge) {
		f.Runs[merged.MergeCommit] = []fakegh.WorkflowRun{{ID: 9, WorkflowID: 3, Name: "Deploy", Title: "api: Keep the total (#1)", Event: "push", Status: "in_progress"}}
	})
	again := en.show(task.ID)
	if again.GitHub == nil || len(again.GitHub.Runs) != 1 || again.GitHub.Runs[0].Name != "Deploy" || again.GitHub.Runs[0].Bucket != scm.CheckBucketPending {
		t.Errorf("the runs of the merge commit are %+v", again.GitHub)
	}

	// A second cleanup, as a show or a sweep does, changes nothing.
	refs := gittest.Run(t, repo.Dir(), "for-each-ref", "--format=%(refname) %(objectname)")
	cards := snapshot(t, en.c.home.CardsDir())
	if err := en.c.endCard(ctx, 1, card); err != nil {
		t.Fatalf("endCard again: %v", err)
	}
	if got := gittest.Run(t, repo.Dir(), "for-each-ref", "--format=%(refname) %(objectname)"); got != refs {
		t.Errorf("a second cleanup changed the refs from\n%s\nto\n%s", refs, got)
	}
	sameSnapshot(t, "the cards", cards, snapshot(t, en.c.home.CardsDir()))
	sameSnapshot(t, "the checkout", before, snapshot(t, en.checkout.Dir))
}

func TestACleanupCutShortIsFinishedByTheNextShow(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	head := en.fullyRun(card, nil)
	en.open(task.ID)
	// GitHub merged it, as a person can on the site, and the app learns of
	// it when it next asks.
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State, f.PR(1).MergeCommit = "MERGED", head })
	shown := en.show(task.ID)
	if shown.Status.State != status.PullRequestMerged || shown.MergeCommit != head {
		t.Fatalf("the pull request merged on GitHub is %+v", shown)
	}
	if got, _ := en.c.Task(ctx, task.ID); got.Status.State != status.Merged {
		t.Errorf("the task is %s", got.Status.State)
	}
	if _, err := en.c.cloneOf(1).BranchHead(ctx, card.Branch); err == nil {
		t.Error("the branch is still in the clone")
	}
}

// approvable is a card whose pull request is open with nothing that holds
// Approve back, and the commit it was opened at.
func approvable(t *testing.T, r recipe.Recipe) (*ending, Task, string) {
	t.Helper()
	en := newEnding(t, r)
	task, card := en.started("Keep the total", "two-pack")
	head := en.fullyRun(card, nil)
	en.open(task.ID)
	return en, task, head
}

func TestApproveIsRefusedWhileSomethingHoldsItBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		recipe recipe.Recipe
		change func(en *ending, head string)
		reason string
	}{
		{"the head moved", checkable(printsEnv()), func(en *ending, head string) {
			// Someone pushed to the branch on GitHub.
			moved := en.origin.Git("commit-tree", "-p", head, "-m", "pushed from elsewhere", head+"^{tree}")
			en.origin.Git("update-ref", "refs/heads/"+en.show(1).Branch, moved)
		}, "The head of the pull request moved to "},
		{"a conflict", checkable(printsEnv()), func(en *ending, _ string) {
			en.fake.Change(func(f *fakegh.Forge) { f.PR(1).Mergeable = "CONFLICTING" })
		}, "conflicts with its base"},
		{"the app's test run failed", checkable(hasFile("no-such-file")), func(*ending, string) {}, "did not pass: 1 test or lint command failed"},
		{"a check pending", checkable(printsEnv()), func(en *ending, head string) {
			en.fake.Change(func(f *fakegh.Forge) {
				f.Checks[head] = []fakegh.Check{{Name: "test", RunStatus: "IN_PROGRESS", StartedAt: "2026-05-06T07:00:00Z"}}
			})
		}, "1 check has not finished yet"},
		{"a check failing", checkable(printsEnv()), func(en *ending, head string) {
			en.fake.Change(func(f *fakegh.Forge) {
				f.Checks[head] = []fakegh.Check{
					{Name: "test", RunStatus: "COMPLETED", Conclusion: "FAILURE", StartedAt: "2026-05-06T07:00:00Z"},
					{Name: "lint", RunStatus: "COMPLETED", Conclusion: "SUCCESS", StartedAt: "2026-05-06T07:00:00Z"},
				}
			})
		}, "1 check did not pass"},
	} {
		t.Run(c.name, func(t *testing.T) {
			en, task, head := approvable(t, c.recipe)
			c.change(en, head)
			shown := en.show(task.ID)
			control, _ := shown.Status.Control(status.Approve)
			if control.Enabled || !strings.Contains(control.Reason, c.reason) {
				t.Fatalf("Approve is %+v, want it disabled because %q", control, c.reason)
			}
			_, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: shown.Shown, Subject: shown.Subject})
			refusedFor(t, err, status.Approve, c.reason)
			if _, ok := en.fake.Last("pr", "merge"); ok {
				t.Error("a refused approval reached gh pr merge")
			}
			if got := en.pullRequest(task.ID); got.Status.State != status.PullRequestOpen {
				t.Errorf("after the refusal the pull request is %s", got.Status.State)
			}
		})
	}
}

func TestApproveIsAllowedOnceEveryCheckPassed(t *testing.T) {
	en, task, head := approvable(t, checkable(printsEnv()))
	en.fake.Change(func(f *fakegh.Forge) {
		f.Checks[head] = []fakegh.Check{
			{Name: "test", RunStatus: "COMPLETED", Conclusion: "SUCCESS", StartedAt: "2026-05-06T07:00:00Z"},
			{Name: "docs", RunStatus: "COMPLETED", Conclusion: "SKIPPED", StartedAt: "2026-05-06T07:00:00Z"},
		}
	})
	if _, err := en.approve(task.ID); err != nil {
		t.Fatalf("Approve with every check passed: %v", err)
	}
}

func TestAMergeGitHubQueuedIsNotTakenForDone(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).MergeQueue = true })
	_, err = en.approve(task.ID)
	if !errors.Is(err, scm.ErrNotMerged) {
		t.Fatalf("a queued merge: %v, want ErrNotMerged", err)
	}
	if got := en.pullRequest(task.ID); got.Status.State != status.PullRequestOpen || got.MergedAt != nil {
		t.Errorf("a queued merge was recorded: %+v", got)
	}
	if _, err := en.c.cloneOf(1).BranchHead(ctx, card.Branch); err != nil {
		t.Errorf("the branch of a card whose merge was queued is gone: %v", err)
	}
	if got, _ := en.c.Task(ctx, task.ID); got.Status.State != status.InReview {
		t.Errorf("the task is %s", got.Status.State)
	}
}

func TestAClosedPullRequestIsKnownAfterARestartAndOpenAgainWhenReopened(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	if got := en.show(task.ID); got.Status.State != status.PullRequestClosed || got.ClosedAt == nil {
		t.Fatalf("closed on GitHub, the pull request is %+v", got)
	}
	// Without GitHub the record says so.
	if got := en.pullRequest(task.ID); got.Status.State != status.PullRequestClosed {
		t.Errorf("the record says %s", got.Status.State)
	}
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "OPEN" })
	if got := en.show(task.ID); got.Status.State != status.PullRequestOpen || got.ClosedAt != nil {
		t.Errorf("open again, the pull request is %+v", got)
	}
}

func TestATaskWhosePullRequestIsOpenIsNotClosed(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	const reason = "Pull request #1 of this card is open"
	got, err := en.c.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []status.Action{status.MarkDone, status.Drop} {
		if control, _ := got.Status.Control(action); control.Enabled || !strings.Contains(control.Reason, reason) {
			t.Errorf("%s is %+v, want it disabled because %q", action, control, reason)
		}
	}
	_, err = en.c.DropTask(ctx, task.ID)
	refusedFor(t, err, status.Drop, reason)
	_, err = en.c.MarkTaskDone(ctx, task.ID)
	refusedFor(t, err, status.MarkDone, reason)
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != "" {
		t.Fatalf("a task whose pull request is open was closed as %q", row.ClosedAs)
	}

	// Closed on GitHub, the pull request holds the task back no more, and
	// the worktree of the card does, until the cleanup of a dropped card
	// exists.
	en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State = "CLOSED" })
	en.show(task.ID)
	_, err = en.c.DropTask(ctx, task.ID)
	refusedFor(t, err, status.Drop, "A started task cannot be closed yet")
}

func TestThePullRequestOfAClosedTaskIsNotMerged(t *testing.T) {
	en, task, _ := approvable(t, checkable(printsEnv()))
	shown := en.show(task.ID)
	// The other program, or one from before the rule, closed the task.
	if err := en.c.db.CloseTask(ctx, task.ID, string(status.ClosedDropped), time.Now()); err != nil {
		t.Fatal(err)
	}
	_, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: shown.Shown, Subject: shown.Subject})
	refusedFor(t, err, status.Approve, "This task is closed.")
	if _, ok := en.fake.Last("pr", "merge"); ok {
		t.Error("the pull request of a dropped task reached gh pr merge")
	}
	if control, _ := en.show(task.ID).Status.Control(status.Approve); control.Enabled {
		t.Errorf("the pull request of a dropped task shows Approve enabled")
	}
}

func TestTheCoreDoesExactlyWhatThePullRequestStatusEnables(t *testing.T) {
	acts := map[status.Action]func(en *ending, task int64) error{
		status.OpenPullRequest: func(en *ending, task int64) error {
			_, err := en.c.OpenPullRequest(ctx, task, OpenProgress{})
			return err
		},
		status.Approve: func(en *ending, task int64) error {
			_, err := en.approve(task)
			return err
		},
		status.SendBack: func(en *ending, task int64) error {
			_, err := en.c.SendBack(ctx, task, "Keep the old endpoint.")
			return err
		},
		status.UpdateFromBase: func(en *ending, task int64) error {
			_, err := en.c.UpdateFromBase(ctx, task, MeasureOptions{})
			return err
		},
		status.StopOpening: func(en *ending, task int64) error {
			_, err := en.c.StopOpening(ctx, task)
			return err
		},
	}
	// The enabled actions are done in this order, the ones that change the
	// least first.
	order := []status.Action{status.UpdateFromBase, status.OpenPullRequest, status.SendBack, status.Approve}
	sentBack := func(t *testing.T) (*ending, int64) {
		en, task, _ := approvable(t, checkable(printsEnv()))
		if _, err := en.c.SendBack(ctx, task.ID, "Keep the old endpoint."); err != nil {
			t.Fatal(err)
		}
		return en, task.ID
	}
	states := map[string]func(t *testing.T) (*ending, int64){
		"not started": func(t *testing.T) (*ending, int64) {
			en := newEnding(t, checkable(printsEnv()))
			task, err := en.c.AddTask(ctx, NewTask{Project: "shop", Title: "Not started"})
			if err != nil {
				t.Fatal(err)
			}
			return en, task.ID
		},
		"not fully run": func(t *testing.T) (*ending, int64) {
			en := newEnding(t, checkable(printsEnv()))
			task, _ := en.started("Keep the total", "two-pack")
			return en, task.ID
		},
		"a copied file": func(t *testing.T) (*ending, int64) {
			en := newEnding(t, checkable(printsEnv()))
			task, card := en.started("Keep the total", "two-pack")
			en.fullyRun(card, map[string]string{"api/.env": "KEY=x\n"}, "api/.env")
			return en, task.ID
		},
		"fully run": func(t *testing.T) (*ending, int64) {
			en := newEnding(t, checkable(printsEnv()))
			task, card := en.started("Keep the total", "two-pack")
			en.fullyRun(card, nil)
			return en, task.ID
		},
		"open with a check pending": func(t *testing.T) (*ending, int64) {
			en, task, head := approvable(t, checkable(printsEnv()))
			en.fake.Change(func(f *fakegh.Forge) {
				f.Checks[head] = []fakegh.Check{{Name: "test", RunStatus: "QUEUED"}}
			})
			return en, task.ID
		},
		"open": func(t *testing.T) (*ending, int64) {
			en, task, _ := approvable(t, checkable(printsEnv()))
			return en, task.ID
		},
		"sent back": sentBack,
		"fully run again": func(t *testing.T) (*ending, int64) {
			en, task := sentBack(t)
			card, err := en.c.db.CardOfTask(ctx, task)
			if err != nil {
				t.Fatal(err)
			}
			library, _ := en.c.packs()
			p, _ := library.Pack(card.Pack)
			en.downFrom(card, p.Entry().Name, nil)
			return en, task
		},
		"merged": func(t *testing.T) (*ending, int64) {
			en, task, _ := approvable(t, checkable(printsEnv()))
			if _, err := en.approve(task.ID); err != nil {
				t.Fatal(err)
			}
			return en, task.ID
		},
	}
	for name, state := range states {
		t.Run(name, func(t *testing.T) {
			asPerson(t)
			en, task := state(t)
			controls := en.show(task).Status.Controls
			if len(controls) != len(acts) {
				t.Fatalf("the status has %d controls and the test knows %d", len(controls), len(acts))
			}
			// The disabled ones first, then the enabled ones in their order:
			// an action that is done changes the state.
			slices.SortStableFunc(controls, func(a, b status.Control) int {
				rank := func(c status.Control) int {
					if !c.Enabled {
						return -1
					}
					return slices.Index(order, c.Action)
				}
				return rank(a) - rank(b)
			})
			acted := false
			for _, control := range controls {
				act, known := acts[control.Action]
				if !known {
					t.Fatalf("the test does not know the action %s", control.Action)
				}
				if control.Enabled && acted {
					// What was done can have disabled this one: it is then
					// done on the state as it was.
					if now, _ := en.show(task).Status.Control(control.Action); !now.Enabled {
						en, task = state(t)
					}
				}
				err := act(en, task)
				if control.Enabled {
					acted = true
					if err != nil {
						t.Errorf("%s is enabled and was refused: %v", control.Action, err)
					}
					continue
				}
				var refusal *Refusal
				if !errors.As(err, &refusal) || refusal.Control != control {
					t.Errorf("%s is disabled because %q, and the core answered %v", control.Action, control.Reason, err)
				}
			}
		})
	}
}

func TestAnErrorOfGitHubOrOfThePushNamesNoHomeAndNoCredentials(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("this machine names no home folder")
	}
	t.Run("gh", func(t *testing.T) {
		en := newEnding(t, checkable(printsEnv()))
		task, card := en.started("Keep the total", "two-pack")
		en.fullyRun(card, nil)
		en.fake.Change(func(f *fakegh.Forge) {
			f.Fail = map[string]string{"pr create": "could not read " + filepath.Join(home, ".config", "gh", "hosts.yml") + " for https://user:hunter2@github.com/acme/shop"}
		})
		_, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
		if err == nil {
			t.Fatal("a failure of gh opened a pull request")
		}
		for _, secret := range []string{home, filepath.ToSlash(home), "hunter2"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error shows %q: %v", secret, err)
			}
		}
		if !strings.Contains(err.Error(), "hosts.yml") {
			t.Errorf("the error does not say what gh said: %v", err)
		}
	})
	t.Run("push", func(t *testing.T) {
		en := newEnding(t, checkable(printsEnv()))
		task, card := en.started("Keep the total", "two-pack")
		en.fullyRun(card, nil)
		// Origin is now a folder under the home that is not there, reached
		// with a password, and git names it when it fails.
		gone := filepath.ToSlash(filepath.Join(home, "alamino-test-no-such-folder", "shop.git"))
		address := "https://user:hunter2@example.invalid/" + gone
		repo := en.c.cloneOf(1)
		gittest.Run(t, repo.Dir(), "remote", "set-url", "origin", address)
		gittest.Run(t, repo.Dir(), "config", "url."+gone+".insteadOf", address)
		_, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
		if err == nil {
			t.Fatal("a push to nowhere opened a pull request")
		}
		for _, secret := range []string{home, filepath.ToSlash(home), "hunter2"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error shows %q: %v", secret, err)
			}
		}
		if _, ok := en.fake.Last("pr", "create"); ok {
			t.Error("a pull request was created for a branch that was not pushed")
		}
	})
}

// withTools is newEnding with the quality tools set up, as the fake tools
// that record how they were run in the folder it returns.
func withTools(t *testing.T, r recipe.Recipe) (en *ending, record string) {
	t.Helper()
	toolstest.Python(t)
	c, _ := newCore(t)
	sources := toolstest.Sources(t)
	sources.Tools = toolstest.FakeTools()
	c.toolSources = sources
	if _, err := c.SetUpTools(ctx, SetupProgress{}); err != nil {
		t.Fatalf("SetUpTools: %v", err)
	}
	record = t.TempDir()
	t.Setenv(toolstest.RecordVariable, record)
	checkout, origin := confirmed(t, c, r)
	fake := fakegh.Install(t, "github.com", "acme/shop")
	fake.Over(origin.Dir)
	return &ending{t: t, c: c, checkout: checkout, origin: origin, fake: fake}, record
}

func TestTheCommitACardStartedFromIsMeasuredOnceWhenTheToolsAreReady(t *testing.T) {
	en, record := withTools(t, checkable(printsEnv()))
	c, origin, fake := en.c, en.origin, en.fake
	base := origin.Git("rev-parse", "main")

	// open opens the pull request of a task and counts the runs of crapper.
	open := func(task int64) int {
		runs := 0
		opts := MeasureOptions{Tool: func(run ToolRun) {
			if run.Tool == "crapper" {
				runs++
			}
		}}
		if _, err := c.OpenPullRequest(ctx, task, OpenProgress{Measure: opts}); err != nil {
			t.Fatalf("OpenPullRequest: %v", err)
		}
		return runs
	}

	first, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	if runs := open(first.ID); runs != 2 {
		t.Errorf("crapper ran %d times for the first card, want 2: the base and the final commit", runs)
	}
	call, _ := fake.Last("pr", "create")
	body := call.Stdin
	for _, want := range []string{
		"The scores of the commit the card started from, `" + base[:12] + "`, and of the final commit:",
		"| Score | Before | After |",
		"The quality tools: `crapper` passed, `dryer` passed, `mutator` passed.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the body does not say %q:\n%s", want, body)
		}
	}
	// Only the files the card changed are mutated.
	if mutator, _ := recorded(t, record, "mutator"); !slices.Contains(mutator.Args, "api/app/main.py") || slices.Contains(mutator.Args, "web/src/App.jsx") {
		t.Errorf("mutator was given %q", mutator.Args)
	}

	// The sample of the base is kept, and the next card that starts from it
	// measures only its own final commit.
	second, other := en.started("Count the items", "two-pack")
	en.fullyRun(other, nil)
	if runs := open(second.ID); runs != 1 {
		t.Errorf("crapper ran %d times for the second card from the same base, want 1", runs)
	}
}

func TestAFinalCommitTheToolsDidNotMeasureIsNotComparedWithABaseTheyDid(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	// The tools measured the base once, and are not set up now.
	worst, above := 4.0, int64(0)
	if _, err := en.c.db.AddQualitySample(ctx, db.QualitySample{
		ProjectID: 1, Commit: card.BaseCommit, MeasuredAt: time.Now(), Tools: en.c.tools().Digest(),
		CRAPWorst: &worst, CRAPAbove: &above, Detail: []byte(`{"version":1,"mutated":["api/app/main.py"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	opened := en.open(task.ID)
	if opened.TestRun == nil || opened.TestRun.Tools != "" {
		t.Errorf("a run of the recipe without the tools is kept as measured by %+v", opened.TestRun)
	}
	call, _ := en.fake.Last("pr", "create")
	if !strings.Contains(call.Stdin, "- Score changes: not compared, because the quality tools did not run on the final commit.") ||
		strings.Contains(call.Stdin, "not taken on the final commit") {
		t.Errorf("the card is blamed for scores the tools did not take:\n%s", call.Stdin)
	}
}

func TestAMergeThatWorkedIsAnsweredAsMergedWhenWhatFollowsFails(t *testing.T) {
	en, task, head := approvable(t, checkable(printsEnv()))
	shown := en.show(task.ID)
	// A tag of the clone keeps a commit the card's branch does not hold, so
	// the cleanup after the merge refuses to move it.
	bare := en.c.home.CloneDir("1")
	stray := gittest.Run(t, bare, append(slices.Clone(roleIdentity), "commit-tree", "-p", head, "-m", "elsewhere", head+"^{tree}")...)
	tag := "refs/tags/" + clone.ArchiveTag(shown.Branch)
	gittest.Run(t, bare, "update-ref", tag, stray)
	merged, err := en.c.ApprovePullRequest(ctx, task.ID, Approval{Head: shown.Shown, Subject: shown.Subject})
	if err != nil {
		t.Fatalf("a merge that worked was answered with an error: %v", err)
	}
	if merged.Status.State != status.PullRequestMerged || merged.MergeCommit == "" {
		t.Errorf("the answer is %+v, want the merged pull request", merged)
	}
	if want := "Pull request #1 was merged as " + short(merged.MergeCommit) + ", but "; !strings.HasPrefix(merged.Unfinished, want) ||
		!strings.Contains(merged.Unfinished, "does not hold") {
		t.Errorf("what is left is %q, want it to start %q and say why", merged.Unfinished, want)
	}

	// The next show finishes it.
	gittest.Run(t, bare, "update-ref", "-d", tag)
	if again := en.show(task.ID); again.Unfinished != "" || again.Status.State != status.PullRequestMerged {
		t.Errorf("the next show is %+v", again)
	}
	if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != string(status.ClosedDone) {
		t.Errorf("the task is closed as %q", row.ClosedAs)
	}
}

func TestTheBaseAndTheFinalCommitAreMeasuredIntoLogsOfTheirOwn(t *testing.T) {
	en, _ := withTools(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	head := en.fullyRun(card, nil)
	logs := map[string]string{}
	if _, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{Measure: MeasureOptions{Started: func(commit, log string) { logs[commit] = log }}}); err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}
	base, final := logs[card.BaseCommit], logs[head]
	if base == "" || final == "" || base == final {
		t.Fatalf("the logs are %q", logs)
	}
	for commit, log := range logs {
		text, err := os.ReadFile(log)
		if err != nil || !strings.Contains(string(text), "installed") {
			t.Errorf("the log of %s, %s, holds %q, %v", commit, log, text, err)
		}
	}
}

func TestABaseThatCannotBeMeasuredIsNotTakenAndThePullRequestIsOpened(t *testing.T) {
	// The install needs a file the card adds, so it fails at the base.
	r := checkable(printsEnv())
	r.Folders[0].Install = []string{hasFile("installable")}
	en, _ := withTools(t, r)
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, map[string]string{"api/installable": "yes\n"})
	opened, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
	if err != nil {
		t.Fatalf("a base whose install fails kept the pull request from opening: %v", err)
	}
	if opened.Number != 1 {
		t.Errorf("the pull request is %+v", opened)
	}
	call, _ := en.fake.Last("pr", "create")
	if !strings.Contains(call.Stdin, "The commit the card started from was not measured") {
		t.Errorf("the body does not say the base was not measured:\n%s", call.Stdin)
	}
}

func TestABaseSampleWhoseMutationRanOnOtherFilesIsNotTheCardsBefore(t *testing.T) {
	en, _ := withTools(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	// A measurement of the branch took the base, mutating what its own
	// last commit changed and not what the card changes.
	killed, survived := int64(3), int64(0)
	if _, err := en.c.db.AddQualitySample(ctx, db.QualitySample{
		ProjectID: 1, Commit: card.BaseCommit, MeasuredAt: en.c.now().Add(-time.Hour), Tools: en.c.tools().Digest(),
		MutantsKilled: &killed, MutantsSurvived: &survived,
		Detail: []byte(`{"version":1,"mutated":["web/src/App.jsx"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	crapper := 0
	if _, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{Measure: MeasureOptions{Tool: func(run ToolRun) {
		if run.Tool == "crapper" {
			crapper++
		}
	}}}); err != nil {
		t.Fatalf("OpenPullRequest: %v", err)
	}
	if crapper != 2 {
		t.Errorf("crapper ran %d times, want 2: the base again, for the files of the card, and the final commit", crapper)
	}
	kept, ok, err := en.c.db.SampleOfCommit(ctx, 1, card.BaseCommit, en.c.tools().Digest())
	if err != nil || !ok {
		t.Fatalf("no sample of the base: %v", err)
	}
	if got := sampleOf(kept).Detail.Mutated; !slices.Equal(got, []string{"api/app/main.py"}) {
		t.Errorf("the base was mutated on %q, want the file the card changes", got)
	}
}

func TestARetryAfterAFailedCreateDoesNotMeasureTheSameHeadAgain(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	head := en.fullyRun(card, nil)
	en.fake.Change(func(f *fakegh.Forge) { f.Fail = map[string]string{"pr create": "HTTP 502: Bad Gateway"} })
	if _, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{}); err == nil {
		t.Fatal("a failure of gh opened a pull request")
	}
	first, ok, err := en.c.db.SampleOfCard(ctx, card.ID, head, "")
	if err != nil || !ok {
		t.Fatalf("the run of the first try was not kept: %v", err)
	}

	en.fake.Change(func(f *fakegh.Forge) { f.Fail = nil })
	ran := 0
	opened, err := en.c.OpenPullRequest(ctx, task.ID, OpenProgress{Measure: MeasureOptions{Ran: func(setup.Command) { ran++ }}})
	if err != nil {
		t.Fatalf("the retry: %v", err)
	}
	if ran != 0 || opened.TestRun == nil || opened.TestRun.ID != first.ID {
		t.Errorf("the retry ran %d commands and kept the run %+v, want the run of the first try, %d", ran, opened.TestRun, first.ID)
	}

	// A change of the recipe since is run anew.
	other, card2 := en.started("Count the items", "two-pack")
	head2 := en.fullyRun(card2, nil)
	en.fake.Change(func(f *fakegh.Forge) { f.Fail = map[string]string{"pr create": "HTTP 502: Bad Gateway"} })
	if _, err := en.c.OpenPullRequest(ctx, other.ID, OpenProgress{}); err == nil {
		t.Fatal("a failure of gh opened a pull request")
	}
	r := checkable(printsEnv())
	r.Folders[0].Test = append(r.Folders[0].Test, hasFile("made.txt"))
	set, err := en.c.SetRecipe(ctx, "shop", r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := en.c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	en.fake.Change(func(f *fakegh.Forge) { f.Fail = nil })
	ran = 0
	if _, err := en.c.OpenPullRequest(ctx, other.ID, OpenProgress{Measure: MeasureOptions{Ran: func(setup.Command) { ran++ }}}); err != nil {
		t.Fatalf("the retry with the recipe changed: %v", err)
	}
	if ran != 4 {
		t.Errorf("with the recipe changed the retry ran %d commands of %s, want the 4 of the new recipe", ran, head2)
	}
}

func TestAPullRequestIsOpenedByOneProgramAtATime(t *testing.T) {
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Keep the total", "two-pack")
	en.fullyRun(card, nil)
	// Another program opens the pull request of the card, and holds it
	// until its record is written.
	lockFile := en.c.home.PullRequestLock(itoa(card.ID))
	if err := os.MkdirAll(filepath.Dir(lockFile), 0o700); err != nil {
		t.Fatal(err)
	}
	lock, held, err := filelock.TryLock(lockFile)
	if err != nil || !held {
		t.Fatalf("TryLock: %v, %v", held, err)
	}
	_, err = en.c.OpenPullRequest(ctx, task.ID, OpenProgress{})
	if err == nil || !strings.Contains(err.Error(), "being opened or brought up to date by another alamino program") {
		t.Errorf("opened while another program opens it: %v", err)
	}
	if _, ok := en.fake.Last("pr", "create"); ok || en.onGitHub(card.Branch) {
		t.Error("a second program pushed or opened the pull request")
	}
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	if got := en.open(task.ID); got.Number != 1 {
		t.Errorf("once the other program ended the pull request is %+v", got)
	}
}
