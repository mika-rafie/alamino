package gittest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

// runs counts the runs of a test in the process.
var runs atomic.Int64

func TestEachTestGetsACopyOfATemplateThatIsMadeOnce(t *testing.T) {
	builds := 0
	build := func(r *Repo) {
		builds++
		r.Write("README.md", "# a\n")
		r.Commit("start")
		r.Write("src/main.go", "package main\n")
		r.Commit("add the program")
	}
	// A name of this run's own, since a template outlives the test, and
	// go test -count runs the test again in the same process.
	name := fmt.Sprintf("%s %d", t.Name(), runs.Add(1))
	first := Template(t, name, build)
	second := Template(t, name, build)
	if builds != 1 {
		t.Errorf("the template was made %d times, want once", builds)
	}
	if first.Dir == second.Dir {
		t.Fatal("two copies share a folder")
	}
	if a, b := first.Git("rev-parse", "HEAD"), second.Git("rev-parse", "HEAD"); a != b {
		t.Errorf("the copies are on %s and %s", a, b)
	}
	if log := first.Git("log", "--format=%s"); log != "add the program\nstart" {
		t.Errorf("the history of a copy is %q", log)
	}
	// A copy is a clean working tree, also for a command that does not look
	// into the files.
	if status := first.Git("--no-optional-locks", "status", "--porcelain"); status != "" {
		t.Errorf("a copy is not clean:\n%s", status)
	}
	if changed := first.Git("diff-index", "--name-only", "HEAD"); changed != "" {
		t.Errorf("the index of a copy does not match its files:\n%s", changed)
	}
	// What a test does to its copy is not seen by the next.
	first.Write("README.md", "# changed\n")
	first.Commit("change")
	third := Template(t, name, build)
	if log := third.Git("log", "--format=%s"); log != "add the program\nstart" {
		t.Errorf("a later copy has the history %q", log)
	}
	if text, err := os.ReadFile(filepath.Join(third.Dir, "README.md")); err != nil || string(text) != "# a\n" {
		t.Errorf("a later copy reads %q, %v", text, err)
	}
}

func TestABuildCanStartFromAnotherTemplate(t *testing.T) {
	run := runs.Add(1)
	inner, outer := fmt.Sprintf("%s inner %d", t.Name(), run), fmt.Sprintf("%s outer %d", t.Name(), run)
	innerBuilds, outerBuilds := 0, 0
	buildInner := func(r *Repo) {
		innerBuilds++
		r.Write("README.md", "# inner\n")
		r.Commit("start the inner")
	}
	buildOuter := func(r *Repo) {
		outerBuilds++
		from := Template(t, inner, buildInner)
		r.Write("inner-head", from.Git("rev-parse", "HEAD")+"\n")
		r.Commit("start from the inner")
	}
	copied := make(chan *Repo, 2)
	go func() {
		copied <- Template(t, outer, buildOuter)
		copied <- Template(t, outer, buildOuter)
	}()
	var copies []*Repo
	for range 2 {
		select {
		case r := <-copied:
			copies = append(copies, r)
		case <-time.After(time.Minute):
			t.Fatal("a build that asks for another template waits for ever")
		}
	}
	if innerBuilds != 1 || outerBuilds != 1 {
		t.Errorf("the inner template was made %d times and the outer %d, want once each", innerBuilds, outerBuilds)
	}
	head := Template(t, inner, buildInner).Git("rev-parse", "HEAD")
	for _, r := range copies {
		if got, err := os.ReadFile(filepath.Join(r.Dir, "inner-head")); err != nil || string(got) != head+"\n" {
			t.Errorf("a copy of the outer template read %q (err %v), want %s", got, err, head)
		}
	}
}

func TestTemplatesOfOtherNamesAreMadeSideBySide(t *testing.T) {
	run := runs.Add(1)
	slow, quick := fmt.Sprintf("%s slow %d", t.Name(), run), fmt.Sprintf("%s quick %d", t.Name(), run)
	quickMade := make(chan *Repo)
	slowMade := make(chan *Repo)
	// The build of the slow template ends only once the quick one is made,
	// which a lock held for every build would never let happen.
	go func() {
		slowMade <- Template(t, slow, func(r *Repo) {
			select {
			case <-quickMade:
			case <-time.After(time.Minute):
			}
			r.Write("README.md", "# slow\n")
			r.Commit("start the slow one")
		})
	}()
	go func() {
		quickMade <- Template(t, quick, func(r *Repo) {
			r.Write("README.md", "# quick\n")
			r.Commit("start the quick one")
		})
	}()
	select {
	case r := <-slowMade:
		if log := r.Git("log", "--format=%s"); log != "start the slow one" {
			t.Errorf("the slow template has the history %q", log)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("the slow template was never made")
	}
}

func TestATemplateKeepsItsSymbolicLinks(t *testing.T) {
	if err := os.Symlink("target", filepath.Join(t.TempDir(), "link")); err != nil {
		t.Skipf("this system makes no symbolic link for a test: %v", err)
	}
	name := fmt.Sprintf("%s %d", t.Name(), runs.Add(1))
	r := Template(t, name, func(r *Repo) {
		r.Write("README.md", "# links\n")
		if err := os.Symlink("README.md", filepath.Join(r.Dir, "link")); err != nil {
			t.Fatal(err)
		}
		r.Commit("link to the readme")
	})
	if link, err := os.Readlink(filepath.Join(r.Dir, "link")); err != nil || link != "README.md" {
		t.Errorf("the link of the copy leads to %q (err %v), want README.md", link, err)
	}
	if status := r.Git("--no-optional-locks", "status", "--porcelain"); status != "" {
		t.Errorf("a copy with a link is not clean:\n%s", status)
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
