package clone

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/gittest"
)

// fetched is a clone that holds the main branch of a repository.
func fetched(t *testing.T) (c Clone, repo *gittest.Repo, head string) {
	t.Helper()
	repo, head = origin(t)
	c = cloneOf(t, repo)
	if _, err := c.Fetch(context.Background(), "main"); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	return c, repo, head
}

func TestTheHeadOfABranchIsTheCommitItWasFetchedAt(t *testing.T) {
	c, repo, head := fetched(t)
	ctx := context.Background()
	if got, err := c.Head(ctx, "main"); err != nil || got != head {
		t.Errorf("Head = %q, %v, want %s", got, err, head)
	}
	// A commit origin has since is not seen until it is fetched.
	repo.Write("later.txt", "later\n")
	repo.Commit("third")
	if got, err := c.Head(ctx, "main"); err != nil || got != head {
		t.Errorf("after origin moved on, Head = %q, %v, want %s still", got, err, head)
	}
	for _, branch := range []string{"side", "", "no-such-branch"} {
		if got, err := c.Head(ctx, branch); err == nil {
			t.Errorf("the head of %q, which was not fetched, is %q", branch, got)
		}
	}
}

func TestAWorktreeHoldsTheFilesOfACommitOnNoBranch(t *testing.T) {
	c, _, head := fetched(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "checks", "tree")

	if err := c.AddWorktree(ctx, dir, head); err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	for file, want := range map[string]string{"README.md": "# widgets\n", "api/main.py": "print('widgets')\n", "web/src/App.jsx": "export default () => null\n"} {
		if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file))); err != nil || string(got) != want {
			t.Errorf("%s holds %q (err %v), want %q", file, got, err, want)
		}
	}
	if got := gittest.Run(t, dir, "rev-parse", "HEAD"); got != head {
		t.Errorf("the working tree is at %s, want %s", got, head)
	}
	if got := gittest.Run(t, dir, "branch", "--show-current"); got != "" {
		t.Errorf("the working tree is on the branch %q, want none", got)
	}
	if got := gittest.Run(t, dir, "status", "--porcelain"); got != "" {
		t.Errorf("a fresh working tree has changes:\n%s", got)
	}
	// The clone gained no branch by it.
	if refs := gitIn(t, c, "for-each-ref", "--format=%(refname)"); refs != "refs/remotes/origin/main" {
		t.Errorf("the clone holds the refs\n%s\nwant only refs/remotes/origin/main", refs)
	}

	// A folder that is there already is not written over.
	if err := c.AddWorktree(ctx, dir, head); err == nil {
		t.Error("a second working tree was made in the folder of the first")
	}
	for _, bad := range []struct{ dir, commit string }{{dir + "-2", "main"}, {dir + "-2", "--force"}, {"relative", head}} {
		if err := c.AddWorktree(ctx, bad.dir, bad.commit); err == nil {
			t.Errorf("a working tree was made in %q at %q", bad.dir, bad.commit)
		}
	}
}

func TestARemovedWorktreeIsGoneWithWhatWasPutInItAndForgotten(t *testing.T) {
	c, _, head := fetched(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "tree")
	if err := c.AddWorktree(ctx, dir, head); err != nil {
		t.Fatal(err)
	}
	// What a recipe leaves: installed files, a copied secret, an edit.
	for file, content := range map[string]string{"api/.venv/bin/python": "#!/bin/sh\n", "api/.env": "TOKEN=x\n", "README.md": "# changed\n"} {
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := c.RemoveWorktree(ctx, dir); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder of the working tree is still there (err %v)", err)
	}
	if listed := gitIn(t, c, "worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		t.Errorf("the clone still lists the working tree:\n%s", listed)
	}
	// Removing it again, or one that never was, is no error, and the folder
	// can be used anew.
	if err := c.RemoveWorktree(ctx, dir); err != nil {
		t.Errorf("removing a working tree that is gone: %v", err)
	}
	if err := c.AddWorktree(ctx, dir, head); err != nil {
		t.Errorf("a new working tree in the folder of a removed one: %v", err)
	}
	if err := c.RemoveWorktree(ctx, "relative"); err == nil {
		t.Error("a working tree given by half a path was removed")
	}
}

