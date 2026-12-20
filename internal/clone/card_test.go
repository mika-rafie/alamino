package clone

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/gittest"
)

const cardBranch = "alamino/1-total"

// worked is a clone with a card's branch that has two commits of its own, in
// a working tree: the first adds two files, the second changes one of them,
// removes the other and adds a third.
func worked(t *testing.T) (c Clone, repo *gittest.Repo, base, head string) {
	t.Helper()
	c, repo, base, head, _ = workedIn(t)
	return c, repo, base, head
}

// workedIn is worked, with the folder of the branch's working tree.
func workedIn(t *testing.T) (c Clone, repo *gittest.Repo, base, head, dir string) {
	t.Helper()
	c, repo, base = fetched(t)
	dir = filepath.Join(t.TempDir(), "cards", "1")
	if err := c.AddBranchWorktree(context.Background(), dir, cardBranch, base); err != nil {
		t.Fatalf("AddBranchWorktree: %v", err)
	}
	write := func(file, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(message string) {
		t.Helper()
		gittest.Run(t, dir, "add", "--all")
		gittest.Run(t, dir, "-c", "user.name=Role", "-c", "user.email=role@example.invalid", "commit", "--quiet", "-m", message)
	}
	write("api/total.py", "def total(a, b):\n    return a + b\n")
	write("api/.env", "KEY=value\n")
	commit("add the total")
	write("api/total.py", "def total(a, b, c=0):\n    return a + b + c\n")
	write("web/logo.bin", "\x00\x01\x02")
	if err := os.Remove(filepath.Join(dir, "api", ".env")); err != nil {
		t.Fatal(err)
	}
	commit("a third number")
	return c, repo, base, gittest.Run(t, dir, "rev-parse", "HEAD"), dir
}

func TestTheDiffOfTwoCommitsCountsTheLinesOfEachFile(t *testing.T) {
	c, _, base, head := worked(t)
	ctx := context.Background()

	got, err := c.Diff(ctx, base, head)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	want := []FileChange{
		{Path: "api/total.py", Added: 2},
		{Path: "web/logo.bin", Binary: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff = %+v, want %+v", got, want)
	}
	if same, err := c.Diff(ctx, head, head); err != nil || len(same) != 0 {
		t.Errorf("the diff of a commit with itself is %+v, %v", same, err)
	}
	between, err := c.Between(ctx, base, head)
	if err != nil || !slices.Equal(between, []string{"api/total.py", "web/logo.bin"}) {
		t.Errorf("Between = %v, %v", between, err)
	}
	// What base changed since the card parted from it is nothing, and what
	// the card changed since is what it changed.
	if since, err := c.ChangedSince(ctx, head, base); err != nil || len(since) != 0 {
		t.Errorf("ChangedSince of the base = %v, %v", since, err)
	}
	if since, err := c.ChangedSince(ctx, base, head); err != nil || !slices.Equal(since, between) {
		t.Errorf("ChangedSince of the head = %v, %v, want %v", since, err, between)
	}
	if ids, err := c.Commits(ctx, base, head); err != nil || len(ids) != 2 || ids[0] != head {
		t.Errorf("Commits = %v, %v, want 2, the head first", ids, err)
	}
	if ids, err := c.Commits(ctx, head, base); err != nil || len(ids) != 0 {
		t.Errorf("Commits the other way = %v, %v, want none", ids, err)
	}
}

func TestTouchedNamesAFileThatACommitAddedAndALaterOneRemoved(t *testing.T) {
	c, _, base, head := worked(t)
	ctx := context.Background()

	got, err := c.Touched(ctx, base, head)
	if err != nil {
		t.Fatalf("Touched: %v", err)
	}
	slices.Sort(got)
	// api/.env is in no file of the final diff, and a push would still send
	// the commit that holds it.
	if want := []string{"api/.env", "api/total.py", "web/logo.bin"}; !slices.Equal(got, want) {
		t.Errorf("Touched = %v, want %v", got, want)
	}
	if none, err := c.Touched(ctx, head, head); err != nil || len(none) != 0 {
		t.Errorf("no commit touched %v, %v", none, err)
	}
	// The commits one by one name what the range does.
	ids, err := c.Commits(ctx, base, head)
	if err != nil {
		t.Fatal(err)
	}
	by, err := c.TouchedBy(ctx, ids...)
	slices.Sort(by)
	if err != nil || !slices.Equal(by, got) {
		t.Errorf("TouchedBy = %v, %v, want %v", by, err, got)
	}
	if first, err := c.TouchedBy(ctx, ids[1]); err != nil || !slices.Equal(first, []string{"api/.env", "api/total.py"}) {
		t.Errorf("TouchedBy of the first commit alone = %v, %v", first, err)
	}
	if none, err := c.TouchedBy(ctx); err != nil || len(none) != 0 {
		t.Errorf("TouchedBy of no commit = %v, %v", none, err)
	}
}

func TestWhatReadsCommitsRefusesWhatIsNotACommitID(t *testing.T) {
	c, _, base, _ := worked(t)
	ctx := context.Background()
	for _, bad := range []string{"", "main", cardBranch, "--output=/tmp/x", base[:12]} {
		if _, err := c.Diff(ctx, base, bad); err == nil {
			t.Errorf("Diff read %q", bad)
		}
		if _, err := c.Diff(ctx, bad, base); err == nil {
			t.Errorf("Diff read %q as its base", bad)
		}
		if _, err := c.Between(ctx, bad, base); err == nil {
			t.Errorf("Between read %q", bad)
		}
		if _, err := c.ChangedSince(ctx, bad, base); err == nil {
			t.Errorf("ChangedSince read %q", bad)
		}
		if _, err := c.Touched(ctx, bad, base); err == nil {
			t.Errorf("Touched read %q", bad)
		}
		if _, err := c.Commits(ctx, base, bad); err == nil {
			t.Errorf("Commits read %q", bad)
		}
		if _, err := c.TouchedBy(ctx, base, bad); err == nil {
			t.Errorf("TouchedBy read %q", bad)
		}
		if err := c.Push(ctx, cardBranch, bad); err == nil {
			t.Errorf("Push sent %q", bad)
		}
	}
}

func TestAPushSendsTheCommitToOriginAsItsBranchAndForcesNothing(t *testing.T) {
	c, repo, base, head := worked(t)
	ctx := context.Background()

	if err := c.Push(ctx, cardBranch, head); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if got := repo.Git("rev-parse", "refs/heads/"+cardBranch); got != head {
		t.Errorf("origin has the branch at %s, want %s", got, head)
	}
	// Again is nothing new, and no error.
	if err := c.Push(ctx, cardBranch, head); err != nil {
		t.Errorf("a second push of the same commit: %v", err)
	}
	// Origin's other branches and its tag are where they were.
	if got := repo.Git("rev-parse", "main"); got != base {
		t.Errorf("main of origin moved to %s", got)
	}
	if got := repo.Git("for-each-ref", "--format=%(refname)"); got != "refs/heads/"+cardBranch+"\nrefs/heads/main\nrefs/heads/side\nrefs/tags/v1" {
		t.Errorf("origin holds the refs\n%s", got)
	}

	// A branch origin has further on is not taken back.
	if err := c.Push(ctx, cardBranch, base); err == nil {
		t.Error("a push of an earlier commit went through")
	}
	if got := repo.Git("rev-parse", "refs/heads/"+cardBranch); got != head {
		t.Errorf("after a push of an earlier commit origin has the branch at %s, want %s still", got, head)
	}
	repo.Git("checkout", "--quiet", cardBranch)
	repo.Write("elsewhere.txt", "from someone else\n")
	other := repo.Commit("someone else's commit")
	repo.Git("checkout", "--quiet", "main")
	repo.Git("update-ref", "refs/heads/"+cardBranch, repo.Git("commit-tree", "-p", base, "-m", "another history", other+"^{tree}"))
	moved := repo.Git("rev-parse", "refs/heads/"+cardBranch)
	err := c.Push(ctx, cardBranch, head)
	if err == nil {
		t.Fatal("a push over a branch with another history went through")
	}
	if got := repo.Git("rev-parse", "refs/heads/"+cardBranch); got != moved {
		t.Errorf("the refused push moved origin's branch to %s", got)
	}
	if !strings.Contains(err.Error(), "push the branch "+cardBranch+" to origin") {
		t.Errorf("the error does not say what was tried: %v", err)
	}

	for _, bad := range []string{"", "-f", "a..b", "a b"} {
		if err := c.Push(ctx, bad, head); err == nil {
			t.Errorf("a push to the branch %q went through", bad)
		}
	}
}

func TestAFailedPushNamesNoFolderOfTheHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("this machine names no home folder")
	}
	c, _, _, head := worked(t)
	ctx := context.Background()
	// An origin under the home that is not there: git names the folder when
	// it fails.
	gone := filepath.Join(home, "alamino-test-no-such-folder", "secret-project.git")
	gitIn(t, c, "remote", "set-url", "origin", "https://user:hunter2@example.invalid/"+filepath.ToSlash(gone))
	gitIn(t, c, "config", "url."+filepath.ToSlash(gone)+".insteadOf", "https://user:hunter2@example.invalid/"+filepath.ToSlash(gone))

	err = c.Push(ctx, cardBranch, head)
	if err == nil {
		t.Fatal("a push to an origin that is not there went through")
	}
	for _, secret := range []string{home, filepath.ToSlash(home), "hunter2"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error shows %q:\n%v", secret, err)
		}
	}
	// The rest of what git said is still there, so the test is of an error
	// that did name the folder.
	if !strings.Contains(err.Error(), "secret-project.git") {
		t.Errorf("the error no longer says which repository git could not reach: %v", err)
	}
}

