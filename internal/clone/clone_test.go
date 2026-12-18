package clone

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mika-rafie/alamino/internal/gittest"
)

func TestMain(m *testing.M) {
	gittest.Main(m)
}

// origin is a repository with two commits on main, a second branch and a tag.
func origin(t *testing.T) (repo *gittest.Repo, head string) {
	t.Helper()
	repo = gittest.NewRepo(t)
	repo.Write("README.md", "# widgets\n")
	repo.Write("api/main.py", "print('widgets')\n")
	repo.Commit("first")
	repo.Git("tag", "v1")
	repo.Write("web/src/App.jsx", "export default () => null\n")
	head = repo.Commit("second")
	repo.Git("branch", "side")
	return repo, head
}

func cloneOf(t *testing.T, repo *gittest.Repo) Clone {
	t.Helper()
	c := At(filepath.Join(t.TempDir(), "clones", "1.git"))
	if err := c.Ensure(context.Background(), repo.Dir); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	return c
}

// gitIn runs git on the clone, as a person would to look at it.
func gitIn(t *testing.T, c Clone, args ...string) string {
	t.Helper()
	return gittest.Run(t, c.Dir(), append([]string{"--git-dir=" + c.Dir()}, args...)...)
}

func TestEnsureMakesABareCloneThatFetchesOneBranchAndNoTag(t *testing.T) {
	repo, head := origin(t)
	c := cloneOf(t, repo)
	ctx := context.Background()

	if got := gitIn(t, c, "rev-parse", "--is-bare-repository"); got != "true" {
		t.Errorf("the clone is bare: %s", got)
	}
	if got := gitIn(t, c, "remote", "get-url", "origin"); got != repo.Dir {
		t.Errorf("origin is %q, want %q", got, repo.Dir)
	}

	branch, err := c.DefaultBranch(ctx)
	if err != nil || branch != "main" {
		t.Fatalf("DefaultBranch = %q, %v, want main", branch, err)
	}
	commit, err := c.Fetch(ctx, branch)
	if err != nil || commit != head {
		t.Fatalf("Fetch = %q, %v, want %s", commit, err, head)
	}
	if refs := gitIn(t, c, "for-each-ref", "--format=%(refname)"); refs != "refs/remotes/origin/main" {
		t.Errorf("the clone holds the refs\n%s\nwant only refs/remotes/origin/main", refs)
	}
}

