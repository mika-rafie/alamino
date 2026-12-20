package core

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/status"
)

// A pull request merged or closed on GitHub, its branch deleted there,
// while the app still records it open: a send back, an update from base and
// bringing the pull request up to date each ask GitHub first, are refused,
// and end the card as a show does, so nothing is commented, pushed or
// written again, and the task is closed, as done for a merge and as dropped
// for a closing, with what the card left removed.
func TestAPullRequestMergedOnGitHubIsNeitherSentBackNorUpdated(t *testing.T) {
	for _, end := range []struct {
		state, closedAs, why string
	}{
		{"MERGED", string(status.ClosedDone), "This pull request is merged."},
		{"CLOSED", string(status.ClosedDropped), "This pull request was closed on GitHub without a merge."},
	} {
		for _, act := range []struct {
			action status.Action
			do     func(en *ending, task int64) error
			reason string
		}{
			{status.SendBack, func(en *ending, task int64) error {
				_, err := en.c.SendBack(ctx, task, "Once more.")
				return err
			}, end.why},
			{status.UpdateFromBase, func(en *ending, task int64) error {
				_, err := en.c.UpdateFromBase(ctx, task, OpenProgress{})
				return err
			}, end.why},
			{status.OpenPullRequest, func(en *ending, task int64) error {
				_, err := en.c.OpenPullRequest(ctx, task, OpenProgress{})
				return err
			}, "This card has its pull request already: #1."},
		} {
			t.Run(end.state+" "+string(act.action), func(t *testing.T) {
				asPerson(t)
				en, task, head := approvable(t, checkable(printsEnv()))
				card, err := en.c.db.CardOfTask(ctx, task.ID)
				if err != nil {
					t.Fatal(err)
				}
				// The card went down its pack again, so Open would bring the
				// pull request up to date, and main moved on, so an update
				// would merge.
				if _, err := en.c.SendBack(ctx, task.ID, "Keep the old endpoint."); err != nil {
					t.Fatal(err)
				}
				library, _ := en.c.packs()
				p, _ := library.Pack(card.Pack)
				en.downFrom(card, p.Entry().Name, nil)
				en.origin.Write("docs/later.md", "# Later\n")
				en.origin.Commit("a change on main")
				en.fake.Change(func(f *fakegh.Forge) {
					f.PR(1).State = end.state
					if end.state == "MERGED" {
						f.PR(1).MergeCommit = head
					}
				})
				en.origin.Git("branch", "-D", card.Branch)
				calls := len(en.fake.Calls())

				refusedFor(t, act.do(en, task.ID), act.action, act.reason)
				for _, call := range en.fake.Calls()[calls:] {
					if len(call.Args) > 0 && call.Args[0] == "pr" {
						t.Errorf("a pull request %s on GitHub got gh %v", end.state, call.Args)
					}
				}
				if en.onGitHub(card.Branch) {
					t.Error("the branch deleted on GitHub was pushed again")
				}
				pr := en.pullRequest(task.ID)
				if end.state == "MERGED" && pr.MergedAt == nil || end.state == "CLOSED" && pr.ClosedAt == nil {
					t.Errorf("the end GitHub reports is not recorded: %+v", pr)
				}
				if row, _ := en.c.db.Task(ctx, task.ID); row.ClosedAs != end.closedAs {
					t.Errorf("the task is closed as %q, want %q", row.ClosedAs, end.closedAs)
				}
				if _, err := os.Stat(en.c.home.CardDir(itoa(card.ID))); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the worktree of the card that ended is still there: %v", err)
				}
			})
		}
	}
}

// The worktree of a card can be gone, removed by hand say, while its pull
// request is open and no role runs. An update from base makes it again on
// the card's branch, as a turn does, before it merges into it.
func TestAnUpdateMakesTheWorktreeOfTheCardWhenItIsGone(t *testing.T) {
	asPerson(t)
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	worktree := en.c.home.CardDir(itoa(card.ID))
	if err := os.RemoveAll(worktree); err != nil {
		t.Fatal(err)
	}
	en.origin.Write("docs/later.md", "# Later\n")
	merged := en.origin.Commit("a change on main")

	done, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err != nil || done.Merged != merged || done.Made == "" || done.PullRequest.Shown != done.Made {
		t.Fatalf("UpdateFromBase with the worktree gone = %+v, %v", done, err)
	}
	if got := gittest.Run(t, worktree, "rev-parse", "HEAD"); got != done.Made {
		t.Errorf("the worktree made again is at %s, want the merge %s", got, done.Made)
	}
}

