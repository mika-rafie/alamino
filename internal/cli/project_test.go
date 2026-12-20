package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/db/dbtest"
	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
)

// asProgram makes this test binary the alamino command when it is started
// with it set. alamino card run gives the helper commands of a role the
// program it runs as, which in a test is this binary.
const asProgram = "ALAMINO_CLI_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgram) != "" {
		os.Exit(Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	// The command prints moments in the time of the place it runs in.
	time.Local = time.UTC
	os.Exit(gittest.With(func() int {
		defer removeAgents()
		return fakegh.With(m.Run)
	}))
}

// useHome gives the command a home of its own for one test, and keeps the
// developer's own gh settings out of the question of which hosts are GitHub.
// The agents get a home of their own too, so that no test reads the sessions
// of whoever runs it.
func useHome(t *testing.T) string {
	t.Helper()
	home := useFreshHome(t)
	dbtest.Put(t, paths.WithRoot(home).DB())
	return home
}

// useFreshHome is useHome with no database yet, so the first command creates
// it and runs the whole migration chain, as on a person's first run.
func useFreshHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("ALAMINO_HOME", home)
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	agents := t.TempDir()
	// The folder of a person is HOME on some systems and USERPROFILE on
	// others, and two of the agents can be told another folder.
	for name, value := range map[string]string{"HOME": agents, "USERPROFILE": agents, "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": ""} {
		t.Setenv(name, value)
	}
	return home
}

// shop is a repository in two parts whose history uses the project's own
// areas as title prefixes. It is made once for the tests and copied for each.
func shop(t *testing.T) *gittest.Repo {
	t.Helper()
	return gittest.Template(t, "shop", makeShop)
}

func makeShop(repo *gittest.Repo) {
	repo.Write("README.md", "# shop\n")
	repo.Commit("all: start the shop")
	repo.Write("api/pyproject.toml", "[project]\nname = \"api\"\ndependencies = [\"fastapi\", \"sqlalchemy\"]\n")
	repo.Write("api/app/main.py", "from fastapi import FastAPI\napp = FastAPI()\n")
	repo.Commit("api: answer requests")
	repo.Write("api/tests/test_main.py", "def test_app():\n    assert True\n")
	repo.Commit("api: test the app")
	repo.Write("web/package.json", `{"name": "web", "dependencies": {"react": "^19.0.0"}}`)
	repo.Write("web/src/App.jsx", "export default function App() { return <main>shop</main> }\n")
	repo.Commit("web: draw the shop")
	repo.Write("web/src/api.js", "export const get = (path) => fetch(path)\n")
	repo.Commit("web: ask the api")
	repo.Write(".github/workflows/tests.yml", "name: Tests\non: [push]\njobs: {}\n")
	repo.Commit("all: run the tests on every push")
}

// ok runs a command that must succeed and returns what it printed.
func ok(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := run(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("alamino %s: code %d, stderr %q", strings.Join(args, " "), code, stderr)
	}
	return stdout
}

// refused runs a command that must fail, and returns its one line of error.
func refused(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := run(t, args...)
	if code != 1 || stdout != "" {
		t.Fatalf("alamino %s: code %d, stdout %q, want a failure that prints nothing there", strings.Join(args, " "), code, stdout)
	}
	if !strings.HasPrefix(stderr, "alamino: ") || strings.Count(stderr, "\n") != 1 {
		t.Fatalf("alamino %s: the error is %q, want one line that starts with alamino:", strings.Join(args, " "), stderr)
	}
	return stderr
}

var readAt = regexp.MustCompile(`read \d{4}-\d\d-\d\d \d\d:\d\d at commit [0-9a-f]{12}\n`)

// steady replaces the one line of a project that changes from run to run.
func steady(t *testing.T, printed string) string {
	t.Helper()
	if !readAt.MatchString(printed) {
		t.Fatalf("no line says when the structure was read:\n%s", printed)
	}
	return readAt.ReplaceAllString(printed, "read WHEN at commit COMMIT\n")
}

