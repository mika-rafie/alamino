package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
)

func TestACardIsSentBackFromItsPullRequestAndThePullRequestBroughtUpToDate(t *testing.T) {
	dir, origin, fake := cardOfShop(t)
	t.Chdir(t.TempDir())
	downThePack(t, dir)
	ok(t, "pr", "open", "1")
	where(t, "an open pull request", "Pull request #1 waits for your approval: alamino pr approve 1")

	// The comment can hold what a terminal or a shell would obey: it is
	// passed on as typed, and printed as text.
	comment := "Keep the old endpoint \x1b[2J; $(echo no) `echo no` | cat\n\n<b>as typed</b>"
	same(t, "send-back", prSettled(okWith(t, comment, "pr", "send-back", "1", "-")), `Commented on pull request #1 and sent task 1 back to its pack. It goes down the pack again where the cards run: in the app, or with alamino card run.

Task 1: pull request #1 of acme/shop, In review
  address   https://github.com/acme/shop/pull/1
  branch    alamino/1-keep-the-total into main
  shown     COMMIT, the commit alamino tested
  opened    WHEN
  test run  every command of the recipe passed on COMMIT

alamino pr show 1 asks GitHub how it stands now.

You cannot
  Update the pull request  The card has not gone down its whole pack: a role has work waiting or in process.
  Approve                  A role of this card has it again, so what the pull request holds is not settled.
  Send back                A role of this card has it now: it goes back to its pack only once that role is through.
  Update from base         A role of this card has it now: it goes back to its pack only once that role is through.
  Stop opening             This program is not opening the pull request of this card.
`)
	if call, sent := fake.Last("pr", "comment"); !sent || call.Stdin != comment {
		t.Fatalf("gh pr comment was given %+v", call)
	}
	same(t, "a second send-back", refused(t, "pr", "send-back", "1", "Again."),
		"alamino: Send back is not possible for task 1. A role of this card has it now: it goes back to its pack only once that role is through.\n")

	// The card goes down its pack again, and its pull request is brought up
	// to date.
	downThePack(t, dir)
	where(t, "a card that went down its pack again", "Pull request #1 waits to be updated with the card's new commits: alamino pr open 1")
	head := gittest.Run(t, dir, "rev-parse", "HEAD")
	if shown := ok(t, "pr", "show", "1"); !strings.Contains(shown, "  Update the pull request  alamino pr open 1\n") ||
		!regexp.MustCompile(`\n  Approve +The card's branch is at `+head[:12]+`, which the pull request does not show yet`).MatchString(shown) {
		t.Errorf("before it is brought up to date the pull request shows\n%s", shown)
	}
	updated := prSettled(ok(t, "pr", "open", "1"))
	if !strings.Contains(updated, "\nPull request #1 of task 1 shows COMMIT now: https://github.com/acme/shop/pull/1\n") {
		t.Errorf("open of an open pull request prints\n%s", updated)
	}
	if got := origin.Git("rev-parse", "refs/heads/alamino/1-keep-the-total"); got != head {
		t.Errorf("GitHub has the branch at %s, want %s", got, head)
	}

	// The default branch is the card's base already, and then it moves on.
	if first, _, _ := strings.Cut(prSettled(ok(t, "pr", "update", "1")), "\n"); first != "The branch of task 1 has commit COMMIT of main already: nothing was merged." {
		t.Errorf("update with nothing to merge prints %q first", first)
	}
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(key, "Person")
	}
	for _, key := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "person@example.invalid")
	}
	origin.Write("docs/later.md", "# Later\n")
	merged := origin.Commit("docs: a change on main")
	var done core.Update
	if err := json.Unmarshal([]byte(ok(t, "pr", "update", "1", "--json")), &done); err != nil {
		t.Fatal(err)
	}
	if done.Merged != merged || done.Made == "" || done.UpToDate || len(done.Conflicts) != 0 || done.PullRequest.Shown != done.Made {
		t.Errorf("the JSON of update is %+v", done)
	}
	if got := origin.Git("rev-parse", "refs/heads/alamino/1-keep-the-total"); got != done.Made {
		t.Errorf("GitHub has the branch at %s, want the merge %s", got, done.Made)
	}

	// A clean update says, as the opening does, when it pushes the merge.
	origin.Write("docs/later.md", "# Later, again\n")
	origin.Commit("docs: another change on main")
	if updated := ok(t, "pr", "update", "1"); !strings.Contains(updated, "\nPushing the branch alamino/1-keep-the-total and writing pull request #1 on GitHub again.\n") {
		t.Errorf("a clean update prints\n%s", updated)
	}

	// A merge whose pull request gh did not write again is shown by the
	// next update, which merges nothing.
	origin.Write("docs/later.md", "# Later, once more\n")
	origin.Commit("docs: one more change on main")
	fake.Change(func(f *fakegh.Forge) { f.Fail = map[string]string{"pr edit": "HTTP 502"} })
	if code, _, stderr := run(t, "pr", "update", "1"); code == 0 || !strings.Contains(stderr, "writing its title and text again failed") {
		t.Fatalf("an update whose pull request gh did not write ends with %d and prints %q", code, stderr)
	}
	fake.Change(func(f *fakegh.Forge) { f.Fail = nil })
	if updated := prSettled(ok(t, "pr", "update", "1")); !strings.Contains(updated, "\nThe branch of task 1 has commit COMMIT of main already, from an earlier update whose pull request was not brought up to date, so nothing was merged, and pull request #1 shows the branch now.\n") {
		t.Errorf("an update after one whose pull request was not written prints\n%s", updated)
	}
}

// where checks what task show says of where the card of task 1 stands,
// which alamino card run says of it too.
func where(t *testing.T, when, want string) {
	t.Helper()
	if shown := squeezed(ok(t, "task", "show", "1")); !strings.Contains(shown, "\n where "+want+"\n") {
		t.Errorf("%s: task show does not say where %q:\n%s", when, want, shown)
	}
}

func TestTheCommentOfASendBackComesFromOnePlace(t *testing.T) {
	dir, _, fake := cardOfShop(t)
	t.Chdir(t.TempDir())
	downThePack(t, dir)
	ok(t, "pr", "open", "1")
	file := filepath.Join(t.TempDir(), "review.md")
	if err := os.WriteFile(file, []byte("Read from the file.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"pr", "send-back", "1"}, "alamino: give the task and the comment, as the second argument, - for standard input, or with --file (1 arguments were given)\n"},
		{[]string{"pr", "send-back", "1", "Twice.", "--file", file}, "alamino: give the comment once: as the second argument or with --file\n"},
		{[]string{"pr", "send-back", "1", "--file", filepath.Join(t.TempDir(), "missing.md")}, ""},
		{[]string{"pr", "send-back", "1", "   \n"}, "alamino: the comment is empty: say what the roles are to change\n"},
	} {
		got := refused(t, c.args...)
		if c.want != "" && got != c.want {
			t.Errorf("alamino %s: %q, want %q", strings.Join(c.args, " "), got, c.want)
		}
	}
	if _, sent := fake.Last("pr", "comment"); sent {
		t.Fatal("a refused send-back reached gh pr comment")
	}
	ok(t, "pr", "send-back", "1", "--file", file)
	if call, _ := fake.Last("pr", "comment"); call.Stdin != "Read from the file." {
		t.Errorf("gh pr comment was given %q", call.Stdin)
	}
}

// okWith runs a command that must work, with a text on its standard input.
func okWith(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	code, stdout, stderr := runWith(t, stdin, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("alamino %s: code %d, stderr %q", strings.Join(args, " "), code, stderr)
	}
	return stdout
}