func TestAnArchivedBranchIsKeptUnderATagAndThenDeleted(t *testing.T) {
	c, repo, base, head, dir := workedIn(t)
	ctx := context.Background()
	if err := c.Push(ctx, cardBranch, head); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if got := gitIn(t, c, "rev-parse", "refs/remotes/origin/"+cardBranch); got != head {
		t.Fatalf("the clone noted origin's branch at %s", got)
	}
	tag := "refs/tags/archive/" + cardBranch

	// A branch that is not archived is not deleted.
	if err := c.DeleteBranch(ctx, cardBranch); err == nil {
		t.Fatal("a branch nothing else keeps was deleted")
	}
	if got, err := c.BranchHead(ctx, cardBranch); err != nil || got != head {
		t.Fatalf("after the refusal BranchHead = %q, %v", got, err)
	}

	kept, ok, err := c.Archive(ctx, cardBranch)
	if err != nil || !ok || kept != head {
		t.Fatalf("Archive = %q, %v, %v, want %s", kept, ok, err, head)
	}
	if got := gitIn(t, c, "rev-parse", tag); got != head {
		t.Errorf("the tag is at %s, want %s", got, head)
	}
	if ArchiveTag(cardBranch) != "archive/"+cardBranch {
		t.Errorf("ArchiveTag = %q", ArchiveTag(cardBranch))
	}
	// The working tree of the branch goes first, as a card's does.
	if err := c.RemoveWorktree(ctx, dir); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	if err := c.DeleteBranch(ctx, cardBranch); err != nil {
		t.Fatalf("DeleteBranch: %v", err)
	}
	refs := gitIn(t, c, "for-each-ref", "--format=%(refname)")
	if refs != "refs/remotes/origin/main\n"+tag {
		t.Errorf("the clone holds the refs\n%s\nwant main of origin and the tag", refs)
	}
	// The commits are still read from the tag.
	if ids, err := c.Commits(ctx, base, head); err != nil || len(ids) != 2 {
		t.Errorf("after the branch went, Commits = %v, %v", ids, err)
	}

	// Both again change nothing.
	kept, ok, err = c.Archive(ctx, cardBranch)
	if err != nil || !ok || kept != head {
		t.Errorf("Archive again = %q, %v, %v, want %s", kept, ok, err, head)
	}
	if err := c.DeleteBranch(ctx, cardBranch); err != nil {
		t.Errorf("DeleteBranch again: %v", err)
	}
	if again := gitIn(t, c, "for-each-ref", "--format=%(refname)"); again != refs {
		t.Errorf("a second time left the refs\n%s", again)
	}
	// Origin was not asked anything: its branch is where the push left it.
	if got := repo.Git("rev-parse", "refs/heads/"+cardBranch); got != head {
		t.Errorf("origin's branch is at %s", got)
	}

	// A branch the clone never had is not archived, and deleting it is
	// nothing.
	if kept, ok, err := c.Archive(ctx, "alamino/2-other"); err != nil || ok || kept != "" {
		t.Errorf("Archive of a branch that never was = %q, %v, %v", kept, ok, err)
	}
	if err := c.DeleteBranch(ctx, "alamino/2-other"); err != nil {
		t.Errorf("DeleteBranch of a branch that never was: %v", err)
	}
	for _, bad := range []string{"", "-d", "a..b", "a b"} {
		if _, _, err := c.Archive(ctx, bad); err == nil {
			t.Errorf("the branch %q was archived", bad)
		}
		if err := c.DeleteBranch(ctx, bad); err == nil {
			t.Errorf("the branch %q was deleted", bad)
		}
	}
}