func TestAProjectIsAddedShownAndListed(t *testing.T) {
	// The one test of the package that starts from a home with no database,
	// as the first run does.
	home := useFreshHome(t)
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", shop(t))

	if got, want := ok(t, "project", "list"), "No project is registered. Run alamino project add inside a checkout.\n"; got != want {
		t.Errorf("an empty list prints %q, want %q", got, want)
	}
	if info, err := os.Stat(paths.WithRoot(home).DB()); err != nil {
		t.Fatalf("the database cannot be read: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the database is %v, want 0600", info.Mode().Perm())
	}

	shown := `shop
  repository      acme/shop on github.com
  origin          https://github.com/acme/shop.git
  checkout        ` + checkout.Dir + `
  default branch  main
  mission         Sell things
  title           prefix: summary, with one of all, api, web
  plan files      *_plan.md, *next_step*.md
  structure       read WHEN at commit COMMIT

Languages
  JavaScript  57%  2 files  0 test files
  Python      43%  2 files  1 test file

Units
  api  Python, 1 source file, 1 test file
       service: FastAPI
       data: SQLAlchemy
  web  JavaScript, 2 source files (1 of the interface), 0 test files
       interface: React

Folders
  .github  1 file
  api      3 files
  web      3 files

CI workflows
  .github/workflows/tests.yml  Tests
`
	if got, want := steady(t, ok(t, "project", "add", checkout.Dir, "--mission", "Sell things")), "Registered shop.\n\n"+shown; got != want {
		t.Errorf("add printed\n%s\nwant\n%s", got, want)
	}
	for _, name := range []string{"shop", "acme/shop"} {
		if got := steady(t, ok(t, "project", "show", name)); got != shown {
			t.Errorf("show %s printed\n%s\nwant\n%s", name, got, shown)
		}
	}

	wantList := "NAME  REPOSITORY  BRANCH  LANGUAGES           CHECKOUT\n" +
		"shop  acme/shop   main    JavaScript, Python  " + checkout.Dir + "\n"
	if got := ok(t, "project", "list"); got != wantList {
		t.Errorf("list printed\n%s\nwant\n%s", got, wantList)
	}
}

func TestAddWithNoPathRegistersTheCheckoutTheCommandIsRunIn(t *testing.T) {
	useHome(t)
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", shop(t))
	t.Chdir(filepath.Join(checkout.Dir, "web", "src"))

	printed := ok(t, "project", "add", "--name", "store")
	if !strings.HasPrefix(printed, "Registered store.\n") || !strings.Contains(printed, "  checkout        "+checkout.Dir+"\n") {
		t.Errorf("add printed\n%s", printed)
	}
}

// What an agent reads: the same project the person is shown, as JSON.
func TestAProjectIsPrintedAsJSON(t *testing.T) {
	useHome(t)
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", shop(t))
	ok(t, "project", "add", checkout.Dir)

	var one core.Project
	if err := json.Unmarshal([]byte(ok(t, "project", "show", "shop", "--json")), &one); err != nil {
		t.Fatalf("show --json is not JSON: %v", err)
	}
	if one.Name != "shop" || one.Repo != "acme/shop" || one.Checkout != checkout.Dir || one.Survey == nil || len(one.Survey.Units) != 2 {
		t.Errorf("show --json gave %+v", one)
	}
	var all []core.Project
	if err := json.Unmarshal([]byte(ok(t, "project", "list", "--json")), &all); err != nil {
		t.Fatalf("list --json is not JSON: %v", err)
	}
	if len(all) != 1 || all[0].ID != one.ID {
		t.Errorf("list --json gave %+v", all)
	}
	// Before anything is registered the list is an empty list, not null.
	useHome(t)
	if got := ok(t, "project", "list", "--json"); got != "[]\n" {
		t.Errorf("an empty list as JSON is %q, want []", got)
	}
}

func TestTheMissionAndTheTitleAreSet(t *testing.T) {
	useHome(t)
	ok(t, "project", "add", gittest.NewGitHub(t).Checkout("acme/shop", shop(t)).Dir)

	printed := ok(t, "project", "set", "shop", "--mission", "Sell more", "--title", "prefix", "--prefix", "backend", "--prefix", "frontend")
	for _, want := range []string{"  mission         Sell more\n", "  title           prefix: summary, with one of backend, frontend\n"} {
		if !strings.Contains(printed, want) {
			t.Errorf("set printed\n%s\nwant the line %q", printed, want)
		}
	}
	printed = ok(t, "project", "set", "shop", "--title", "conventional")
	if !strings.Contains(printed, "  title           conventional commit: type(scope): summary\n") || !strings.Contains(printed, "  mission         Sell more\n") {
		t.Errorf("set printed\n%s", printed)
	}
	if printed = ok(t, "project", "set", "shop", "--mission", ""); !strings.Contains(printed, "  mission         -\n") {
		t.Errorf("an empty mission printed\n%s", printed)
	}

	for says, args := range map[string][]string{
		"nothing to change":                    {"project", "set", "shop"},
		"--prefix goes with --title prefix":    {"project", "set", "shop", "--prefix", "api"},
		"a prefix title needs at least one":    {"project", "set", "shop", "--mission", "must not be stored", "--title", "prefix"},
		"a conventional title takes no prefix": {"project", "set", "shop", "--title", "conventional", "--prefix", "api"},
		"is not a title convention":            {"project", "set", "shop", "--title", "emoji"},
		"is not a prefix":                      {"project", "set", "shop", "--title", "prefix", "--prefix", "has space"},
		`no such project named "nope"`:         {"project", "set", "nope", "--mission", "x"},
	} {
		if stderr := refused(t, args...); !strings.Contains(stderr, says) {
			t.Errorf("alamino %s: the error is %q, want it to say %q", strings.Join(args, " "), stderr, says)
		}
	}
	// A command that was refused changed nothing, the valid half included.
	if printed = ok(t, "project", "show", "shop"); !strings.Contains(printed, "  mission         -\n") || !strings.Contains(printed, "conventional commit") {
		t.Errorf("after the refused commands the project is\n%s", printed)
	}
}

