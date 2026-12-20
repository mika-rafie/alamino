package core

import (
	"os"
	"testing"

	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/status"
)

// A pull request merged on GitHub, its branch deleted there, while the app
// still records it open: a send back, an update from base and bringing the
// pull request up to date each ask GitHub first, are refused, and record
// the merge, so nothing is commented, pushed or written again.
func TestAPullRequestMergedOnGitHubIsNeitherSentBackNorUpdated(t *testing.T) {
	for _, act := range []struct {
		action status.Action
		do     func(en *ending, task int64) error
		reason string
	}{
		{status.SendBack, func(en *ending, task int64) error {
			_, err := en.c.SendBack(ctx, task, "Once more.")
			return err
		}, "This pull request is merged."},
		{status.UpdateFromBase, func(en *ending, task int64) error {
			_, err := en.c.UpdateFromBase(ctx, task, OpenProgress{})
			return err
		}, "This pull request is merged."},
		{status.OpenPullRequest, func(en *ending, task int64) error {
			_, err := en.c.OpenPullRequest(ctx, task, OpenProgress{})
			return err
		}, "This card has its pull request already: #1."},
	} {
		t.Run(string(act.action), func(t *testing.T) {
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
			en.fake.Change(func(f *fakegh.Forge) { f.PR(1).State, f.PR(1).MergeCommit = "MERGED", head })
			en.origin.Git("branch", "-D", card.Branch)
			calls := len(en.fake.Calls())

			refusedFor(t, act.do(en, task.ID), act.action, act.reason)
			for _, call := range en.fake.Calls()[calls:] {
				if len(call.Args) > 0 && call.Args[0] == "pr" {
					t.Errorf("a pull request merged on GitHub got gh %v", call.Args)
				}
			}
			if en.onGitHub(card.Branch) {
				t.Error("the branch deleted on GitHub was pushed again")
			}
			if pr := en.pullRequest(task.ID); pr.MergedAt == nil {
				t.Errorf("the merge GitHub made is not recorded: %+v", pr)
			}
		})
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
