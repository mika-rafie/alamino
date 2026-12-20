// Package gittest is what a test uses to run git on real repositories without
// reading or changing the git configuration of the person running it.
//
// A package whose tests run git calls Main from its TestMain. A test then
// makes repositories with NewRepo, and stands one in for a repository on
// GitHub with GitHub.Host, so the code under test fetches a github.com
// address and reaches a folder on this machine.
//
// The helpers start as few git processes as they can. On Windows a process
// takes many times longer to start than on Linux, and the tests of a package
// that makes repositories for every test spend most of their time starting
// git.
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

// repoConfig is the configuration of every repository a test makes: who
// commits, and no conversion of line ends nor signing, which would make a
// commit depend on the machine.
var repoConfig = [][2]string{
	{"user.name", "Test"},
	{"user.email", "test@example.invalid"},
	{"core.autocrlf", "false"},
	{"commit.gpgsign", "false"},
}

// NewRepo makes an empty repository whose first branch is main.
func NewRepo(t testing.TB) *Repo {
	t.Helper()
	return initRepo(t, tempDir(t))
}

// initRepo makes an empty repository in the folder dir, whose first branch is
// main.
func initRepo(t testing.TB, dir string) *Repo {
	t.Helper()
	r := &Repo{t: t, Dir: dir}
	r.Git("init", "--quiet", "--initial-branch=main")
	// Added to the config file git init wrote, which is what a call of git
	// config for each setting would do, with one process in the place of
	// five.
	var text strings.Builder
	for _, setting := range repoConfig {
		section, key, _ := strings.Cut(setting[0], ".")
		fmt.Fprintf(&text, "[%s]\n\t%s = %s\n", section, key, setting[1])
	}
	if err := appendTo(filepath.Join(dir, ".git", "config"), text.String()); err != nil {
		t.Fatal(err)
	}
	return r
}

// appendTo adds text at the end of a file that exists.
func appendTo(file, text string) error {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// tempDir is a new temp folder of the test, by its resolved path, because git
// prints resolved paths and on macOS the temp folder is reached through a
// link.
func tempDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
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
	return r.head()
}

// head returns the commit HEAD is on. It reads the files git keeps it in,
// which a commit writes, and asks git only when they do not hold it, as in a
// worktree or after git packed the refs.
func (r *Repo) head() string {
	r.t.Helper()
	gitDir := filepath.Join(r.Dir, ".git")
	if text, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
		if ref, ok := strings.CutPrefix(strings.TrimSpace(string(text)), "ref: refs/heads/"); ok {
			if text, err := os.ReadFile(filepath.Join(gitDir, "refs", "heads", filepath.FromSlash(ref))); err == nil {
				if id := strings.TrimSpace(string(text)); isObjectID(id) {
					return id
				}
			}
		}
	}
	return r.Git("rev-parse", "HEAD")
}

// isObjectID says whether text is the full ID of a git object, of SHA-1 or
// of SHA-256.
func isObjectID(text string) bool {
	if len(text) != 40 && len(text) != 64 {
		return false
	}
	for _, c := range text {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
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
	// What git config --add would write, with no process: a section of its
	// own for the rule, whose name quotes the folder as git quotes it.
	folder := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(filepath.ToSlash(repo.Dir))
	rule := fmt.Sprintf("[url \"%s\"]\n\tinsteadOf = %s\n", folder, address)
	if err := appendTo(g.config, rule); err != nil {
		g.t.Fatalf("redirect %s: %v", address, err)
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
// checkout of a repository on GitHub: it holds the same commits, its origin
// is the github.com address, and its branch main is on the branch the
// repository is on.
func (g *GitHub) Checkout(slug string, repo *Repo) *Repo {
	g.t.Helper()
	address := g.Host(slug, repo)
	checkout := &Repo{t: g.t, Dir: tempDir(g.t)}
	// A clone, configured as NewRepo configures a repository before it
	// fetches, in the place of a git init, the config, a fetch and a
	// checkout. Git would link the files of the objects to those of the
	// repository, which the app's clone of it links to as well, so a git
	// command there that touches an object would change the checkout.
	args := []string{"clone", "--quiet", "--no-hardlinks"}
	for _, setting := range repoConfig {
		args = append(args, "--config", setting[0]+"="+setting[1])
	}
	checkout.Git(append(args, address, ".")...)
	if head, err := os.ReadFile(filepath.Join(checkout.Dir, ".git", "HEAD")); err != nil || strings.TrimSpace(string(head)) != "ref: refs/heads/main" {
		checkout.Git("branch", "--move", "--force", "main")
	}
	return checkout
}