func TestRefreshShowsWhatOriginHasNow(t *testing.T) {
	useHome(t)
	repo := shop(t)
	ok(t, "project", "add", gittest.NewGitHub(t).Checkout("acme/shop", repo).Dir)

	repo.Write("tool/go.mod", "module example.invalid/tool\n\nrequire github.com/spf13/cobra v1.10.2\n")
	repo.Write("tool/main.go", "package main\n\nfunc main() {}\n")
	repo.Commit("all: a tool")

	printed := ok(t, "project", "refresh", "shop")
	if !strings.Contains(printed, "  tool  Go, 1 source file, 0 test files\n        command-line: Cobra\n") {
		t.Errorf("refresh printed\n%s\nwant the new unit", printed)
	}
}

func TestRemoveForgetsTheProjectAndSaysTheCheckoutIsAsItWas(t *testing.T) {
	home := useHome(t)
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", shop(t))
	ok(t, "project", "add", checkout.Dir)

	if got, want := ok(t, "project", "remove", "shop"), "Removed shop. Your checkout at "+checkout.Dir+" is as it was.\n"; got != want {
		t.Errorf("remove printed %q, want %q", got, want)
	}
	if got := ok(t, "project", "list", "--json"); got != "[]\n" {
		t.Errorf("after the removal the list is %s", got)
	}
	if left, err := os.ReadDir(filepath.Join(home, "clones")); err != nil || len(left) != 0 {
		t.Errorf("the clones folder holds %d entries (err %v), want none", len(left), err)
	}
	if _, err := os.Stat(filepath.Join(checkout.Dir, "README.md")); err != nil {
		t.Errorf("the checkout lost a file: %v", err)
	}
}

func TestWhatCannotBeDoneIsSaidOnceOnStderr(t *testing.T) {
	useHome(t)
	hub := gittest.NewGitHub(t)
	checkout := hub.Checkout("acme/shop", shop(t))
	ok(t, "project", "add", checkout.Dir)

	notGitHub := gittest.NewRepo(t)
	notGitHub.Git("remote", "add", "origin", "https://git.example.invalid/acme/shop.git")
	unreachable := gittest.NewRepo(t)
	unreachable.Git("remote", "add", "origin", hub.Missing("acme/gone"))

	for says, args := range map[string][]string{
		"is not inside a git repository":                  {"project", "add", t.TempDir()},
		"is not a repository on GitHub":                   {"project", "add", notGitHub.Dir},
		"acme/shop is already registered":                 {"project", "add", checkout.Dir},
		"ask origin for its default branch":               {"project", "add", unreachable.Dir},
		"cannot be the name of a project":                 {"project", "add", unreachable.Dir, "--name", "two words"},
		`no such project named "nope"`:                    {"project", "show", "nope"},
		`no such project named "gone"`:                    {"project", "refresh", "gone"},
		`no such project named "never"`:                   {"project", "remove", "never"},
		"accepts 1 arg(s), received 0":                    {"project", "show"},
		"accepts at most 1 arg(s), received 2":            {"project", "add", "a", "b"},
		`unknown command "explode" for "alamino project"`: {"project", "explode"},
	} {
		if stderr := refused(t, args...); !strings.Contains(stderr, says) {
			t.Errorf("alamino %s: the error is %q, want it to say %q", strings.Join(args, " "), stderr, says)
		}
	}
	// None of that registered or removed anything.
	var all []core.Project
	if err := json.Unmarshal([]byte(ok(t, "project", "list", "--json")), &all); err != nil || len(all) != 1 || all[0].Name != "shop" {
		t.Errorf("after the refused commands the projects are %+v (err %v), want shop alone", all, err)
	}
}

