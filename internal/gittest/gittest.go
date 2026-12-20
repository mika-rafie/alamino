// Package gittest is what a test uses to run git on real repositories without
// reading or changing the git configuration of the person running it.
//
// A package whose tests run git calls Main from its TestMain. A test then
// makes repositories with NewRepo, and stands one in for a repository on
// GitHub with GitHub.Host, so the code under test fetches a github.com
// address and reaches a folder on this machine.
package gittest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Main runs the tests of a package with git cut off from the configuration
// of the person and of the system, and from what a parent git process or an
// agent harness left in the environment. Call it from TestMain.
func Main(m *testing.M) {
	os.Exit(With(m.Run))
}

// With is Main for a package whose TestMain prepares more: it runs the
// tests, given as run (m.Run, or a function that calls it), with git cut off
// in the same way, and returns their exit code.
func With(run func() int) int {
	dir, err := os.MkdirTemp("", "alamino-git-tests-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	// A file that does not exist: the person's commit.gpgsign and
	// url.insteadOf rules are not read. HOME alone would not do it, because
	// git also reads $XDG_CONFIG_HOME/git/config.
	must(os.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig")))
	// Some systems ship safe.bareRepository=explicit in the system config.
	must(os.Setenv("GIT_CONFIG_NOSYSTEM", "1"))
	// Git reads these ahead of any config file. A test that needs one sets it
	// again with t.Setenv.
	for _, key := range []string{
		"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS",
		"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_AUTHOR_DATE",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_COMMITTER_DATE",
	} {
		must(os.Unsetenv(key))
	}
	return run()
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Repo is a git repository with a working tree, in a temp folder of the test.
type Repo struct {
	t   testing.TB
	Dir string
}

// NewRepo makes an empty repository whose first branch is main.
func NewRepo(t testing.TB) *Repo {
	t.Helper()
	// The resolved path, because git prints resolved paths and on macOS the
	// temp folder is reached through a link.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{t: t, Dir: dir}
	r.Git("init", "--quiet", "--initial-branch=main")
	r.Git("config", "user.name", "Test")
	r.Git("config", "user.email", "test@example.invalid")
	r.Git("config", "core.autocrlf", "false")
	r.Git("config", "commit.gpgsign", "false")
	return r
}

// Git runs git in the repository and returns what it printed, trimmed. A
// failure ends the test.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	return Run(r.t, r.Dir, args...)
}

// Run runs git in a folder and returns what it printed, trimmed. A failure
// ends the test.
func Run(t testing.TB, dir string, args ...string) string {
	t.Helper()
	// Git tidies a repository now and then after a command, and recent
	// versions do it in a process that goes on after the command has
	// returned. In a test that process would still be writing while the test
	// compares the folder or removes it, so the commands of a test start
	// none. What the code under test runs is not changed by this.
	cmd := exec.Command("git", append([]string{"-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// Write writes a file of the working tree, given by its slash-separated path,
// and makes the folders above it.
func (r *Repo) Write(file, content string) {
	r.t.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// Commit commits everything in the working tree and returns the new commit.
func (r *Repo) Commit(message string) string {
	r.t.Helper()
	r.Git("add", "--all")
	r.Git("commit", "--quiet", "--allow-empty", "-m", message)
	return r.Git("rev-parse", "HEAD")
}

// GitHub stands local repositories in for repositories on github.com, for one
// test. It works through a global git config of its own with url.insteadOf
// rules, which is the same mechanism a person uses to redirect a host, so the
// code under test runs the git commands it would run for the real address.
type GitHub struct {
	t      testing.TB
	config string
}

// NewGitHub gives the test its own global git config.
func NewGitHub(t testing.TB) *GitHub {
	t.Helper()
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	return &GitHub{t: t, config: config}
}

// Host makes the repository answer for https://github.com/<slug>.git and
// returns that address. Give it to a checkout as its origin.
func (g *GitHub) Host(slug string, repo *Repo) string {
	g.t.Helper()
	address := fmt.Sprintf("https://github.com/%s.git", slug)
	cmd := exec.Command("git", "config", "--file", g.config, "--add", "url."+filepath.ToSlash(repo.Dir)+".insteadOf", address)
	if out, err := cmd.CombinedOutput(); err != nil {
		g.t.Fatalf("redirect %s: %v\n%s", address, err, out)
	}
	return address
}

// Missing returns a github.com address that leads to a folder that does not
// exist, for a test of what happens when origin cannot be reached. Nothing
// is asked of the network.
func (g *GitHub) Missing(slug string) string {
	g.t.Helper()
	return g.Host(slug, &Repo{t: g.t, Dir: filepath.Join(g.t.TempDir(), "no-such-repository")})
}

// Checkout makes a second repository that stands for the person's own
// checkout of a repository on GitHub: it holds the same commits and its
// origin is the github.com address.
func (g *GitHub) Checkout(slug string, repo *Repo) *Repo {
	g.t.Helper()
	address := g.Host(slug, repo)
	checkout := NewRepo(g.t)
	checkout.Git("remote", "add", "origin", address)
	checkout.Git("fetch", "--quiet", "origin")
	checkout.Git("checkout", "--quiet", "-B", "main", "origin/"+repo.Git("branch", "--show-current"))
	return checkout
}