// A folder whose working tree was left behind, by a program that was killed,
// is removed like any other.
func TestAWorktreeTheCloneForgotIsStillRemoved(t *testing.T) {
	c, _, head := fetched(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "tree")
	if err := c.AddWorktree(ctx, dir, head); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(c.Dir(), "worktrees")); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveWorktree(ctx, dir); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there (err %v)", err)
	}
}

func TestExcludedFilesAreNotSeenAsNewInAWorktree(t *testing.T) {
	c, _, head := fetched(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "tree")
	if err := c.AddWorktree(ctx, dir, head); err != nil {
		t.Fatal(err)
	}
	put := func(file string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Names git would read as patterns or as comments, were they not escaped.
	excluded := []string{"api/.env", "#notes", "!keep", "api/it's [1]"}
	// Windows drops the spaces at the end of a file name, so no file there
	// can be named with one.
	if runtime.GOOS != "windows" {
		excluded = append(excluded, "web/a b ")
	}
	// Folders named as the tools name theirs, where the tools write
	// nothing, are the project's own and are seen.
	others := []string{"web/.env", "api/.envx", "sub/api/.env", "api/it's 1", "notes",
		"pkg/target/new.go", "target/new.go", "web/.metrics/notes.md", "web/target/coverage/lcov.info"}
	for _, file := range append(append([]string{}, excluded...), others...) {
		put(file)
	}
	// What the quality tools write is passed over whatever the list: at the
	// top, and the cover profile of a Go module in its folder.
	for _, file := range []string{".metrics/crap.edn", ".metrics/mutate/a.edn", "target/coverage/go/coverage.out",
		"target/coverage/python/api/lcov.info", "target/mutator-backup/api/app/main.py", "target/mutation-workers/run-1/api/app/main.py",
		"api/target/coverage/go/coverage.out", "services/billing/api/target/coverage/go/coverage.out"} {
		put(file)
	}

	if err := c.SetExcluded(excluded); err != nil {
		t.Fatalf("SetExcluded: %v", err)
	}
	// seen is the files git shows as new, each by its exact path.
	seen := func() []string {
		t.Helper()
		var files []string
		for _, entry := range strings.Split(gittest.Run(t, dir, "status", "--porcelain", "-z", "--untracked-files=all"), "\x00") {
			if file, isNew := strings.CutPrefix(entry, "?? "); isNew {
				files = append(files, file)
			}
		}
		slices.Sort(files)
		return files
	}
	slices.Sort(others)
	if got := seen(); !slices.Equal(got, others) {
		t.Errorf("git sees as new\n%q\nwant only what was not excluded\n%q", got, others)
	}
	// An "add everything" leaves the excluded files out.
	gittest.Run(t, dir, "add", "--all")
	staged := strings.Split(gittest.Run(t, dir, "diff", "--cached", "--name-only", "-z"), "\x00")
	slices.Sort(staged)
	if staged = slices.DeleteFunc(staged, func(file string) bool { return file == "" }); !slices.Equal(staged, others) {
		t.Errorf("git add --all staged\n%q\nwant only what was not excluded\n%q", staged, others)
	}
	gittest.Run(t, dir, "reset", "--quiet")

	// A new list takes the place of the old one.
	if err := c.SetExcluded(nil); err != nil {
		t.Fatal(err)
	}
	all := append(append([]string{}, excluded...), others...)
	slices.Sort(all)
	if got := seen(); !slices.Equal(got, all) {
		t.Errorf("with nothing excluded git sees as new\n%q\nwant\n%q", got, all)
	}
	for _, bad := range []string{"", "a\nb", "a\x00b"} {
		if err := c.SetExcluded([]string{bad}); err == nil {
			t.Errorf("%q was written as a file git passes over", bad)
		}
	}
}