// A clean update whose merge was recorded but whose pull request could not
// be written again, gh pr edit failing, leaves the pull request behind the
// branch. The update asked again merges nothing, and brings the pull
// request up to date with the merge it has, and says so.
func TestAnUpdateAskedAgainBringsUpToDateWhatAFailedOneLeftBehind(t *testing.T) {
	asPerson(t)
	en, task, head := approvable(t, checkable(printsEnv()))
	en.origin.Write("docs/later.md", "# Later\n")
	merged := en.origin.Commit("a change on main")
	en.fake.Change(func(f *fakegh.Forge) { f.Fail = map[string]string{"pr edit": "HTTP 502"} })
	if _, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{}); err == nil {
		t.Fatal("an update whose pull request could not be written again answered no error")
	}
	if shown := en.pullRequest(task.ID).Shown; shown != head {
		t.Fatalf("the failed update recorded the pull request at %s", shown)
	}

	en.fake.Change(func(f *fakegh.Forge) { f.Fail = nil })
	done, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err != nil {
		t.Fatalf("UpdateFromBase again: %v", err)
	}
	if !done.UpToDate || done.Merged != merged || !done.BroughtUpToDate || done.PullRequest.Shown == head {
		t.Errorf("the update asked again is %+v, want nothing merged and the pull request brought up to date", done)
	}
	if approve, _ := en.show(task.ID).Status.Control(status.Approve); !approve.Enabled {
		t.Errorf("after the update asked again Approve is %+v", approve)
	}
}

// The merge commit of a clean update is the app's, so the role that hands
// the card on after it, once it is sent back, is not counted for it.
func TestTheMergeOfACleanUpdateIsNoRolesCommit(t *testing.T) {
	asPerson(t)
	en, task, _ := approvable(t, checkable(printsEnv()))
	card, err := en.c.db.CardOfTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	en.origin.Write("docs/later.md", "# Later\n")
	en.origin.Commit("a change on main")
	if done, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{}); err != nil || done.Made == "" {
		t.Fatalf("UpdateFromBase = %+v, %v", done, err)
	}
	if _, err := en.c.SendBack(ctx, task.ID, "Name the total."); err != nil {
		t.Fatal(err)
	}
	library, _ := en.c.packs()
	p, _ := library.Pack(card.Pack)
	en.downFrom(card, p.Entry().Name, nil)
	en.open(task.ID)

	// Each role committed once in each run, and the merge is in neither.
	body := en.fake.Forge().PR(1).Body
	for _, role := range p.Roles() {
		if !regexp.MustCompile("`" + regexp.QuoteMeta(role.Name) + "`, with [^:]*: 2 commits,").MatchString(body) {
			t.Errorf("the pipeline does not count 2 commits for %s:\n%s", role.Name, body)
		}
	}
}

// A file the card removed and the default branch did not change since is
// not written by a merge, so the worktree holding it again untracked, as a
// tool's run makes it, does not stop an update.
func TestAFileTheCardRemovedDoesNotStopAnUpdate(t *testing.T) {
	asPerson(t)
	en := newEnding(t, checkable(printsEnv()))
	task, card := en.started("Drop the cart", "two-pack")
	en.fullyRun(card, map[string]string{"web/src/Cart.jsx": ""})
	en.open(task.ID)
	worktree := en.c.home.CardDir(itoa(card.ID))
	cart := filepath.Join(worktree, "web", "src", "Cart.jsx")
	if err := os.WriteFile(cart, []byte("// made again by a tool\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	en.origin.Write("docs/later.md", "# Later\n")
	en.origin.Commit("a change on main")

	done, err := en.c.UpdateFromBase(ctx, task.ID, OpenProgress{})
	if err != nil || done.Made == "" {
		t.Fatalf("UpdateFromBase with a removed file back untracked = %+v, %v", done, err)
	}
	if text, err := os.ReadFile(cart); err != nil || string(text) != "// made again by a tool\n" {
		t.Errorf("the untracked file is %q, %v after the update", text, err)
	}
}
