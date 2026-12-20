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
	return cardOfShopLinted(t, printsFile(".env"))
}

// cardOfShopLinted is cardOfShop with the lint command of the recipe given.
func cardOfShopLinted(t *testing.T, lint string) (dir string, origin *gittest.Repo, fake *fakegh.Fake) {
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
		Path: "api", Test: []string{hasFile(".env")}, Lint: []string{lint},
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

// inFolder runs do in a folder, and comes back to the folder it was run
// in.
//
// It changes folder with os.Chdir and not t.Chdir, which holds the folder
// it leaves open until the test ends, and Windows removes no folder held
// so: the card's worktree could not be removed when its pull request is
// merged.
func inFolder(t *testing.T, dir string, do func()) {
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
	do()
}

// downThePack hands the card down the two-pack with the helper commands its
// roles run, each role changing the service.
func downThePack(t *testing.T, dir string) {
	t.Helper()
	inFolder(t, dir, func() {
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
	})
}

// downThePackAdding is downThePack whose first role also commits a file
// the recipe copies, and whose last one takes it out again.
func downThePackAdding(t *testing.T, dir, file string) {
	t.Helper()
	inFolder(t, dir, func() {
		for _, turn := range []struct{ role, to string }{{"coder", "cleaner"}, {"cleaner", "coder"}} {
			t.Setenv("SWARMFORGE_ROLE", turn.role)
			ok(t, "handoff", "ready")
			if turn.role == "coder" {
				if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(file)), []byte("KEY=written-by-a-role\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				gittest.Run(t, dir, "add", "--force", file)
			} else {
				gittest.Run(t, dir, "rm", "--quiet", "--cached", file)
			}
			roleCommit(t, dir, "notes-"+turn.role+".txt", turn.role+"\n")
			writeDraft(t, dir, "handoff.txt", "type: git_handoff\nto: "+turn.to+"\n")
			ok(t, "handoff", "send", "tmp/handoff.txt")
			ok(t, "handoff", "send", "tmp/handoff.txt")
		}
	})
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
  Send back              This card has no pull request.
  Update from base       This card has no pull request.
  Stop opening           This program is not opening the pull request of this card.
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

Pushing the branch alamino/1-keep-the-total and opening the pull request on GitHub.

Opened pull request #1 of task 1: https://github.com/acme/shop/pull/1

Task 1: pull request #1 of acme/shop, In review
  address   https://github.com/acme/shop/pull/1
  branch    alamino/1-keep-the-total into main
  shown     COMMIT, the commit alamino tested
  opened    WHEN
  test run  every command of the recipe passed on COMMIT

alamino pr show 1 asks GitHub how it stands now.

You can
  Send back         alamino pr send-back 1 <comment>
  Update from base  alamino pr update 1

You cannot
  Update the pull request  This card has its pull request already: #1, and it shows the head of the card's branch.
  Approve                  GitHub was not asked how this pull request stands now: show it first.
  Stop opening             This program is not opening the pull request of this card.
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

You can
  Send back         alamino pr send-back 1 <comment>
  Update from base  alamino pr update 1

You cannot
  Update the pull request  This card has its pull request already: #1, and it shows the head of the card's branch.
  Approve                  On GitHub 1 check has not finished yet.
  Stop opening             This program is not opening the pull request of this card.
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
  Send back              This pull request is merged.
  Update from base       This pull request is merged.
  Stop opening           This program is not opening the pull request of this card.
`)
	call, _ := fake.Last("pr", "merge")
	if !slices.Contains(call.Args, "--match-head-commit="+head) || !slices.Contains(call.Args, "--subject=api: Keep the total (#1)") {
		t.Errorf("gh pr merge was given %q", call.Args)
	}
	if got := timeless(ok(t, "task", "show", "1")); !regexp.MustCompile(`status +Merged\n`).MatchString(got) {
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

	// Without --yes, approve prints what it would merge as JSON too.
	var wouldMerge core.PullRequest
	printed := ok(t, "pr", "approve", "1", "--json")
	if err := json.Unmarshal([]byte(printed), &wouldMerge); err != nil {
		t.Fatalf("approve --json printed what is not JSON: %v\n%s", err, printed)
	}
	if wouldMerge.Subject != "api: total\x1b[2J (#1)" || wouldMerge.Shown == "" || wouldMerge.MergedAt != nil {
		t.Errorf("the JSON of approve without --yes is %+v", wouldMerge)
	}
	if _, merged := fake.Last("pr", "merge"); merged {
		t.Error("approve --json without --yes merged")
	}
}

func TestThePullRequestOfACardIsShownInTheStatus(t *testing.T) {
	// cardLine is the line of steps of the card of task 1, and row its row
	// in the table of the lanes.
	cardLine := func(printed string) string {
		_, after, _ := strings.Cut(printed, "    1  Keep the total\n       ")
		line, _, _ := strings.Cut(after, "\n")
		return line
	}
	row := regexp.MustCompile(`(?m)^  1 +(\S+) +(.+?)  +\S.*  Keep the total$`)

	t.Run("in review and waiting for approval", func(t *testing.T) {
		dir, _, _ := cardOfShop(t)
		downThePack(t, dir)
		if got := cardLine(ok(t, "status")); got != "[x] coder  [x] cleaner  [>] Pull request  [ ] Approve" {
			t.Errorf("before it is opened the line is %q", got)
		}
		ok(t, "pr", "open", "1")
		printed := ok(t, "status")
		if got := cardLine(printed); got != "[x] coder  [x] cleaner  [x] Pull request  [?] Approve" {
			t.Errorf("in review the line is %q", got)
		}
		if found := row.FindStringSubmatch(printed); found == nil || found[2] != "In review" {
			t.Errorf("the row of the task is %q in\n%s", found, printed)
		}
		if !strings.HasPrefix(printed, "Waiting on you\n  shop  task 1  Keep the total\n    Approval: Pull request #1 waits for your approval.\n") {
			t.Errorf("what waits on you is not the approval:\n%s", printed)
		}
		if shown := ok(t, "task", "show", "1"); !regexp.MustCompile(`(?m)^  Approve +alamino pr approve 1$`).MatchString(shown) {
			t.Errorf("task show does not offer Approve:\n%s", shown)
		}
	})

	t.Run("approve blocked", func(t *testing.T) {
		dir, _, _ := cardOfShopLinted(t, hasFile("no-such-file"))
		downThePack(t, dir)
		ok(t, "pr", "open", "1")
		printed := ok(t, "status")
		if got := cardLine(printed); got != "[x] coder  [x] cleaner  [x] Pull request  [>] Approve" {
			t.Errorf("blocked, the line is %q", got)
		}
		blocked := "The app's own run of the recipe on the commit shown did not pass: 1 test or lint command failed."
		if !strings.Contains(printed, "       Approve: "+blocked+"\n") || strings.Contains(printed, "Waiting on you") {
			t.Errorf("the status of a blocked approval:\n%s", printed)
		}
		if shown := ok(t, "task", "show", "1"); !regexp.MustCompile(`(?m)^  Approve +` + regexp.QuoteMeta(blocked) + `$`).MatchString(shown) {
			t.Errorf("task show does not say why Approve is disabled:\n%s", shown)
		}
	})

	t.Run("a copied file", func(t *testing.T) {
		dir, _, _ := cardOfShop(t)
		downThePackAdding(t, dir, "api/.env")
		printed := ok(t, "status")
		if got := cardLine(printed); got != "[x] coder  [x] cleaner  [!] Pull request  [ ] Approve" {
			t.Errorf("with a copied file the line is %q", got)
		}
		if !strings.Contains(printed, "Failed: The pull request could not be opened.\n      A commit of the card's branch adds api/.env") {
			t.Errorf("the status does not say why the pull request was not opened:\n%s", printed)
		}
	})

	t.Run("merged", func(t *testing.T) {
		dir, _, _ := cardOfShop(t)
		downThePack(t, dir)
		ok(t, "pr", "open", "1")
		ok(t, "pr", "approve", "1", "--yes")
		printed := ok(t, "status")
		if found := row.FindStringSubmatch(printed); found == nil || found[1] != "Done" || found[2] != "Merged" {
			t.Errorf("the row of the merged task is %q in\n%s", found, printed)
		}
		if strings.Contains(printed, "Cards") || strings.Contains(printed, "Waiting on you") {
			t.Errorf("a merged card is still listed as open:\n%s", printed)
		}
	})
}

func TestAMergeThatWorkedExitsZeroAndSaysWhatWasLeft(t *testing.T) {
	dir, _, _ := cardOfShop(t)
	downThePack(t, dir)
	ok(t, "pr", "open", "1")
	// A tag of alamino's clone keeps a commit the card's branch does not
	// hold, so the cleanup after the merge refuses to move it.
	home, err := paths.New()
	if err != nil {
		t.Fatal(err)
	}
	bare := home.CloneDir("1")
	head := gittest.Run(t, bare, "rev-parse", "refs/heads/alamino/1-keep-the-total")
	stray := gittest.Run(t, bare, "-c", "user.name=Someone", "-c", "user.email=someone@example.invalid",
		"commit-tree", "-p", head, "-m", "elsewhere", head+"^{tree}")
	gittest.Run(t, bare, "update-ref", "refs/tags/archive/alamino/1-keep-the-total", stray)

	merged := prSettled(ok(t, "pr", "approve", "1", "--yes"))
	if !strings.HasPrefix(merged, "Merged pull request #1 into main as COMMIT: api: Keep the total (#1)\n\n"+
		"Pull request #1 was merged as COMMIT, but what follows the merge was not finished: ") ||
		!strings.Contains(merged, "Showing the pull request again finishes it.\nRun alamino pr show 1.\n") {
		t.Errorf("approve printed\n%s", merged)
	}
	// Once what held it back is gone, the next show finishes it.
	gittest.Run(t, bare, "update-ref", "-d", "refs/tags/archive/alamino/1-keep-the-total")
	var asJSON core.PullRequest
	if err := json.Unmarshal([]byte(ok(t, "pr", "show", "1", "--json")), &asJSON); err != nil {
		t.Fatal(err)
	}
	if asJSON.Status.State != "merged" || asJSON.Unfinished != "" {
		t.Errorf("after the merge the pull request is %+v", asJSON)
	}
}
