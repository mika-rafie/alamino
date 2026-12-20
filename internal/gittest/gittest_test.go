package gittest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	Main(m)
}

func TestARepositoryIsConfiguredOnItsBranchMain(t *testing.T) {
	r := NewRepo(t)
	for _, setting := range repoConfig {
		if got := r.Git("config", "--local", "--get", setting[0]); got != setting[1] {
			t.Errorf("%s is %q, want %q", setting[0], got, setting[1])
		}
	}
	r.Write("a.txt", "a\n")
	id := r.Commit("first")
	if want := r.Git("rev-parse", "HEAD"); id != want {
		t.Errorf("Commit returned %q, want %q", id, want)
	}
	if branch := r.Git("branch", "--show-current"); branch != "main" {
		t.Errorf("the branch is %q, want main", branch)
	}
	if author := r.Git("log", "-1", "--format=%an <%ae>"); author != "Test <test@example.invalid>" {
		t.Errorf("the author is %q", author)
	}
}

func TestCommitAsksGitWhenTheRefsArePacked(t *testing.T) {
	r := NewRepo(t)
	r.Commit("first")
	r.Git("pack-refs", "--all")
	if _, err := os.Stat(filepath.Join(r.Dir, ".git", "refs", "heads", "main")); !os.IsNotExist(err) {
		t.Fatalf("the ref of main is still loose: %v", err)
	}
	if got, want := r.head(), r.Git("rev-parse", "HEAD"); got != want {
		t.Errorf("head is %q, want %q", got, want)
	}
}

func TestACheckoutIsOfTheAddressOnGitHubOnItsBranchMain(t *testing.T) {
	repo := NewRepo(t)
	repo.Write("README.md", "# a\n")
	repo.Commit("start")
	repo.Git("checkout", "--quiet", "-b", "trunk")
	repo.Write("README.md", "# b\n")
	head := repo.Commit("on trunk")

	checkout := NewGitHub(t).Checkout("acme/shop", repo)
	if origin := checkout.Git("config", "--get", "remote.origin.url"); origin != "https://github.com/acme/shop.git" {
		t.Errorf("origin is %q", origin)
	}
	if branch := checkout.Git("branch", "--show-current"); branch != "main" {
		t.Errorf("the branch is %q, want main", branch)
	}
	if got := checkout.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the checkout is on %s, want %s", got, head)
	}
	if upstream := checkout.Git("rev-parse", "--abbrev-ref", "main@{upstream}"); upstream != "origin/trunk" {
		t.Errorf("main follows %q", upstream)
	}
	for _, setting := range repoConfig {
		if got := checkout.Git("config", "--local", "--get", setting[0]); got != setting[1] {
			t.Errorf("%s is %q, want %q", setting[0], got, setting[1])
		}
	}
	// No file of the checkout is one of the repository's, which a git
	// command of the code under test in the repository could touch.
	err := filepath.WalkDir(filepath.Join(checkout.Dir, ".git", "objects"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(checkout.Dir, path)
		mine, err := os.Stat(path)
		if err != nil {
			return err
		}
		if theirs, err := os.Stat(filepath.Join(repo.Dir, rel)); err == nil && os.SameFile(mine, theirs) {
			t.Errorf("%s of the checkout is the file of the repository", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The address leads to the folder for git as the code under test runs it.
	if remote := checkout.Git("ls-remote", "origin", "refs/heads/trunk"); !strings.HasPrefix(remote, head) {
		t.Errorf("ls-remote origin printed %q", remote)
	}
}

func TestAFolderWithAQuoteIsHosted(t *testing.T) {
	dir := filepath.Join(tempDir(t), `a "quoted" folder`)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("this system names no folder with a quote: %v", err)
	}
	repo := initRepo(t, dir)
	head := repo.Commit("start")
	checkout := NewGitHub(t).Checkout("acme/quoted", repo)
	if got := checkout.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the checkout is on %s, want %s", got, head)
	}
}