// Git packs a repository when it has grown enough, at the end of a fetch, and
// recent versions do it in a process that goes on after the command has
// returned. The clone does it before the fetch returns, so nothing is still
// writing into it while the app reads it or deletes it.
func TestAFetchThatMakesGitTidyTheCloneReturnsWhenThatIsDone(t *testing.T) {
	repo, _ := origin(t)
	c := cloneOf(t, repo)
	ctx := context.Background()
	for _, key := range []string{"gc.autoDetach", "maintenance.autoDetach"} {
		if got := gitIn(t, c, "config", "--get", key); got != "false" {
			t.Errorf("%s is %q in the clone, want false", key, got)
		}
	}

	// Every fetch keeps its pack, and a second pack is one too many: the
	// second fetch gives git a reason to tidy. Which way git tidies by
	// default depends on its version, so the test names the one every
	// version has, which leaves one pack.
	gitIn(t, c, "config", "fetch.unpackLimit", "1")
	gitIn(t, c, "config", "gc.autoPackLimit", "1")
	gitIn(t, c, "config", "maintenance.strategy", "gc")
	packs := func() []string {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(c.Dir(), "objects", "pack", "*.pack"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if _, err := c.Fetch(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if got := packs(); len(got) != 1 {
		t.Fatalf("the first fetch left %d packs, want 1: the test's setup does not hold", len(got))
	}
	repo.Write("api/more.py", "print('more')\n")
	head := repo.Commit("third")

	if commit, err := c.Fetch(ctx, "main"); err != nil || commit != head {
		t.Fatalf("Fetch = %q, %v, want %s", commit, err, head)
	}
	if got := packs(); len(got) != 1 {
		t.Errorf("the fetch returned with %d packs in the clone, want the 1 that the tidying leaves (%s)", len(got), gitIn(t, c, "version"))
	}
	for _, lock := range []string{"gc.pid", filepath.Join("objects", "maintenance.lock")} {
		if _, err := os.Stat(filepath.Join(c.Dir(), lock)); !os.IsNotExist(err) {
			t.Errorf("the fetch returned while %s was still there: git is still at work in the clone", lock)
		}
	}
}

func TestEnsureAgainKeepsWhatWasFetchedAndFollowsANewOrigin(t *testing.T) {
	repo, head := origin(t)
	c := cloneOf(t, repo)
	ctx := context.Background()
	if _, err := c.Fetch(ctx, "main"); err != nil {
		t.Fatal(err)
	}

	moved := gittest.NewRepo(t)
	moved.Git("pull", "--quiet", repo.Dir, "main")
	moved.Write("NEW.md", "moved\n")
	newHead := moved.Commit("third")

	if err := c.Ensure(ctx, moved.Dir); err != nil {
		t.Fatalf("Ensure again: %v", err)
	}
	if got := gitIn(t, c, "rev-parse", "refs/remotes/origin/main"); got != head {
		t.Errorf("Ensure moved the fetched branch to %s before any fetch", got)
	}
	if commit, err := c.Fetch(ctx, "main"); err != nil || commit != newHead {
		t.Errorf("Fetch from the new origin = %q, %v, want %s", commit, err, newHead)
	}
}

func TestEnsureRefusesAFolderThatHoldsSomethingElse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "1.git")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notes, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := At(dir).Ensure(context.Background(), "https://example.invalid/x.git"); err == nil {
		t.Error("a folder that is not a clone was taken for one")
	}
	if content, err := os.ReadFile(notes); err != nil || string(content) != "mine" {
		t.Errorf("the file that was there is now %q (err %v)", content, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the folder now holds %d entries, want the one that was there", len(entries))
	}
	if err := At(filepath.Join(t.TempDir(), "2.git")).Ensure(context.Background(), ""); err == nil {
		t.Error("a clone with no origin was made")
	}
}

func TestTheDefaultBranchIsTheOneOriginNames(t *testing.T) {
	repo := gittest.NewRepo(t)
	repo.Git("checkout", "--quiet", "-b", "trunk")
	repo.Write("a.txt", "a\n")
	repo.Commit("first")
	ctx := context.Background()

	if branch, err := cloneOf(t, repo).DefaultBranch(ctx); err != nil || branch != "trunk" {
		t.Errorf("DefaultBranch = %q, %v, want trunk", branch, err)
	}

	empty := gittest.NewRepo(t)
	if branch, err := cloneOf(t, empty).DefaultBranch(ctx); err == nil {
		t.Errorf("an origin with no commit gave the default branch %q", branch)
	}

	gone := cloneOf(t, repo)
	if err := gone.Ensure(ctx, filepath.Join(t.TempDir(), "no-such-repository")); err != nil {
		t.Fatal(err)
	}
	if branch, err := gone.DefaultBranch(ctx); err == nil {
		t.Errorf("an origin that cannot be reached gave the default branch %q", branch)
	}
}

func TestFilesAreTheFilesOfTheCommit(t *testing.T) {
	repo := gittest.NewRepo(t)
	repo.Write("README.md", "# widgets\n")
	repo.Write("api/main.py", "print('widgets')\n")
	repo.Write("web/src/App.jsx", "export default () => null\n")
	repo.Write("web/src/with space & $(echo).js", "// odd name\n")
	repo.Write("docs/caf\u00e9.md", "au lait\n")
	repo.Write("empty.txt", "")
	repo.Git("add", "--all")
	// A symbolic link and a submodule, written straight into the index so the
	// test needs neither on this system.
	target := repo.Git("hash-object", "-w", "README.md")
	repo.Git("update-index", "--add", "--cacheinfo", "120000,"+target+",link-to-readme")
	repo.Git("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("ab", 20)+",some-submodule")
	repo.Git("commit", "--quiet", "-m", "files")
	first := repo.Git("rev-parse", "HEAD")
	repo.Write("api/main.py", "print('changed')\n")
	repo.Write("later.txt", "later\n")
	repo.Commit("later")

	c := cloneOf(t, repo)
	ctx := context.Background()
	if _, err := c.Fetch(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	files, err := c.Files(ctx, first)
	if err != nil {
		t.Fatalf("Files: %v", err)
	}

	names := []string{"README.md", "api/main.py", "docs/caf\u00e9.md", "empty.txt", "web/src/App.jsx", "web/src/with space & $(echo).js"}
	if err := fstest.TestFS(files, names...); err != nil {
		t.Errorf("the files do not behave as a file system:\n%v", err)
	}
	var listed []string
	err = fs.WalkDir(files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			listed = append(listed, file)
		}
		return err
	})
	if err != nil || !slices.Equal(listed, names) {
		t.Errorf("listed %v (err %v)\nwant   %v: the link, the submodule and the later file are not there", listed, err, names)
	}

	// The content is that of the commit asked for, byte for byte.
	if content, err := fs.ReadFile(files, "api/main.py"); err != nil || string(content) != "print('widgets')\n" {
		t.Errorf("api/main.py reads %q (err %v)", content, err)
	}
	if info, err := fs.Stat(files, "api/main.py"); err != nil || info.Size() != int64(len("print('widgets')\n")) || info.IsDir() {
		t.Errorf("api/main.py is described as %+v (err %v)", info, err)
	}
	if content, err := fs.ReadFile(files, "empty.txt"); err != nil || len(content) != 0 {
		t.Errorf("empty.txt reads %q (err %v)", content, err)
	}
	for _, missing := range []string{"link-to-readme", "some-submodule", "later.txt", "api/main.py/deeper", "../outside"} {
		if _, err := fs.ReadFile(files, missing); err == nil {
			t.Errorf("%s was read", missing)
		}
	}
	if _, err := fs.ReadFile(files, "api"); err == nil {
		t.Error("a folder was read as a file")
	}
}

func TestFilesAndSubjectsRefuseWhatIsNotACommitID(t *testing.T) {
	repo, _ := origin(t)
	c := cloneOf(t, repo)
	ctx := context.Background()
	for _, text := range []string{"", "main", "HEAD", "--output=/tmp/x", strings.Repeat("g", 40), strings.Repeat("A", 40)} {
		if _, err := c.Files(ctx, text); err == nil {
			t.Errorf("Files(%q) did not fail", text)
		}
		if _, err := c.Subjects(ctx, text, 5); err == nil {
			t.Errorf("Subjects(%q) did not fail", text)
		}
	}
	// A well-formed id of a commit the clone does not hold fails too.
	if _, err := c.Files(ctx, strings.Repeat("0", 39)+"1"); err == nil {
		t.Error("Files of a commit that is not in the clone did not fail")
	}
}

func TestSubjectsAreTheNewestFirstWithoutMerges(t *testing.T) {
	repo := gittest.NewRepo(t)
	repo.Write("a.txt", "a\n")
	repo.Commit("api: first")
	repo.Git("checkout", "--quiet", "-b", "side")
	repo.Write("b.txt", "b\n")
	repo.Commit("web: on the side")
	repo.Git("checkout", "--quiet", "main")
	repo.Write("c.txt", "c\n")
	repo.Commit("api: second")
	repo.Git("merge", "--quiet", "--no-ff", "-m", "Merge side", "side")
	repo.Write("d.txt", "d\n")
	head := repo.Commit("docs: last; $(echo x) <b>")

	c := cloneOf(t, repo)
	ctx := context.Background()
	if _, err := c.Fetch(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	subjects, err := c.Subjects(ctx, head, 10)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(subjects[1:]) // the order between the two sides of a merge is git's own
	want := []string{"docs: last; $(echo x) <b>", "api: first", "api: second", "web: on the side"}
	if !slices.Equal(subjects, want) {
		t.Errorf("subjects %q, want %q", subjects, want)
	}
	if two, err := c.Subjects(ctx, head, 2); err != nil || len(two) != 2 {
		t.Errorf("a limit of 2 gave %q (err %v)", two, err)
	}
}

func TestRemoveDeletesTheClone(t *testing.T) {
	repo, _ := origin(t)
	c := cloneOf(t, repo)
	if _, err := c.Fetch(context.Background(), "main"); err != nil {
		t.Fatal(err)
	}
	if err := c.Remove(); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(c.Dir()); !os.IsNotExist(err) {
		t.Errorf("the clone is still there: %v", err)
	}
	if err := c.Remove(); err != nil {
		t.Errorf("removing a clone that is gone failed: %v", err)
	}
	if err := (Clone{}).Remove(); err == nil {
		t.Error("a clone with no folder was removed")
	}
}

func TestAnAddressLosesItsSecretAndNothingElse(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/acme/widgets.git":                    "https://github.com/acme/widgets.git",
		"https://ghp_secret@github.com/acme/widgets.git":         "https://github.com/acme/widgets.git",
		"https://someone:ghp_secret@github.com/acme/widgets.git": "https://github.com/acme/widgets.git",
		"http://someone:secret@github.example.com:8080/a/b":      "http://github.example.com:8080/a/b",
		"ssh://git@github.com/acme/widgets.git":                  "ssh://git@github.com/acme/widgets.git",
		"ssh://git:secret@github.com:22/acme/widgets.git":        "ssh://git@github.com:22/acme/widgets.git",
		"git@github.com:acme/widgets.git":                        "git@github.com:acme/widgets.git",
		"work:acme/widgets.git":                                  "work:acme/widgets.git",
		"/srv/git/widgets.git":                                   "/srv/git/widgets.git",
		`C:\repos\widgets`:                                       `C:\repos\widgets`,
		"  https://x@github.com/acme/widgets.git\n":              "https://github.com/acme/widgets.git",
		"": "",
	} {
		if got := Address(raw); got != want {
			t.Errorf("Address(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestChangedAreTheFilesACommitAddedOrChanged(t *testing.T) {
	repo := gittest.NewRepo(t)
	repo.Write("README.md", "# widgets\n")
	repo.Write("api/main.py", "print('widgets')\n")
	root := repo.Commit("first")
	repo.Write("api/main.py", "print('changed')\n")
	repo.Write("web/new file.js", "export {}\n")
	repo.Git("rm", "--quiet", "README.md")
	second := repo.Commit("second")
	c := cloneOf(t, repo)
	if _, err := c.Fetch(context.Background(), "main"); err != nil {
		t.Fatal(err)
	}

	for commit, want := range map[string][]string{
		root:   {"README.md", "api/main.py"},
		second: {"api/main.py", "web/new file.js"},
	} {
		got, err := c.Changed(context.Background(), commit)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Changed(%s) = %q (err %v), want %q", commit[:7], got, err, want)
		}
	}
	if _, err := c.Changed(context.Background(), "--output=x"); err == nil {
		t.Error("Changed took an option for a commit")
	}
}