func TestAnArchiveTagFollowsItsBranchAndNeverDropsACommit(t *testing.T) {
	c, _, base, head := worked(t)
	ctx := context.Background()
	tag := "refs/tags/archive/" + cardBranch

	// A tag at an earlier commit of the branch, as an archive that was cut
	// short would leave after the branch moved on, follows it.
	gitIn(t, c, "update-ref", tag, base)
	if kept, ok, err := c.Archive(ctx, cardBranch); err != nil || !ok || kept != head {
		t.Fatalf("Archive = %q, %v, %v, want %s", kept, ok, err, head)
	}
	if got := gitIn(t, c, "rev-parse", tag); got != head {
		t.Errorf("the tag is at %s, want %s", got, head)
	}

	// A tag that keeps a commit the branch does not hold is left, and so is
	// the branch.
	other := gitIn(t, c, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit-tree", "-p", base, "-m", "another history", head+"^{tree}")
	gitIn(t, c, "update-ref", tag, other)
	if _, _, err := c.Archive(ctx, cardBranch); err == nil {
		t.Error("a tag that kept another commit was moved")
	}
	if got := gitIn(t, c, "rev-parse", tag); got != other {
		t.Errorf("the tag moved to %s", got)
	}
	if err := c.DeleteBranch(ctx, cardBranch); err == nil {
		t.Error("a branch its tag does not keep was deleted")
	}
	if got, err := c.BranchHead(ctx, cardBranch); err != nil || got != head {
		t.Errorf("BranchHead = %q, %v, want %s", got, err, head)
	}
}
