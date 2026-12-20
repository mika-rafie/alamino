package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/lang"
	"github.com/mika-rafie/alamino/internal/recipe"
	"github.com/mika-rafie/alamino/internal/setup"
)

// lockedShop registers the shop with what a recipe is proposed from, a
// lockfile in each of its two parts, and returns the checkout it was
// registered from.
func lockedShop(t *testing.T) *gittest.Repo {
	t.Helper()
	useHome(t)
	repo := gittest.Template(t, "locked shop", func(repo *gittest.Repo) {
		makeShop(repo)
		repo.Write("api/pyproject.toml", "[project]\nname = \"api\"\ndependencies = [\"fastapi\"]\n\n[dependency-groups]\ndev = [\"pytest\", \"ruff\"]\n")
		repo.Write("api/uv.lock", "version = 1\n")
		repo.Write("web/package.json", `{"name": "web", "scripts": {"test": "vitest run", "lint": "eslint ."}, "dependencies": {"react": "^19.0.0"}}`)
		repo.Write("web/pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
		repo.Write(".gitignore", ".env\nnode_modules/\n*.log\napi/config/roles.py\n")
		repo.Commit("all: lock what is installed")
	})
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	ok(t, "project", "add", checkout.Dir)
	return checkout
}

var (
	readFrom    = regexp.MustCompile(`read from commit [0-9a-f]{12}\b`)
	lastChanged = regexp.MustCompile(`last changed \d{4}-\d\d-\d\d \d\d:\d\d\.`)
)

// settled replaces what changes from run to run in a printed recipe: the
// commit it was read from and the moment it was changed.
func settled(printed string) string {
	printed = readFrom.ReplaceAllString(printed, "read from commit COMMIT")
	return lastChanged.ReplaceAllString(printed, "last changed WHEN.")
}

// notConfirmed is what is printed of a recipe nobody confirmed: the line
// under its first, and what can be done with it.
const notConfirmed = "Not confirmed: nothing of it runs until you confirm it.\n"

const unconfirmedControls = `
You can
  Confirm  alamino recipe confirm --project shop

You cannot
  Check           This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first.
  Stop the check  No check of this recipe is running.
`

// shopFolders is the proposed recipe of the shop, under its first lines.
const shopFolders = `
api
  install  uv sync --locked
  test     uv run pytest
  lint     uv run ruff check .

web
  install  pnpm install --frozen-lockfile
  test     pnpm test
  lint     pnpm lint

No file is copied from your checkout.
`

const proposedShop = "shop: the proposed recipe, read from commit COMMIT. You changed nothing, so it follows the repository.\n" +
	notConfirmed + shopFolders + unconfirmedControls

func TestTheRecipeOfAProjectIsShownChangedAndReset(t *testing.T) {
	checkout := lockedShop(t)
	checkout.Write("api/.env", "TOKEN=not-a-real-one\n")
	t.Chdir(t.TempDir())

	if got := settled(ok(t, "recipe", "show", "--project", "shop")); got != proposedShop {
		t.Errorf("show printed\n%s\nwant\n%s", got, proposedShop)
	}

	mine := `shop: your recipe, last changed WHEN.
` + notConfirmed + `
api
  install  uv sync --locked --all-extras
  test     uv run pytest
  lint     uv run ruff check .
           uv run ruff format --check .

web
  install  pnpm install --frozen-lockfile
  test     pnpm test
  lint     pnpm lint

Copied from your checkout
  api/.env
  api/config/roles.py  not in your checkout now
` + unconfirmedControls
	got := settled(ok(t, "recipe", "set", "--project", "shop", "--folder", "api",
		"--install", "uv sync --locked --all-extras", "--lint", "uv run ruff check .", "--lint", "uv run ruff format --check .",
		"--copy", "api/config/roles.py", "--copy", "api/.env"))
	if want := "Stored the recipe of shop.\n\n" + mine; got != want {
		t.Errorf("set printed\n%s\nwant\n%s", got, want)
	}
	if got := settled(ok(t, "recipe", "show", "--project", "acme/shop")); got != mine {
		t.Errorf("show printed\n%s\nwant\n%s", got, mine)
	}

	// A step is emptied, a folder leaves, another comes, and no file is copied.
	smaller := `shop: your recipe, last changed WHEN.
` + notConfirmed + `
. (the top of the repository)
  install  -
  test     make check
  lint     -

api
  install  uv sync --locked --all-extras
  test     uv run pytest
  lint     -

No file is copied from your checkout.
` + unconfirmedControls
	got = settled(ok(t, "recipe", "set", "--project", "shop", "--folder", "api", "--lint", "", "--drop-folder", "web", "--copy", ""))
	if want := "Stored the recipe of shop.\n\n" + strings.Replace(smaller, "\n. (the top of the repository)\n  install  -\n  test     make check\n  lint     -\n", "", 1); got != want {
		t.Errorf("the second set printed\n%s\nwant\n%s", got, want)
	}
	if got := settled(ok(t, "recipe", "set", "--project", "shop", "--folder", ".", "--test", "make check")); got != "Stored the recipe of shop.\n\n"+smaller {
		t.Errorf("the third set printed\n%s\nwant\n%s", got, smaller)
	}

	// What alamino proposes can be looked at without taking it.
	proposal := "shop: what alamino proposes now, read from commit COMMIT.\n" + shopFolders
	if got := settled(ok(t, "recipe", "show", "--proposed", "--project", "shop")); got != proposal {
		t.Errorf("show --proposed printed\n%s\nwant\n%s", got, proposal)
	}
	if got := settled(ok(t, "recipe", "show", "--project", "shop")); got != smaller {
		t.Errorf("after looking at the proposal, show printed\n%s\nwant\n%s", got, smaller)
	}

	if got, want := settled(ok(t, "recipe", "reset", "--project", "shop")), "shop has the proposed recipe again.\n\n"+proposedShop; got != want {
		t.Errorf("reset printed\n%s\nwant\n%s", got, want)
	}
	if got := settled(ok(t, "recipe", "show", "--project", "shop")); got != proposedShop {
		t.Errorf("after the reset, show printed\n%s\nwant\n%s", got, proposedShop)
	}
}

func TestARecipeCommandIsAboutTheProjectOfTheFolderItIsRunIn(t *testing.T) {
	checkout := lockedShop(t)

	t.Chdir(filepath.Join(checkout.Dir, "web", "src"))
	if got := settled(ok(t, "recipe", "show")); got != proposedShop {
		t.Errorf("inside the checkout, show printed\n%s\nwant\n%s", got, proposedShop)
	}
	if got := ok(t, "recipe", "set", "--copy", "api/.env", "--json"); !strings.Contains(got, `"project": "shop"`) || !strings.Contains(got, `"api/.env"`) {
		t.Errorf("inside the checkout, set printed\n%s", got)
	}

	t.Chdir(t.TempDir())
	for _, command := range [][]string{{"recipe", "show"}, {"recipe", "set", "--copy", ""}, {"recipe", "reset"}, {"recipe", "files"}, {"recipe", "confirm"}, {"recipe", "check"}} {
		if got := refused(t, command...); !strings.Contains(got, "is not inside a git repository. Run this inside the checkout of a project, or name one with --project") {
			t.Errorf("alamino %s outside a checkout says %q", strings.Join(command, " "), got)
		}
	}
	if got, want := refused(t, "recipe", "show", "--project", "bakery"), "alamino: no such project named \"bakery\"\n"; got != want {
		t.Errorf("an unknown project gives %q, want %q", got, want)
	}
}

func TestAWholeRecipeIsReadFromAFileOrFromStandardInput(t *testing.T) {
	lockedShop(t)
	t.Chdir(t.TempDir())

	// What show prints is what set reads: here it is changed by hand first.
	printed := ok(t, "recipe", "show", "--project", "shop", "--json")
	var shown core.ProjectRecipe
	if err := json.Unmarshal([]byte(printed), &shown); err != nil || !shown.Proposed || len(shown.Recipe.Folders) != 2 {
		t.Fatalf("show --json printed\n%s(err %v)", printed, err)
	}
	edited := strings.Replace(printed, `"uv run pytest"`, `"uv run pytest -x",
          "uv run pytest --doctest-modules"`, 1)
	if err := os.WriteFile("recipe.json", []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	want := `Stored the recipe of shop.

shop: your recipe, last changed WHEN.
` + notConfirmed + `
api
  install  uv sync --locked
  test     uv run pytest -x
           uv run pytest --doctest-modules
  lint     uv run ruff check .

web
  install  pnpm install --frozen-lockfile
  test     pnpm test
  lint     pnpm lint

No file is copied from your checkout.
` + unconfirmedControls
	if got := settled(ok(t, "recipe", "set", "--project", "shop", "--from", "recipe.json")); got != want {
		t.Errorf("set --from a file printed\n%s\nwant\n%s", got, want)
	}

	code, stdout, stderr := runWith(t, `{"recipe": {"folders": [{"path": ".", "test": ["make check"]}], "copy": ["api/.env"]}}`,
		"recipe", "set", "--project", "shop", "--from", "-", "--json")
	var stored core.ProjectRecipe
	if err := json.Unmarshal([]byte(stdout), &stored); code != 0 || stderr != "" || err != nil {
		t.Fatalf("set --from - : code %d, stderr %q, stdout\n%s(err %v)", code, stderr, stdout, err)
	}
	if stored.Proposed || len(stored.Recipe.Folders) != 1 || stored.Recipe.Folders[0].Path != "." || stored.Recipe.Folders[0].Test[0] != "make check" ||
		len(stored.Recipe.Copy) != 1 || len(stored.NotInCheckout) != 1 {
		t.Errorf("standard input was stored as %+v", stored)
	}
	before := ok(t, "recipe", "show", "--project", "shop", "--json")

	if err := os.WriteFile("slip.json", []byte(`{"recipe": {"folders": [{"path": "api", "tests": ["pytest"]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("long.json", []byte(`{"recipe": {"copy": ["`+strings.Repeat("a", maxRecipeRead)+`"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"a slip of the hand":      {"", []string{"--from", "slip.json"}, `alamino: slip.json: this is not a recipe as it is printed in JSON: json: unknown field "tests"` + "\n"},
		"a file that is too long": {"", []string{"--from", "long.json"}, "alamino: what long.json holds is too long to be a recipe\n"},
		"nothing on the input":    {"", []string{"--from", "-"}, "alamino: standard input: this is not a recipe as it is printed in JSON: EOF\n"},
		"a pattern on the input":  {`{"recipe": {"copy": ["*.env"]}}`, []string{"--from", "-"}, `alamino: standard input: the file to copy "*.env": it holds a character of a pattern: a recipe names each file by its exact path` + "\n"},
	} {
		code, stdout, stderr := runWith(t, tc.stdin, append([]string{"recipe", "set", "--project", "shop"}, tc.args...)...)
		if code != 1 || stdout != "" || stderr != tc.want {
			t.Errorf("%s: code %d, stdout %q, stderr %q, want %q", name, code, stdout, stderr, tc.want)
		}
	}
	if got := refused(t, "recipe", "set", "--project", "shop", "--from", "no-such.json"); !strings.HasPrefix(got, "alamino: read the recipe: open no-such.json: ") {
		t.Errorf("a file that is not there gives %q", got)
	}
	if after := ok(t, "recipe", "show", "--project", "shop", "--json"); after != before {
		t.Errorf("the refused recipes changed the stored one to\n%s\nwant\n%s", after, before)
	}
}

func TestAChangeOfARecipeThatSaysTooLittleOrTooMuchIsRefused(t *testing.T) {
	lockedShop(t)
	t.Chdir(t.TempDir())
	before := ok(t, "recipe", "show", "--project", "shop", "--json")

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"nothing":                {nil, "nothing to change: give --folder with --install, --test or --lint, --drop-folder, --copy or --from"},
		"a folder alone":         {[]string{"--folder", "api"}, "--folder goes with --install, --test or --lint, which give it its commands"},
		"commands for no folder": {[]string{"--test", "pytest"}, "--install, --test and --lint go with --folder, which says where the commands run"},
		"a file and a part":      {[]string{"--from", "recipe.json", "--copy", "api/.env"}, "--from stores a whole recipe and goes alone: change a part of it in a second command"},
		"a pattern":              {[]string{"--copy", "api/*.env"}, `the file to copy "api/*.env": it holds a character of a pattern: a recipe names each file by its exact path`},
		"a path with a disk":     {[]string{"--copy", "/etc/passwd"}, `the file to copy "/etc/passwd": it starts at the top of a disk: write the path from the top of the repository`},
		"a folder of git":        {[]string{"--folder", ".git/hooks", "--test", "true"}, `the folder ".git/hooks": it is in a folder of git itself`},
		"a folder not there":     {[]string{"--drop-folder", "docs"}, "the recipe has no folder docs to take out"},
		"an argument":            {[]string{"api"}, `unknown command "api" for "alamino recipe set"`},
	} {
		if got, want := refused(t, append([]string{"recipe", "set", "--project", "shop"}, tc.args...)...), "alamino: "+tc.want+"\n"; got != want {
			t.Errorf("%s: the error is %q, want %q", name, got, want)
		}
	}
	if after := ok(t, "recipe", "show", "--project", "shop", "--json"); after != before {
		t.Errorf("the refused changes left the recipe as\n%s\nwant\n%s", after, before)
	}
}

func TestTheFilesGitIgnoresInACheckoutAreListed(t *testing.T) {
	checkout := lockedShop(t)
	t.Chdir(t.TempDir())

	if got, want := ok(t, "recipe", "files", "--project", "shop"), "Git ignores no file in your checkout of shop, apart from folders it ignores as a whole.\n"; got != want {
		t.Errorf("with nothing ignored, files printed %q, want %q", got, want)
	}

	checkout.Write("api/.env", "TOKEN=not-a-real-one\n")
	checkout.Write("api/config/roles.py", "ROLES = ['owner']\n")
	checkout.Write("debug.log", "started\n")
	checkout.Write("web/node_modules/react/index.js", "export default {}\n")
	checkout.Write("notes.txt", "to do\n")
	ok(t, "recipe", "set", "--project", "shop", "--copy", "api/config/roles.py")

	want := `shop: the files git ignores in your checkout
  api/.env
  api/config/roles.py  in the recipe
  debug.log

Name the ones a fresh copy needs with alamino recipe set --copy <path>.
`
	if got := ok(t, "recipe", "files", "--project", "shop"); got != want {
		t.Errorf("files printed\n%s\nwant\n%s", got, want)
	}

	var listed core.CopyCandidates
	if err := json.Unmarshal([]byte(ok(t, "recipe", "files", "--project", "shop", "--json")), &listed); err != nil || len(listed.Files) != 3 || !listed.Files[1].InRecipe || listed.More != 0 {
		t.Errorf("files --json gives %+v (err %v)", listed, err)
	}

	// More of them than a listing holds are counted.
	for i := range 201 {
		checkout.Write(fmt.Sprintf("logs/%03d.log", i), "x\n")
	}
	got := ok(t, "recipe", "files", "--project", "shop")
	if !strings.Contains(got, "\n  logs/196.log\n4 more files are not listed.\n\nName the ones") {
		t.Errorf("a long listing ends\n%s", got[max(0, len(got)-200):])
	}
}

// A command of a recipe and the name of a file come from a person or from a
// workflow of the repository. They are printed as text, and this version
// runs none of them.
func TestWhatARecipeHoldsIsPrintedAsTextAndRunsNothing(t *testing.T) {
	lockedShop(t)
	t.Chdir(t.TempDir())

	command := "touch owned; $(touch owned) `touch owned` <script>alert(1)</script> \u202eexe.txt"
	file := "api/<b>$(touch owned)</b>\u202egnp.env"
	printed := ok(t, "recipe", "set", "--project", "shop", "--folder", "api", "--test", command, "--install", "touch owned", "--copy", file)
	for _, got := range []string{printed, ok(t, "recipe", "show", "--project", "shop"), ok(t, "recipe", "files", "--project", "shop")} {
		if strings.ContainsAny(got, "\x1b\u202e") {
			t.Errorf("a character that changes what is read was printed as it is:\n%q", got)
		}
	}
	for _, want := range []string{
		"  install  touch owned\n",
		"  test     touch owned; $(touch owned) `touch owned` <script>alert(1)</script> \\u202eexe.txt\n",
		"  api/<b>$(touch owned)</b>\\u202egnp.env  not in your checkout now\n",
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("set printed\n%s\nwant the line %q", printed, want)
		}
	}
	// A command is one line: what would start another, or drive the
	// terminal, is refused and not stored.
	for _, bad := range []string{"make test\nmake install", "make \x1b]0;title\x07 test"} {
		if got := refused(t, "recipe", "set", "--project", "shop", "--folder", "api", "--test", bad); !strings.Contains(got, "holds a line break or another control character: a command is one line") || strings.ContainsAny(got, "\x1b\x07") {
			t.Errorf("a command with a control character gives %q", got)
		}
	}
	ok(t, "recipe", "reset", "--project", "shop")
	if _, err := os.Stat("owned"); !os.IsNotExist(err) {
		t.Errorf("a command of the recipe was run: owned exists (err %v)", err)
	}
}

// hasFile is a command that passes when a file is in the folder it runs in,
// and printsFile one that prints it, each for the shell of the system.
func hasFile(file string) string {
	if runtime.GOOS == "windows" {
		return "if exist " + file + " (exit 0) else (exit 7)"
	}
	return "test -f " + file
}

func printsFile(file string) string {
	if runtime.GOOS == "windows" {
		return "type " + file
	}
	return "cat " + file
}

var (
	fingerprint = regexp.MustCompile(`confirm --project shop ([0-9a-f]{16})\n`)
	confirmedAt = regexp.MustCompile(`(?m)^Confirmed \d{4}-\d\d-\d\d \d\d:\d\d\.$`)
	checkedAt   = regexp.MustCompile(`of commit [0-9a-f]{12} at \d{4}-\d\d-\d\d \d\d:\d\d:`)
	checkedOf   = regexp.MustCompile(`working tree of commit [0-9a-f]{12}\.`)
	tookSo      = regexp.MustCompile(`(?m)  [0-9][0-9.hm]*s$`)
)

// checkSettled replaces what changes from run to run in what confirm and
// check print.
func checkSettled(printed string) string {
	printed = settled(printed)
	printed = confirmedAt.ReplaceAllString(printed, "Confirmed WHEN.")
	printed = checkedAt.ReplaceAllString(printed, "of commit COMMIT at WHEN:")
	printed = checkedOf.ReplaceAllString(printed, "working tree of commit COMMIT.")
	printed = tookSo.ReplaceAllString(printed, "  TIME")
	return strings.ReplaceAll(printed, filepath.Join(os.Getenv("ALAMINO_HOME"), "logs", "check-1.log"), "LOG")
}

func TestARecipeIsConfirmedAsItWasShownAndThenChecked(t *testing.T) {
	checkout := lockedShop(t)
	checkout.Write("api/.env", "KEY=from-the-checkout\n")
	t.Chdir(t.TempDir())
	ok(t, "recipe", "set", "--project", "shop", "--drop-folder", "web", "--folder", "api",
		"--install", "echo installed> made.txt", "--test", hasFile(".env"), "--lint", printsFile(".env"), "--copy", "api/.env")

	if got := refused(t, "recipe", "check", "--project", "shop"); got != "alamino: Check is not possible for the recipe of shop. This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first.\n" {
		t.Errorf("checking a recipe nobody confirmed gives %q", got)
	}

	recipeText := `
api
  install  echo installed> made.txt
  test     ` + hasFile(".env") + `
  lint     ` + printsFile(".env") + `

Copied from your checkout
  api/.env
`
	shown := ok(t, "recipe", "confirm", "--project", "shop")
	found := fingerprint.FindStringSubmatch(shown)
	if found == nil {
		t.Fatalf("confirm printed no command to confirm with:\n%s", shown)
	}
	want := "shop: your recipe, last changed WHEN.\n" + notConfirmed + recipeText + `
Before you confirm
  ` + strings.Join(core.RecipeNotice, "\n  ") + `

If this is the recipe you want run, confirm it as it is shown here:
  alamino recipe confirm --project shop ` + found[1] + "\n"
	if got := settled(shown); got != want {
		t.Errorf("confirm printed\n%s\nwant\n%s", got, want)
	}

	if got := refused(t, "recipe", "confirm", "--project", "shop", "0123456789abcdef"); !strings.Contains(got, "is not the one that was shown") {
		t.Errorf("a fingerprint of another recipe gives %q", got)
	}
	confirmedControls := `
You can
  Check  alamino recipe check --project shop

You cannot
  Confirm         This recipe is confirmed as it is.
  Stop the check  No check of this recipe is running.
`
	want = "Confirmed the recipe of shop.\n\nshop: your recipe, last changed WHEN.\nConfirmed WHEN.\n" + recipeText + confirmedControls
	if got := checkSettled(ok(t, "recipe", "confirm", "--project", "shop", found[1])); got != want {
		t.Errorf("confirm with the fingerprint printed\n%s\nwant\n%s", got, want)
	}
	if got := refused(t, "recipe", "confirm", "--project", "shop"); got != "alamino: Confirm is not possible for the recipe of shop. This recipe is confirmed as it is.\n" {
		t.Errorf("confirming a confirmed recipe gives %q", got)
	}

	ran := `  passed     api  install  echo installed> made.txt  TIME
  passed     api  test     ` + hasFile(".env") + `  TIME
  passed     api  lint     ` + printsFile(".env") + `  TIME
`
	want = `Checking the recipe of shop in a fresh working tree of commit COMMIT.
What the commands print goes to LOG.

` + ran + `
The check passed.
`
	if got := checkSettled(ok(t, "recipe", "check", "--project", "shop")); got != want {
		t.Errorf("check printed\n%s\nwant\n%s", got, want)
	}
	want = "shop: your recipe, last changed WHEN.\nConfirmed WHEN.\n" + recipeText + `
Last check, of commit COMMIT at WHEN: it passed.
` + ran + `What the commands printed is in LOG, until the next check.
` + confirmedControls
	if got := checkSettled(ok(t, "recipe", "show", "--project", "shop")); got != want {
		t.Errorf("show after the check printed\n%s\nwant\n%s", got, want)
	}

	// A command that fails fails the check, and the command with it.
	ok(t, "recipe", "set", "--project", "shop", "--folder", "api", "--lint", "exit 3")
	found = fingerprint.FindStringSubmatch(ok(t, "recipe", "confirm", "--project", "shop"))
	ok(t, "recipe", "confirm", "--project", "shop", found[1])
	code, stdout, stderr := run(t, "recipe", "check", "--project", "shop")
	if code != 1 || stderr != "alamino: the recipe of shop did not pass its check\n" {
		t.Errorf("a failed check: code %d, stderr %q", code, stderr)
	}
	if !strings.Contains(checkSettled(stdout), "\n  failed     api  lint     exit 3  exit 3  TIME\n") || strings.Contains(stdout, "The check passed") {
		t.Errorf("a failed check printed\n%s", stdout)
	}
}

func TestTheCommandsOfACheckLineUpAndTellTheirTimeInSeconds(t *testing.T) {
	folders := []recipe.Folder{{Path: "api"}, {Path: "web/admin"}}
	width := folderWidth(folders)
	for _, tc := range []struct {
		command setup.Command
		want    string
	}{
		{setup.Command{Folder: "api", Step: lang.StepInstall, Command: "uv sync", Outcome: setup.Passed, Millis: 480},
			"passed     api        install  uv sync  0.5s"},
		{setup.Command{Folder: "web/admin", Step: lang.StepTest, Command: "pnpm test", Outcome: setup.Failed, ExitCode: 1, Millis: 115_940},
			"failed     web/admin  test     pnpm test  exit 1  1m55.9s"},
		{setup.Command{Folder: "api", Step: lang.StepLint, Command: "ruff check .", Outcome: setup.Skipped, Note: "an install of this folder did not pass"},
			"skipped    api        lint     ruff check .  an install of this folder did not pass"},
		{setup.Command{Folder: "web/admin", Step: lang.StepLint, Command: "pnpm lint", Outcome: setup.TimedOut, Note: "it ran longer than 30m0s and was stopped", Millis: 1_800_020},
			"timed out  web/admin  lint     pnpm lint  it ran longer than 30m0s and was stopped  30m0s"},
		{setup.Command{Folder: "api", Step: lang.StepTest, Command: "pytest", Outcome: setup.Passed},
			"passed     api        test     pytest  0.0s"},
	} {
		if got := commandLine(tc.command, width); got != tc.want {
			t.Errorf("the line is\n%q\nwant\n%q", got, tc.want)
		}
	}
}