// Text from outside is shown as it was typed and does nothing: a terminal
// reads control characters as commands, so they are printed in their written
// form, and what a shell or a browser would act on is plain text here.
func TestTextFromOutsideIsPrintedAsTypedAndDoesNothing(t *testing.T) {
	useHome(t)
	repo := shop(t)
	// The name a workflow gives itself comes from the repository. This one
	// clears the screen and changes the colour on a terminal that obeys it.
	repo.Write(".github/workflows/odd.yml", "name: \"\\e[2J\\e[31mall green\\a\"\non: [push]\njobs: {}\n")
	repo.Write("web/src/$(touch owned).js", "export {}\n")
	repo.Commit("all: odd names")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	t.Chdir(t.TempDir())

	mission := "<script>alert(1)</script> $(touch owned) `touch owned`; touch owned & \u202eright to left\x1b]0;title\x07 caf\u00e9 \u2603"
	printed := ok(t, "project", "add", checkout.Dir, "--mission", mission)

	want := "  mission         <script>alert(1)</script> $(touch owned) `touch owned`; touch owned & \\u202eright to left\\x1b]0;title\\a caf\u00e9 \u2603\n"
	if !strings.Contains(printed, want) {
		t.Errorf("the mission is printed as\n%s\nwant the line\n%s", printed, want)
	}
	if want := "  .github/workflows/odd.yml    \\x1b[2J\\x1b[31mall green\\a\n"; !strings.Contains(printed, want) {
		t.Errorf("the workflow's name is printed as\n%s\nwant the line\n%s", printed, want)
	}
	for _, r := range printed {
		if r != '\n' && (r < 0x20 || r == 0x7f || r == 0x202e) {
			t.Errorf("the output holds the control character %U", r)
		}
	}
	if _, err := os.Stat("owned"); !os.IsNotExist(err) {
		t.Error("printing the text ran it")
	}

	// As JSON the text comes back exactly as it was typed.
	var p core.Project
	if err := json.Unmarshal([]byte(ok(t, "project", "show", "shop", "--json")), &p); err != nil || p.Mission != mission {
		t.Errorf("the mission as JSON is %q (err %v), want %q", p.Mission, err, mission)
	}
	// An error that quotes outside text is printed the same way.
	if stderr := refused(t, "project", "show", "no\x1b[2Jpe"); !strings.Contains(stderr, `no\x1b[2Jpe`) || strings.ContainsRune(stderr, 0x1b) {
		t.Errorf("the error is %q", stderr)
	}
}

func TestPrintableKeepsTextAndWritesOutWhatATerminalWouldObey(t *testing.T) {
	for given, want := range map[string]string{
		"plain text": "plain text",
		"caf\u00e9 \u65e5\u672c\u8a9e \u2603 \U0001f600": "caf\u00e9 \u65e5\u672c\u8a9e \u2603 \U0001f600",
		"<b>&amp;</b> $(x) `y` | ; > \\ ' \"":            "<b>&amp;</b> $(x) `y` | ; > \\ ' \"",
		"two\nlines\tand a tab":                          `two\nlines\tand a tab`,
		"\x1b[31mred\x1b[0m":                             `\x1b[31mred\x1b[0m`,
		"bell\x07 back\x08 del\x7f":                      `bell\a back\b del\x7f`,
		"\u202eflipped\u202c":                            `\u202eflipped\u202c`,
		"c1 \u009b control":                              `c1 \u009b control`,
		"zero\u200bwidth":                                `zero\u200bwidth`,
		"bad \xff byte":                                  "bad \ufffd byte",
		"":                                               "",
	} {
		if got := printable(given); got != want {
			t.Errorf("printable(%q) = %q, want %q", given, got, want)
		}
	}
	for n, want := range map[int]string{0: "0 files", 1: "1 file", 2: "2 files"} {
		if got := counted(n, "file"); got != want {
			t.Errorf("counted(%d) = %q, want %q", n, got, want)
		}
	}
	for _, tc := range []struct {
		part, total int64
		want        string
	}{{0, 100, "0%"}, {1, 1000, "<1%"}, {5, 1000, "1%"}, {500, 1000, "50%"}, {1000, 1000, "100%"}, {3, 0, "0%"}} {
		if got := share(tc.part, tc.total); got != tc.want {
			t.Errorf("share(%d, %d) = %q, want %q", tc.part, tc.total, got, tc.want)
		}
	}
}
