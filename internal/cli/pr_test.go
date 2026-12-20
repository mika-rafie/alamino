package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/recipe"
)

// cardOfShop registers the shop with a confirmed recipe, the fake gh
// answering for it from the repository that stands in for it on GitHub, and
// one task started as a card of the two-pack. It returns the card's worktree
// and that repository.
func cardOfShop(t *testing.T) (dir string, origin *gittest.Repo, fake *fakegh.Fake) {
	t.Helper()
	useHome(t)
	origin = shop(t)
	origin.Write(".gitignore", ".env\n")
	origin.Commit("all: keep the secrets out")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", origin)
	ok(t, "project", "add", checkout.Dir)
	checkout.Write("api/.env", "KEY=from-the-checkout\n")
	t.Chdir(checkout.Dir)
	ok(t, "task", "add", "Keep the total", "--body", "The cart keeps its total.")
	fake = fakegh.Install(t, "github.com", "acme/shop")
	fake.Over(origin.Dir)

	home, err := paths.New()
	if err != nil {
		t.Fatal(err)
	}
	c, err := core.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	set, err := c.SetRecipe(ctx, "shop", recipe.Recipe{Version: recipe.Version, Folders: []recipe.Folder{{
		Path: "api", Test: []string{hasFile(".env")}, Lint: []string{printsFile(".env")},
	}}, Copy: []string{"api/.env"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ConfirmRecipe(ctx, "shop", set.Fingerprint); err != nil {
		t.Fatal(err)
	}
	e, err := c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	card, err := e.Start(ctx, 1, "two-pack")
	if err != nil {
		t.Fatal(err)
	}
	return e.CardDir(card.ID), origin, fake
}

// downThePack hands the card down the two-pack with the helper commands its
// roles run, each role changing the service, and comes back to the folder
// it was run in.
//
// It changes folder with os.Chdir and not t.Chdir, which holds the folder
// it leaves open until the test ends, and Windows removes no folder held
// so: the card's worktree could not be removed when its pull request is
// merged.
func downThePack(t *testing.T, dir string) {
	t.Helper()
	back, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(back); err != nil {
			t.Fatal(err)
		}
	}()
	for _, turn := range []struct{ role, to, text string }{
		{"coder", "cleaner", "from fastapi import FastAPI\napp = FastAPI()\ntotal = 0\n"},
		{"cleaner", "coder", "from fastapi import FastAPI\n\napp = FastAPI()\ntotal = 0\n"},
	} {
		t.Setenv("SWARMFORGE_ROLE", turn.role)
		ok(t, "handoff", "ready")
		roleCommit(t, dir, filepath.Join("api", "app", "main.py"), turn.text)
		writeDraft(t, dir, "handoff.txt", "type: git_handoff\nto: "+turn.to+"\n")
		ok(t, "handoff", "send", "tmp/handoff.txt")
		ok(t, "handoff", "send", "tmp/handoff.txt")
	}
}

var (
	commitID = regexp.MustCompile(`\b[0-9a-f]{12}\b`)
	logAt    = regexp.MustCompile(`goes to .*\.log\.`)
	tookTime = regexp.MustCompile(`  [0-9][0-9.hm]*s\n`)
)

// prSettled replaces what changes from run to run in what the pr commands
// print.
func prSettled(printed string) string {
	printed = timeless(printed)
	printed = commitID.ReplaceAllString(printed, "COMMIT")
	printed = logAt.ReplaceAllString(printed, "goes to LOG.")
	return tookTime.ReplaceAllString(printed, "  TIME\n")
}

func TestThePullRequestOfACardIsOpenedShownAndApproved(t *testing.T) {
	dir, origin, fake := cardOfShop(t)
	t.Chdir(t.TempDir())

	notOpened := `Task 1 of shop has no pull request.

You cannot
  Open the pull request  The card has not gone down its whole pack: its last role has not handed off yet.
  Approve                This card has no pull request.
`
	same(t, "show before the card went down its pack", ok(t, "pr", "show", "1"), notOpened)
	same(t, "open before the card went down its pack", refused(t, "pr", "open", "1"),
		"alamino: Open the pull request is not possible for task 1. The card has not gone down its whole pack: its last role has not handed off yet.\n")

	downThePack(t, dir)
	same(t, "open", prSettled(ok(t, "pr", "open", "1")), `Running the recipe on commit COMMIT in a fresh working tree.
What the commands and the tools print goes to LOG.

  passed     api  test     `+hasFile(".env")+`  TIME
  passed     api  lint     `+printsFile(".env")+`  TIME
  skipped         tool     crapper  the quality tools are not set up  TIME
  skipped         tool     dryer  the quality tools are not set up  TIME
  skipped         tool     mutator  the quality tools are not set up  TIME

Opened pull request #1 of task 1: https://github.com/acme/shop/pull/1

Task 1: pull request #1 of acme/shop, In review
  address   https://github.com/acme/shop/pull/1
  branch    alamino/1-keep-the-total into main
  shown     COMMIT, the commit alamino tested
  opened    WHEN
  test run  every command of the recipe passed on COMMIT

alamino pr show 1 asks GitHub how it stands now.

You cannot
  Open the pull request  This card has its pull request already: #1.
  Approve                GitHub was not asked how this pull request stands now: show it first.
`)
	head := gittest.Run(t, dir, "rev-parse", "HEAD")
	if got := origin.Git("rev-parse", "refs/heads/alamino/1-keep-the-total"); got != head {
		t.Errorf("GitHub has the branch at %s, want %s", got, head)
	}
	created, _ := fake.Last("pr", "create")
	if !slices.Contains(created.Args, "--title=api: Keep the total") || !strings.HasPrefix(created.Stdin, "## Intent\n") {
		t.Errorf("gh pr create was given %q with\n%s", created.Args, created.Stdin)
	}

	// A check on GitHub that has not finished holds Approve back.
	fake.Change(func(f *fakegh.Forge) {
		f.Checks[head] = []fakegh.Check{{Name: "test", RunStatus: "IN_PROGRESS", StartedAt: "2026-05-06T07:00:00Z", Link: "https://github.com/acme/shop/actions/runs/1"}}
	})
	same(t, "show with a check running", prSettled(ok(t, "pr", "show", "1")), `Task 1: pull request #1 of acme/shop, In review
  address    https://github.com/acme/shop/pull/1
  branch     alamino/1-keep-the-total into main
  title      api: Keep the total
  head       COMMIT, the commit alamino showed and tested
  mergeable  MERGEABLE
  opened     WHEN
  test run   every command of the recipe passed on COMMIT

Checks on the head
  pending  test  https://github.com/acme/shop/actions/runs/1

You cannot
  Open the pull request  This card has its pull request already: #1.
  Approve                On GitHub 1 check has not finished yet.
`)
	same(t, "approve with a check running", refused(t, "pr", "approve", "1", "--yes"),
		"alamino: Approve is not possible for task 1. On GitHub 1 check has not finished yet.\n")

	// Once it passed, approve says what it would merge, and merges only
	// with --yes.
	fake.Change(func(f *fakegh.Forge) {
		f.Checks[head] = []fakegh.Check{{Name: "test", RunStatus: "COMPLETED", Conclusion: "SUCCESS", StartedAt: "2026-05-06T07:00:00Z"}}
	})
	same(t, "approve without --yes", prSettled(ok(t, "pr", "approve", "1")), `Approve would merge pull request #1 of acme/shop into main, as one commit:

  subject  api: Keep the total (#1)
  head     COMMIT, the commit alamino showed and tested
  into     main, whose branch alamino/1-keep-the-total is deleted on GitHub

A merge can start a deploy. To merge it, run:
  alamino pr approve 1 --yes
`)
	if _, merged := fake.Last("pr", "merge"); merged {
		t.Fatal("approve without --yes merged")
	}

	merged := prSettled(ok(t, "pr", "approve", "1", "--yes"))
	same(t, "approve --yes", merged, `Merged pull request #1 into main as COMMIT: api: Keep the total (#1)

Task 1: pull request #1 of acme/shop, Merged
  address   https://github.com/acme/shop/pull/1
  branch    alamino/1-keep-the-total into main
  title     api: Keep the total
  head      COMMIT, the commit alamino showed and tested
  opened    WHEN
  merged    WHEN, as COMMIT
  test run  every command of the recipe passed on COMMIT

No workflow run of the merge commit yet.

You cannot
  Open the pull request  This card has its pull request already: #1.
  Approve                This pull request is merged.
`)
	call, _ := fake.Last("pr", "merge")
	if !slices.Contains(call.Args, "--match-head-commit="+head) || !slices.Contains(call.Args, "--subject=api: Keep the total (#1)") {
		t.Errorf("gh pr merge was given %q", call.Args)
	}
	if got := timeless(ok(t, "task", "show", "1")); !regexp.MustCompile(`status +Done\n`).MatchString(got) {
		t.Errorf("the task after the merge:\n%s", got)
	}
}

func TestThePullRequestIsPrintedAsJSONAndGitHubsTextAsText(t *testing.T) {
	dir, _, fake := cardOfShop(t)
	downThePack(t, dir)
	var opened core.PullRequest
	if err := json.Unmarshal([]byte(ok(t, "pr", "open", "1", "--json")), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Number != 1 || opened.Status.State != "open" || opened.TestRun == nil {
		t.Errorf("the JSON of open is %+v", opened)
	}

	// What GitHub says is text from outside: a title that would move the
	// cursor is printed as text.
	fake.Change(func(f *fakegh.Forge) { f.PR(1).Title = "api: total\x1b[2J" })
	shown := ok(t, "pr", "show", "1")
	if strings.Contains(shown, "\x1b") || !strings.Contains(shown, `title      api: total\x1b[2J`) {
		t.Errorf("the title from GitHub is printed as\n%s", shown)
	}
	var asJSON core.PullRequest
	if err := json.Unmarshal([]byte(ok(t, "pr", "show", "1", "--json")), &asJSON); err != nil {
		t.Fatal(err)
	}
	if asJSON.GitHub == nil || asJSON.GitHub.Title != "api: total\x1b[2J" || asJSON.Subject != "api: total\x1b[2J (#1)" {
		t.Errorf("the JSON of show is %+v", asJSON)
	}
}
